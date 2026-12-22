package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func statusUnderlined(a *app, b box) bool {
	return slices.ContainsFunc(a.list, func(q quad) bool {
		return q.color == a.blue && int(q.x) == b.x+7 && int(q.y) == b.y+b.h-3 && int(q.w) == b.w-14 && int(q.h) == 2
	})
}

func TestStatusUnderlines(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1000, 400
	a.git.branch = "main"
	press(a, "Z", alt)
	prepareStatusPainter(a)
	for _, view := range []string{"files", "history", "changes"} {
		a.list = nil
		a.history, a.gitView = nil, nil
		switch view {
		case "history":
			a.history = &gitHistory{}
		case "changes":
			a.gitView = &gitView{}
		}
		a.drawStatus()
		if !statusUnderlined(a, a.status.wrap) || statusUnderlined(a, a.status.branch) != (view == "history") || statusUnderlined(a, a.status.git) != (view == "changes") {
			t.Fatal(view, a.status)
		}
	}
}

func TestServerIndicator(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	a.w, a.h, a.focused = 1000, 400, true
	a.git.branch = "main"
	prepareStatusPainter(a)
	a.drawStatus()
	if a.status.server.w != 0 || a.lsp != nil {
		t.Fatal("disabled indicator started a server")
	}
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	now := time.Now()
	a.tickDiagnostics(now)
	c := a.lsp
	c.replies = make(chan lspbridge.Reply, 1)
	c.receive(strings.NewReader(`{"Server":{"Group":"go","Name":"gopls","State":"starting"}}
{"Hover":"symbol"}
{"Server":{"Group":"go","Name":"gopls","State":"running"}}`))
	if r := <-c.replies; r.Hover != "symbol" {
		t.Fatal("server event displaced a reply", r)
	}
	a.paint = false
	a.tickDiagnostics(now)
	if !a.paint || a.currentServer().Name != "gopls" {
		t.Fatal("server change did not invalidate the UI")
	}
	for _, w := range []int{1000, 540} {
		a.w, a.list = w, nil
		a.drawStatus()
		s := a.status
		if s.server.w == 0 || !statusUnderlined(a, s.server) || s.indent.x+s.indent.w > s.server.x || s.server.x+s.server.w > s.wrap.x {
			t.Fatal(w, s)
		}
	}
	a.current().Name = "demo.py"
	a.drawStatus()
	if a.status.server.w != 0 {
		t.Fatal("showed a Go server for Python")
	}
	a.current().Name = "a.go"
	c.helperError("a.go", context.DeadlineExceeded)
	a.tickDiagnostics(now)
	a.list = nil
	a.drawStatus()
	b := a.status.server
	if !a.canRetryServer() || statusUnderlined(a, b) || !strings.Contains(a.currentServer().Reason, "90 seconds") {
		t.Fatal("missing failure reason or retry", a.currentServer())
	}
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
	}
	a.tickDiagnostics(now)
	if a.lsp == c || c.ctx.Err() == nil || a.lsp.diagnostics.due.IsZero() {
		t.Fatal("retry did not schedule a fresh sync")
	}
}

func TestServerDisconnect(t *testing.T) {
	a := scrollApp()
	c := a.languageClient()
	defer a.stopLSP()
	c.latest.Store(&lspbridge.ServerStatus{Group: "go", Name: "gopls", State: lspbridge.Running})
	c.helperClosed()
	failure := c.latest.Load()
	if failure.State != lspbridge.Failed || failure.Reason == "" {
		t.Fatal(failure)
	}
	idle := &lspbridge.ServerStatus{Group: "go", Name: "gopls", State: lspbridge.Idle}
	c.latest.Store(idle)
	c.helperClosed()
	if c.latest.Load() != idle {
		t.Fatal("normal idle exit appeared as a crash")
	}
}
