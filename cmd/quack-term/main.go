// quack-term is a private, on-demand helper. Only the editor paints.
package main

import (
	"context"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"io"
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
	frame() tb.Frame
	synchronized() bool
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--stdio" {
		return
	}
	in, out := gob.NewDecoder(os.Stdin), gob.NewEncoder(os.Stdout)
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
	defer func() { cancel(); wg.Wait() }()
	for {
		var q tb.Request
		if in.Decode(&q) != nil || len(q.Text) > tb.MaxText {
			return
		}
		c, ok := sessions[q.ID]
		if q.Op == "open" && !ok {
			c = client{make(chan tb.Request, 128), make(chan struct{})}
			sessions[q.ID] = c
			wg.Go(func() {
				defer close(c.done)
				send := func(f tb.Frame) {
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
	var args []string
	if len(q.SSH) > 0 {
		// Transport the POSIX path as data, independent of the remote login shell.
		encoded := base64.StdEncoding.EncodeToString([]byte(dir))
		script := "python3 -I -c 'import os,base64;os.chdir(base64.b64decode(\"" + encoded + "\"));s=os.environ.get(\"SHELL\") or \"/bin/sh\";os.execl(s,s,\"-i\")'"
		args = append([]string{"ssh", "-tt"}, q.SSH...)
		args = append(args, script)
		dir = ""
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
	history := 10000
	if n, err := strconv.Atoi(os.Getenv("QUACK_TERM_HISTORY")); err == nil && n > 0 && n <= 100000 {
		history = n
	}
	changes := make(chan struct{}, 1)
	clip := make(chan string, 4)
	var term engine = newEngine(p, q.Cols, q.Rows, history, changes, clip)
	defer term.Close()
	visible, dirty := true, true
	serial := q.Serial
	var timer <-chan time.Time
	for {
		if dirty && visible && timer == nil {
			if !term.synchronized() {
				f := term.frame()
				f.Serial = serial
				send(f)
				dirty = false
			}
			timer = time.After(7 * time.Millisecond)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-term.Done():
			f := term.frame()
			f.Serial = serial
			send(f)
			return errors.New("Process exited")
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
				visible = true
				dirty = true
			case "resize":
				if validSize(r) {
					if err := term.Resize(r.Cols, r.Rows); err != nil {
						return err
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
