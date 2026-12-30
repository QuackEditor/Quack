package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func TestStatusServerProcess(t *testing.T) {
	if os.Getenv("QUACK_STATUS_EXE") == "" {
		return
	}
	r := bufio.NewReader(os.Stdin)
	s := server{in: os.Stdout}
	for {
		m, err := readMessage(r)
		if err != nil {
			os.Exit(1)
		}
		switch m.Method {
		case "initialize":
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"capabilities": struct{}{}}})
		case "shutdown":
			s.send(map[string]any{"id": m.ID, "result": nil})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestServerLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell launcher")
	}
	dir, root := t.TempDir(), t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("QUACK_STATUS_EXE", os.Args[0])
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	input, send := io.Pipe()
	output, reply := io.Pipe()
	defer send.Close()
	defer output.Close()
	go func() {
		defer reply.Close()
		defer input.Close()
		p := project{root: root}
		p.serve(input, reply, 500*time.Millisecond)
	}()
	enc, dec := json.NewEncoder(send), json.NewDecoder(output)
	request := func() {
		t.Helper()
		approved, _ := (toolpath.Lookup{}).Resolve(root, "pyright-langserver")
		if err := enc.Encode(lspbridge.Request{Approved: approved, Action: lspbridge.Diagnostics, Name: "demo.py", WatchServer: true}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() lspbridge.Reply {
		t.Helper()
		var r lspbridge.Reply
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	status := func(state, reason string) *lspbridge.ServerStatus {
		t.Helper()
		s := read().Server
		if s == nil || s.Name != "pyright-langserver" || s.Group != "python" || s.State != state || !strings.Contains(s.Reason, reason) {
			t.Fatalf("want %s %q, got %+v", state, reason, s)
		}
		return s
	}
	for _, tc := range []struct{ script, reason string }{
		{"", "PATH"},
		{"echo 'missing runtime' >&2; exit 2", "missing runtime"},
		{`exec "$QUACK_STATUS_EXE" -test.run=^TestStatusServerProcess$`, ""},
	} {
		if tc.script != "" {
			if err := os.WriteFile(filepath.Join(dir, "pyright-langserver"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		request()
		start := status(lspbridge.Starting, "")
		if tc.script != "" && (start.Path != filepath.Join(dir, "pyright-langserver") || start.PID <= 0 || strings.Join(start.Args, " ") != "--stdio") {
			t.Fatalf("missing launch details: %+v", start)
		}
		if tc.reason == "" {
			if s := status(lspbridge.Running, ""); s.PID != start.PID || s.Path != start.Path {
				t.Fatal("lost running process details", s)
			}
		} else {
			if s := status(lspbridge.Failed, tc.reason); s.PID != 0 || s.Path != start.Path {
				t.Fatal("incorrect failed process details", s)
			}
		}
		if r := read(); r.Server != nil || (r.Error == "") != (tc.reason == "") {
			t.Fatal(r)
		}
	}
	request()
	if r := read(); r.Server != nil || r.Error != "" {
		t.Fatal("warm sync should have no startup events", r)
	}
	status(lspbridge.Idle, "")
}
