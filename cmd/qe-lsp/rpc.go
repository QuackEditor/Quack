package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type responseError struct {
	Code    int
	Message string
}

func (e *responseError) Error() string { return e.Message }

type message struct {
	ID             json.RawMessage
	Method         string
	Params, Result json.RawMessage
	Error          *responseError
}

func readMessage(r *bufio.Reader) (message, error) {
	var msg message
	size := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return msg, err
		}
		if line == "\r\n" {
			break
		}
		key, value, _ := strings.Cut(line, ":")
		if strings.EqualFold(key, "Content-Length") {
			size, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return msg, err
			}
		}
	}
	if size <= 0 || size > 32<<20 {
		return msg, errors.New("invalid language server message size")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return msg, err
	}
	err := json.Unmarshal(body, &msg)
	return msg, err
}

// The editor issues one request at a time. Keep draining notifications
// and answering server requests even while the user is reading a result.
type server struct {
	cmd            *exec.Cmd
	in             io.WriteCloser
	write          sync.Mutex
	responses      chan message
	done           chan struct{}
	next           int
	folder         map[string]string
	drafts         map[string]openDraft
	version        int
	incremental    bool
	save, saveText bool
	provider       *struct{ Identifier string }
	diagnosticURI  string
	diagnostics    diagnosticInbox
}

func startServer(name string, args []string, folder map[string]string) (*server, error) {
	cmd := exec.Command(name, args...)
	configure(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	s := &server{cmd: cmd, in: in, folder: folder, responses: make(chan message, 1), done: make(chan struct{})}
	s.diagnostics.changed = make(chan struct{}, 1)
	s.diagnostics.refresh = make(chan struct{}, 1)
	go s.receive(bufio.NewReader(out))
	return s, nil
}

func (s *server) receive(r *bufio.Reader) {
	defer close(s.done)
	defer s.cmd.Wait()
	defer close(s.responses)
	for {
		msg, err := readMessage(r)
		if err != nil {
			return
		}
		if len(msg.ID) == 0 {
			if msg.Method == "textDocument/publishDiagnostics" {
				var p struct {
					URI         string
					Version     *int
					Diagnostics []serverDiagnostic
				}
				if json.Unmarshal(msg.Params, &p) == nil {
					s.diagnostics.publish(p.URI, p.Version, p.Diagnostics)
				}
			}
			continue
		}
		if msg.Method == "" {
			select {
			case s.responses <- msg:
			default:
				return // unexpected extra response
			}
			continue
		}
		reply := map[string]any{"id": msg.ID}
		switch msg.Method {
		case "workspace/configuration":
			var params struct{ Items []json.RawMessage }
			json.Unmarshal(msg.Params, &params)
			reply["result"] = make([]any, len(params.Items))
		case "workspace/workspaceFolders":
			reply["result"] = []any{s.folder}
		case "workspace/diagnostic/refresh":
			signal(s.diagnostics.refresh)
			reply["result"] = nil
		case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create", "window/showMessageRequest":
			reply["result"] = nil
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "Unsupported client request"}
		}
		if s.send(reply) != nil {
			return
		}
	}
}

func (s *server) send(msg map[string]any) error {
	msg["jsonrpc"] = "2.0"
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	if _, err := fmt.Fprintf(s.in, "Content-Length: %d\r\n\r\n", len(data)); err != nil {
		return err
	}
	_, err = s.in.Write(data)
	return err
}

func (s *server) notify(method string, params any) error {
	return s.send(map[string]any{"method": method, "params": params})
}

func (s *server) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	s.next++
	if err := s.send(map[string]any{"id": s.next, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg, ok := <-s.responses:
		if !ok || string(msg.ID) != strconv.Itoa(s.next) {
			return nil, fmt.Errorf("%s stopped responding", s.cmd.Args[0])
		}
		if msg.Error != nil {
			return nil, msg.Error
		}
		return msg.Result, nil
	}
}

// A workspace reload can invalidate a request even though the draft
// hasn't changed. rust-analyzer also returns empty results during startup.
func (s *server) lookup(ctx context.Context, method string, params any, loadingRust bool) (json.RawMessage, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		result, err := s.call(ctx, method, params)
		var rpcErr *responseError
		retry := errors.As(err, &rpcErr) && (rpcErr.Code == -32801 || rpcErr.Code == -32802)
		if loadingRust && err == nil && (string(result) == "null" || string(result) == "[]") {
			retry = true
		}
		if !retry || time.Now().After(deadline) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *server) close() {
	timer := time.AfterFunc(time.Second, func() { terminate(s.cmd) })
	defer timer.Stop()
	if _, err := s.call(context.Background(), "shutdown", nil); err == nil {
		s.notify("exit", nil)
	}
	s.in.Close()
	<-s.done
}
