// quack-term is a private, on-demand helper. Only the editor paints.
package main

import (
	"context"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

type terminalPTY interface {
	io.ReadWriteCloser
	Resize(int, int) error
}

type engine interface {
	Close() error
	Done() <-chan struct{}
	input(tb.Request)
	Resize(int, int) error
	Size() (int, int)
	labels() (string, string)
	frame() tb.Frame
	synchronized() bool
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--stdio" {
		return
	}
	serveEditor(os.Stdin, os.Stdout)
}

func serveEditor(reader io.Reader, writer io.Writer) {
	in, out := gob.NewDecoder(reader), gob.NewEncoder(writer)
	var version int
	if in.Decode(&version) != nil || version != tb.Version || out.Encode(tb.Version) != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	type client struct {
		requests chan tb.Request
		done     chan struct{}
	}
	sessions := map[int]client{}
	var write sync.Mutex
	var conn net.Conn
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	defer func() { cancel(); wg.Wait() }()
	for {
		var q tb.Request
		if in.Decode(&q) != nil || len(q.Text) > tb.MaxText {
			return
		}
		if q.Op == "detach" {
			// Keep the new stream quiet until its version handshake is complete.
			write.Lock()
			c, decoder, encoder, err := reconnect(out)
			if err == nil {
				if conn != nil {
					conn.Close()
				}
				conn, in, out = c, decoder, encoder
			}
			write.Unlock()
			if err != nil {
				return
			}
			continue
		}
		c, ok := sessions[q.ID]
		if ok && q.Op == "open" {
			select {
			case <-c.done:
				ok = false
			default:
			}
		}
		if q.Op == "open" && !ok {
			c = client{make(chan tb.Request, 128), make(chan struct{})}
			sessions[q.ID] = c
			wg.Go(func() {
				defer close(c.done)
				send := func(f tb.Frame) {
					write.Lock()
					defer write.Unlock()
					f.ID = q.ID
					if out.Encode(f) != nil {
						cancel()
					}
				}
				if err := serve(ctx, q, c.requests, send); err != nil && ctx.Err() == nil {
					send(tb.Frame{Error: err.Error()})
				}
			})
		} else if ok {
			select {
			case c.requests <- q:
			case <-c.done:
			case <-ctx.Done():
				return
			}
			if q.Op == "close" {
				delete(sessions, q.ID)
			}
		}
	}
}

func launch(q tb.Request) (terminalPTY, error) {
	dir := q.Dir
	args := q.Task
	if len(q.SSH) > 0 {
		// Transport the POSIX path as data, independent of the remote login shell.
		encoded := base64.StdEncoding.EncodeToString([]byte(dir))
		fallback := base64.StdEncoding.EncodeToString([]byte(q.Fallback))
		if fallback == "" {
			fallback = encoded
		}
		script := "python3 -I -c 'import os,base64;d=base64.b64decode(\"" + encoded + "\");os.chdir(d if os.path.isdir(d) else base64.b64decode(\"" + fallback + "\"));s=os.environ.get(\"SHELL\") or \"/bin/sh\";os.execl(s,s,\"-i\")'"
		if q.WindowsSSH || len(q.Task) > 0 {
			script = remoteLaunch(q)
		}
		args = append([]string{"ssh", "-tt"}, q.SSH...)
		args = append(args, script)
		dir = ""
	} else if q.Fallback != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			dir = q.Fallback
		}
	}
	return startPTY(dir, args, q.Cols, q.Rows)
}

func serve(ctx context.Context, q tb.Request, requests <-chan tb.Request, send func(tb.Frame)) error {
	if !validSize(q) {
		return errors.New("invalid terminal size")
	}
	p, err := launch(q)
	if err != nil {
		return err
	}
	if len(q.Task) > 0 {
		p = &taskPTY{terminalPTY: p, send: send}
	}
	history := 10000
	if n, err := strconv.Atoi(os.Getenv("QUACK_TERM_HISTORY")); err == nil && n > 0 && n <= 100000 {
		history = n
	}
	changes := make(chan struct{}, 1)
	clip := make(chan string, 4)
	var term engine = newEngine(p, q.Cols, q.Rows, history, changes, clip)
	defer term.Close()
	done := term.Done()
	pid := 0
	if shell, ok := p.(interface{ shellPID() int }); ok && len(q.SSH) == 0 {
		pid = shell.shellPID()
	}
	visible, dirty := !q.Background, true
	var title, dir string
	haveLabels := false
	serial := q.Serial
	firstFrame := true
	var timer <-chan time.Time
	for {
		if dirty && timer == nil {
			if !visible {
				// Keep tab titles and session directories fresh without
				// constructing or transmitting hidden screen rows.
				name, cwd := term.labels()
				if !haveLabels || name != title || cwd != dir {
					send(tb.Frame{MetadataOnly: true, Title: name, Directory: cwd, ShellPID: pid, Serial: serial})
					title, dir, haveLabels = name, cwd, true
				}
				dirty = false
				timer = time.After(100 * time.Millisecond)
			} else if !term.synchronized() {
				f := term.frame()
				f.ShellPID = pid
				f.Serial = serial
				send(f)
				title, dir, haveLabels = f.Title, f.Directory, true
				dirty = false
				// The initial grid often precedes the prompt. Let the next
				// parser notification through before normal frame pacing.
				if firstFrame {
					firstFrame = false
					continue
				}
			}
			if visible {
				timer = time.After(7 * time.Millisecond)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			f := term.frame()
			f.ShellPID = pid
			f.Serial = serial
			send(f)
			if len(q.Task) == 0 {
				return errors.New("Process exited")
			}
			// Keep the final buffer available for scrollback and copy.
			term.Close()
			done = nil
			status := "finished"
			if child, ok := p.(*taskPTY).terminalPTY.(interface{ exitCode() int }); ok {
				if code := child.exitCode(); code == 0 {
					status = "passed"
				} else if code > 0 {
					status = "exit " + strconv.Itoa(code)
				} else {
					status = "stopped"
				}
			}
			send(tb.Frame{TaskDone: true, Title: status})
		case <-timer:
			timer = nil
		case <-changes:
			dirty = true
		case text := <-clip:
			send(tb.Frame{Clipboard: text})
		case r := <-requests:
			switch r.Op {
			case "close":
				return nil
			case "hide":
				visible = false
			case "show":
				timer = nil
				visible = true
				dirty = true
			case "open":
				timer = nil
				haveLabels = false
				visible = !r.Background
				term.input(r)
				fallthrough
			case "resize":
				if validSize(r) {
					if w, h := term.Size(); done != nil && (w != r.Cols || h != r.Rows) {
						if err := term.Resize(r.Cols, r.Rows); err != nil {
							return err
						}
					}
					serial = r.Serial
					dirty = true
				}
			case "view":
				term.input(r)
				serial = r.Serial
				dirty = true
			default:
				term.input(r)
			}
		}
	}
}
func validSize(q tb.Request) bool {
	return q.Cols > 0 && q.Rows > 0 && q.Cols <= 2048 && q.Rows <= 1024
}
