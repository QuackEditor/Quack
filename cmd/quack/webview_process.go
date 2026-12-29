package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// A WebView owns either a child or a connection to a background worker.
// Only worker goroutines may wait on the process or pipes.
type webProcess struct {
	address  string
	attached chan struct{}
	worker   extbridge.Background
	id       int
	ctx      context.Context
	cancel   context.CancelFunc
	input    chan json.RawMessage
	output   chan json.RawMessage
	reading  atomic.Bool
	exit     string // published by closing output
}

func newWebProcess(parent context.Context, id int) *webProcess {
	ctx, cancel := context.WithCancel(parent)
	return &webProcess{id: id, ctx: ctx, cancel: cancel, input: make(chan json.RawMessage, 8), output: make(chan json.RawMessage, 8)}
}

func (p *webProcess) run(root string, args []string) {
	defer close(p.output)
	defer p.cancel()
	p.exit = "Process finished"
	if err := p.work(root, args); err != nil {
		p.exit = extensionText(err.Error(), 512)
	}
}

func (p *webProcess) work(root string, args []string) error {
	name := filepath.FromSlash(args[0])
	if filepath.Base(name) != name {
		name = filepath.Join(root, name)
	}
	path, err := extensionProgramPath(name)
	if errors.Is(err, exec.ErrNotFound) && filepath.Base(name) == name {
		// Desktop launchers often omit the per-user executable directory.
		if home, e := os.UserHomeDir(); e == nil && filepath.IsAbs(home) {
			path, err = exec.LookPath(filepath.Join(home, ".local", "bin", name))
		}
	}
	if err != nil {
		return fmt.Errorf("Could not find %s on PATH", args[0])
	}
	if p.address != "" {
		p.worker.Command = append([]string{path}, args[1:]...)
		return p.background(root, p.worker)
	}
	cmd := exec.CommandContext(p.ctx, path, args[1:]...)
	programGroup(cmd)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Cancel = func() error { stopProgram(cmd, true); return nil }
	cmd.WaitDelay = time.Second
	var stderr programOutput
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return err
	}
	stop := context.AfterFunc(p.ctx, func() { out.Close() })
	defer stop()
	reason := p.exchange(in, out, args[0])
	if reason != nil {
		p.cancel()
	}
	err = cmd.Wait()
	stopLeftovers(cmd)
	if reason != nil {
		return reason
	}
	if err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return fmt.Errorf("%s: %s", args[0], s)
		}
		return err
	}
	return nil
}

func (p *webProcess) exchange(in io.Writer, out io.Reader, name string) error {
	go func() {
		for {
			select {
			case <-p.ctx.Done():
				return
			case line := <-p.input:
				if _, err := in.Write(append(line, '\n')); err != nil {
					p.cancel()
					return
				}
			}
		}
	}()
	scan := bufio.NewScanner(out)
	scan.Buffer(nil, extbridge.MaxText+1)
	var reason error
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 {
			continue
		}
		if !json.Valid(line) {
			reason = fmt.Errorf("Expected one JSON value per line from %s", name)
			break
		}
		select {
		case p.output <- append(json.RawMessage(nil), line...):
		case <-p.ctx.Done():
			reason = p.ctx.Err()
		}
		if reason != nil {
			break
		}
	}
	if scan.Err() != nil {
		reason = scan.Err()
	}
	return reason
}

// Pull bounded batches rather than push unbounded notifications to the VM.
// An idle process consumes no editor ticks.
func (p *webProcess) next() (any, error) {
	defer p.reading.Store(false)
	first, ok := <-p.output
	if !ok {
		return map[string]string{"exit": p.exit}, nil
	}
	batch := []json.RawMessage{first}
	for size := len(first); size < 64<<10 && len(batch) < 32; {
		select {
		case b, ok := <-p.output:
			if !ok {
				return map[string]any{"messages": batch}, nil
			}
			batch = append(batch, b)
			size += len(b)
		default:
			return map[string]any{"messages": batch}, nil
		}
	}
	return map[string]any{"messages": batch}, nil
}
