//go:build !windows

package main

import (
	"errors"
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
