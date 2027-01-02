package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

type extensionClient struct {
	ctx   context.Context
	stop  context.CancelFunc
	out   chan extbridge.Message
	query *extensionQuery // UI thread only
	work  chan struct{}   // limits the workers
	page  chan struct{}   // full while one waits for the UI
	mu    sync.Mutex
	room  *sync.Cond
	inbox []func(*app)
}

func newExtensionClient() *extensionClient {
	ctx, stop := context.WithCancel(context.Background())
	c := &extensionClient{ctx: ctx, stop: stop, out: make(chan extbridge.Message, 256), work: make(chan struct{}, 8), page: make(chan struct{}, 1)}
	c.room = sync.NewCond(&c.mu)
	context.AfterFunc(ctx, func() { c.mu.Lock(); c.room.Broadcast(); c.mu.Unlock() })
	return c
}

// Hand something to the UI. A host that floods the window waits here, which
// only holds up its own pipe.
func (c *extensionClient) post(f func(*app)) {
	c.mu.Lock()
	for len(c.inbox) >= extensionInbox && c.ctx.Err() == nil {
		c.room.Wait()
	}
	first := len(c.inbox) == 0
	c.inbox = append(c.inbox, f)
	c.mu.Unlock()
	if first {
		postWake()
	}
}

func (c *extensionClient) take() (f func(*app)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.inbox) > 0 {
		f = c.inbox[0]
		c.inbox[0] = nil
		c.inbox = c.inbox[1:]
		c.room.Signal()
	}
	return f
}

func (c *extensionClient) waiting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.inbox) > 0
}

// Never blocks. A host that has stopped reading gets no more messages.
func (c *extensionClient) send(m extbridge.Message) bool {
	select {
	case c.out <- m:
		return true
	default:
		return false
	}
}

func (c *extensionClient) reply(id uint64, v any, err error) {
	m := extbridge.Message{ID: id, Kind: extbridge.Reply, Error: extbridge.AsError(err)}
	if err == nil && v != nil {
		m.Data = extbridge.Data(v)
	}
	if !c.send(m) {
		c.stop() // it would wait forever for this answer
	}
}

// Reserve a worker before changing UI state. The worker releases its
// slot on every exit, including cancelled requests.
func (c *extensionClient) worker(id uint64, work func()) bool {
	select {
	case c.work <- struct{}{}:
		go func() {
			defer func() { <-c.work }()
			work()
		}()
		return true
	default:
		c.reply(id, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return false
	}
}

func (c *extensionClient) background(id uint64, work func() (any, error)) {
	c.worker(id, func() {
		v, err := work()
		c.reply(id, v, err)
	})
}

var extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
	path, err := helperPath("quack-ext")
	if err != nil {
		return nil, err
	}
	cmd := backgroundCommand(ctx, path, "serve")
	cmd.Env = toolpath.InheritedEnvironment()
	return cmd, nil
}

// The end of what the host printed before it stopped.
type lastOutput struct {
	mu   sync.Mutex
	text []byte
}

func (l *lastOutput) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text = append(l.text, b...)
	l.text = l.text[max(0, len(l.text)-4096):]
	return len(b), nil
}

func (l *lastOutput) last() string {
	lines := strings.Split(l.tail(), "\n")
	return strings.TrimPrefix(lines[len(lines)-1], "quack-ext: ")
}

func (l *lastOutput) tail() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(string(l.text))
}

// Runs in a worker for as long as the host lives.
func (c *extensionClient) run(host func(context.Context) (*exec.Cmd, error)) {
	var output lastOutput
	err := func() error {
		cmd, err := host(c.ctx)
		if err != nil {
			return err
		}
		cmd.Stderr = &output
		in, out, err := startHelper(c.ctx, cmd, 0)
		if err != nil {
			return err
		}
		go func() {
			defer in.Close()
			for {
				select {
				case <-c.ctx.Done():
					return
				case m := <-c.out:
					b, err := extbridge.Encode(m)
					if err != nil { // only a reply can be this long
						b, _ = extbridge.Encode(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Error: extbridge.AsError(err)})
					}
					if _, err := in.Write(b); err != nil {
						return
					}
				}
			}
		}()
		err = c.receive(out)
		c.stop()
		if waitErr := cmd.Wait(); waitErr != nil && (err == nil || err == io.EOF) {
			return waitErr
		}
		return err
	}()
	text := output.tail()
	if text == "" && err != nil && err != io.EOF && !errors.Is(err, os.ErrClosed) {
		text = err.Error()
	}
	c.stop()
	// The inbox no longer has a limit, so this can't block.
	c.post(func(a *app) { a.extensionsStopped(c, text) })
}

func (c *extensionClient) receive(out io.Reader) error {
	r := extbridge.NewReader(out)
	for {
		m, err := r.Next()
		if err != nil {
			return err
		}
		if f := c.handle(m); f != nil {
			c.post(f)
		}
	}
}
