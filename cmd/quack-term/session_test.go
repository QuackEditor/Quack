//go:build !windows

package main

import (
	"encoding/gob"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTerminalSessions(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("ENV", "")
	type session struct {
		dir      string
		requests chan tb.Request
		done     chan error
	}
	var sessions []*session
	for range 2 {
		s := &session{t.TempDir(), make(chan tb.Request, 8), make(chan error, 1)}
		sessions = append(sessions, s)
		go func() {
			s.done <- serve(t.Context(), tb.Request{Dir: s.dir, Cols: 80, Rows: 24}, s.requests, func(tb.Frame) {})
		}()
		s.requests <- tb.Request{Op: "hide"}
		s.requests <- tb.Request{Op: "text", Text: "echo $$ > pid"}
		s.requests <- tb.Request{Op: "key", Text: "Return"}
		s.requests <- tb.Request{Op: "show"}
	}
	var pids []int
	for _, s := range sessions {
		deadline := time.Now().Add(5 * time.Second)
		for {
			data, _ := os.ReadFile(filepath.Join(s.dir, "pid"))
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err == nil && pid > 0 {
				if syscall.Kill(pid, 0) != nil || len(pids) > 0 && pid == pids[0] {
					t.Fatal("expected independent live shells")
				}
				pids = append(pids, pid)
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("no shell response")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for i, s := range sessions {
		s.requests <- tb.Request{Op: "close"}
		select {
		case err := <-s.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("close blocked")
		}
		if err := syscall.Kill(pids[i], 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatal("shell not reaped", err)
		}
	}
}

func TestTerminalLiveRestart(t *testing.T) {
	// The PTY echoes each keystroke. A concurrent shell prompt can
	// otherwise land in the middle of the marker before the first frame.
	t.Setenv("PS1", "")
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("ENV", "")
	var editor, helper net.Conn = net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); defer helper.Close(); serveEditor(helper, helper) }()
	defer func() { editor.Close() }()
	q := tb.Request{ID: 1, Op: "open", Cols: 60, Rows: 10, Dir: t.TempDir()}
	pid := 0
	for i := range 3 {
		editor.SetDeadline(time.Now().Add(5 * time.Second))
		enc, dec := gob.NewEncoder(editor), gob.NewDecoder(editor)
		var v int
		if enc.Encode(tb.Version) != nil || dec.Decode(&v) != nil || v != tb.Version {
			t.Fatal("handshake")
		}
		q.Serial = i + 1
		if err := enc.Encode(q); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := enc.Encode(tb.Request{ID: 1, Op: "text", Text: "surviving-input"}); err != nil {
				t.Fatal(err)
			}
		}
		found := false
		for !found {
			var f tb.Frame
			if err := dec.Decode(&f); err != nil {
				t.Fatal(err)
			}
			if f.Error != "" {
				t.Fatal(f.Error)
			}
			if f.Serial != q.Serial {
				continue
			}
			if pid == 0 {
				pid = f.ShellPID
			}
			if pid == 0 || f.ShellPID != pid {
				t.Fatal("shell replaced")
			}
			for _, line := range f.Lines {
				var text strings.Builder
				for _, run := range line.Runs {
					text.WriteString(run.Text)
				}
				if strings.Contains(text.String(), "surviving-input") {
					found = true
				}
			}
		}
		if i == 2 {
			break
		}
		if err := enc.Encode(tb.Request{Op: "detach"}); err != nil {
			t.Fatal(err)
		}
		var address string
		for address == "" {
			var f tb.Frame
			if err := dec.Decode(&f); err != nil {
				t.Fatal(err)
			}
			address = f.Reconnect
		}
		editor.Close()
		next, err := net.DialTimeout("unix", address, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		editor = next
	}
	editor.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("helper still running")
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Fatal("shell survived full quit")
	}
}

func TestTerminalBackgroundTitle(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("ENV", "")
	requests := make(chan tb.Request, 8)
	frames := make(chan tb.Frame, 16)
	done := make(chan error, 1)
	q := tb.Request{Op: "open", Dir: t.TempDir(), Cols: 80, Rows: 24, Background: true, Serial: 1}
	go func() { done <- serve(t.Context(), q, requests, func(f tb.Frame) { frames <- f }) }()
	defer func() { requests <- tb.Request{Op: "close"} }()
	requests <- tb.Request{Op: "text", Text: "printf '\\033]0;working\\007\\033]7;file:///work/project\\007' "}
	requests <- tb.Request{Op: "key", Text: "Return"}
	timeout := time.After(5 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatal(err)
		case <-timeout:
			t.Fatal("missing background title or foreground rows")
		case f := <-frames:
			if !f.MetadataOnly {
				if q.Serial != 3 || f.Title != "working" || len(f.Lines) == 0 {
					t.Fatalf("unexpected screen frame %+v", f)
				}
				return
			}
			if len(f.Lines) != 0 {
				t.Fatal("background sent rows")
			}
			if f.Title != "working" || f.Directory != "file:///work/project" || f.Serial != q.Serial {
				continue
			}
			q.Serial++
			if q.Serial == 2 {
				requests <- q
			} else {
				requests <- tb.Request{Op: "show"}
			}
		}
	}
}

func TestTaskTerminal(t *testing.T) {
	events := make(chan tb.Frame, 64)
	commands := make(chan tb.Request, 4)
	done := make(chan error, 1)
	go func() {
		done <- serve(t.Context(), tb.Request{Dir: t.TempDir(), Cols: 40, Rows: 5, Task: []string{"printf", "file.go:4:2: error: a long message that wraps here\\n"}}, commands, func(f tb.Frame) { events <- f })
	}()
	found := false
	deadline := time.After(5 * time.Second)
	for {
		select {
		case f := <-events:
			if loc := f.TaskIssue; loc != nil {
				found = loc.Path == "file.go" && loc.Line == 4 && loc.Column == 2 && strings.HasSuffix(loc.Message, "wraps here")
			}
			if f.TaskDone {
				if f.Title != "passed" {
					t.Fatal(f.Title)
				}
				if !found {
					t.Fatal("missing diagnostic")
				}
				commands <- tb.Request{Op: "close"}
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-deadline:
					t.Fatal("task close stalled")
				}
				return
			}
		case err := <-done:
			t.Fatal("early exit", err)
		case <-deadline:
			t.Fatal("timeout")
		}
	}
}

func TestTaskStop(t *testing.T) {
	commands := make(chan tb.Request, 1)
	ready := make(chan struct{}, 1)
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() {
		done <- serve(t.Context(), tb.Request{Dir: dir, Cols: 40, Rows: 5, Task: []string{"sleep", "60"}}, commands, func(tb.Frame) {
			select {
			case ready <- struct{}{}:
			default:
			}
		})
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no frame")
	}
	commands <- tb.Request{Op: "close"}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("task did not stop")
	}
}
