package main

import (
	"browser/js"
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

// The worker owns one approved program and one isolated synchronous adapter.
// It has no connection to the rest of the extension host or editor APIs.
func runBackground() error {
	var cfg extbridge.Background
	if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
		return err
	}
	if len(cfg.Command) == 0 {
		return errors.New("Missing background command")
	}
	file := os.NewFile(3, "background")
	l, err := net.FileListener(file)
	file.Close()
	if err != nil {
		return err
	}
	defer l.Close()
	listener, ok := l.(*net.UnixListener)
	if !ok {
		return errors.New("Expected Unix listener")
	}
	return serveBackground(listener, cfg)
}

type connectionEvent struct {
	conn *net.UnixConn
	kind string
	data string
}

func acceptBackground(l *net.UnixListener, events chan<- connectionEvent, done <-chan struct{}) {
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			return
		}
		if !extbridge.SameUser(c) {
			c.Close()
			continue
		}
		go func() {
			defer c.Close()
			emit := func(kind, data string) bool {
				select {
				case events <- connectionEvent{c, kind, data}:
					return true
				case <-done:
					return false
				}
			}
			c.SetReadDeadline(time.Now().Add(5 * time.Second))
			s := bufio.NewScanner(c)
			s.Buffer(nil, extbridge.MaxText+1)
			if !s.Scan() {
				return
			}
			if s.Text() == "stop" {
				emit("stop", "")
				return
			}
			if s.Text() == "watch" {
				if emit("watch", "") {
					c.SetReadDeadline(time.Time{})
					var b [1]byte
					c.Read(b[:]) // read-only until the observer disconnects
					emit("unwatch", "")
				}
				return
			}
			if s.Text() != "attach" || !emit("attach", "") {
				return
			}
			c.SetReadDeadline(time.Time{})
			for s.Scan() {
				if !emit("input", s.Text()) {
					return
				}
			}
			emit("detach", "")
		}()
	}
}

func serveBackground(l *net.UnixListener, cfg extbridge.Background) error {
	bundle, err := compile(cfg.Directory, cfg.Entry)
	if err != nil {
		return err
	}
	vm := js.New()
	vm.SetMemoryLimit(memoryLimit)
	// Enforce the same callback budget even during module initialization.
	watchdog := time.AfterFunc(callbackLimit, func() { vm.Interrupt("Background handler timed out") })
	defer watchdog.Stop()
	value, err := vm.RunScript("background.js", "(function(){const module={exports:{}};"+string(bundle)+"\n;return module.exports.handle})()")
	if err != nil {
		return err
	}
	if !value.IsCallable() {
		return errors.New("Background entry must export handle")
	}
	watchdog.Stop()

	// Linux sends Pdeathsig when the starting OS thread exits.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	loc, err := (toolpath.Lookup{Override: cfg.Command[0]}).Resolve("", "")
	if err != nil || loc.Target != cfg.Target {
		return errors.New("Background executable changed")
	}
	cmd := exec.Command(loc.Path, cfg.Command[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.Env = append(toolpath.InheritedEnvironment(), "NO_COLOR=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	defer func() {
		close(done)
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
	}()
	events := make(chan connectionEvent)
	go acceptBackground(l, events, done)
	go func() {
		s := bufio.NewScanner(out)
		s.Buffer(nil, extbridge.MaxText+1)
		for s.Scan() {
			select {
			case events <- connectionEvent{kind: "output", data: s.Text()}:
			case <-done:
				return
			}
		}
		select {
		case events <- connectionEvent{kind: "exit"}:
		case <-done:
		}
	}()
	commands := make(chan string, 16)
	go func() {
		for {
			select {
			case line := <-commands:
				if _, e := in.Write([]byte(line + "\n")); e != nil {
					select {
					case events <- connectionEvent{kind: "exit"}:
					case <-done:
					}
					return
				}
			case <-done:
				return
			}
		}
	}()
	var client *net.UnixConn
	var posts chan string
	defer func() {
		if client != nil {
			client.Close()
			close(posts)
		}
	}()
	port := vm.NewObject()
	var status workerStatus
	status.install(cfg, vm, port)
	defer status.close()
	bindMessage := func(name string, deliver func(string) error) {
		bindings{vm, port}.bind(name, 1, func(a []js.Value) (js.Value, error) {
			text, err := vm.JSONStringify(a[0])
			if err != nil || len(text) > extbridge.MaxText || !json.Valid([]byte(text)) {
				return js.Undefined, vm.NewError(js.TypeError, "Expected up to 1 MiB of JSON")
			}
			return js.Undefined, deliver(text)
		})
	}
	bindMessage("send", func(text string) error {
		select {
		case commands <- text:
			return nil
		default:
			return vm.NewError(js.TypeError, "Program input queue full")
		}
	})
	bindMessage("post", func(text string) error {
		if client != nil {
			// A stalled editor must not block the adapter or kill the program.
			select {
			case posts <- text:
			default:
				client.Close()
			}
		}
		return nil
	})
	// Give the editor time to attach, and coalesce a quick close/reopen.
	idle := time.NewTimer(10 * time.Second)
	defer idle.Stop()
	busy := false
	for {
		select {
		case <-idle.C:
			return nil
		case e := <-events:
			switch e.kind {
			case "watch":
				status.watch(e.conn)
				continue
			case "unwatch":
				status.unwatch(e.conn)
				continue
			case "exit":
				return errors.New("Background program exited")
			case "stop":
				return nil
			case "attach":
				if client != nil {
					client.Close()
					close(posts)
				}
				client = e.conn
				posts = make(chan string, 256)
				go writeBackground(client, posts)
			case "input", "detach":
				if e.conn != client {
					continue
				}
				if e.kind == "detach" {
					close(posts)
					client = nil
				}
			}
			watchdog.Reset(callbackLimit)
			event := bindings{vm, vm.NewObject()}
			event.set("type", js.String(e.kind))
			if e.data != "" {
				payload, err := vm.JSONParse(e.data)
				if err != nil {
					return err
				}
				event.set("message", payload)
			}
			result, err := vm.Call(value, js.Undefined, event.obj.Value(), port.Value())
			if err == nil {
				err = vm.RunJobsErr()
			}
			watchdog.Stop()
			if err != nil {
				return err
			}
			if overLimit() {
				return errors.New("Background handler exceeded memory limit")
			}
			prev := busy
			busy = result.BoolValue()
			if client != nil || busy {
				idle.Stop()
			} else if prev || e.kind == "detach" {
				idle.Reset(3 * time.Second)
			}
		}
	}
}

func writeBackground(c *net.UnixConn, posts <-chan string) {
	defer c.Close()
	for line := range posts {
		c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := c.Write([]byte(line + "\n")); err != nil {
			return
		}
	}
}
