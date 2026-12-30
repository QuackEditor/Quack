package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func approveTestServers(a *app) {
	a.ToolGrants = make(map[string]toolGrant)
	for group, name := range builtinTools {
		r := a.tool(nil, name, group)
		a.ToolGrants[r.key()] = r.grant(toolpath.Location{Path: name, Target: name})
	}
}

func testGoServer(t *testing.T, a *app) {
	t.Helper()
	exe, err := os.Executable()
	must(t, err)
	a.setToolOverride(true, "lsp:go", "gopls", exe)
}

func TestBuiltinServerApproval(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	must(t, json.Unmarshal([]byte(`{"TrustLSP":true}`), a.session))
	a.prefs.EnableLSP, a.focused = true, true
	testGoServer(t, a)
	defer a.stopLSP()
	a.tickDiagnostics(time.Now())
	waitExtensions(t, a, "gopls approval", func() bool { return a.picker != nil })
	if a.lsp != nil || a.lspAvailable() {
		t.Fatal("old project trust started gopls")
	}
	pickMenu(t, a, "Deny")
	a.tickDiagnostics(time.Now())
	if a.lsp != nil || a.extensions.chosen != nil || a.picker != nil {
		t.Fatal("retried after denial")
	}
	a.chooseServerAction(serverRetry)
	waitExtensions(t, a, "retry", func() bool { return a.picker != nil })
	pickMenu(t, a, "Allow for this project")
	s, err := a.lspSnapshot(lspbridge.Diagnostics, 0, "")
	must(t, err)
	if !a.lspAvailable() || s.query.Approved.Path == "" || s.query.Approved.Path != s.query.Lookup.Override {
		t.Fatal(s.query)
	}
	a.current().Name = "demo.py"
	if a.lspAvailable() {
		t.Fatal("Go approval covered Python")
	}
	a.current().Name = "a.go"
	a.toolMenu()
	pickMenu(t, a, "Revoke gopls")
	if a.lspAvailable() {
		t.Fatal("revoked grant still active")
	}
}

func TestLSPProjectApproval(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := keyApp(t, regularMode, "package main")
	a.w, a.h, a.focused = 1000, 400, true
	prepareStatusPainter(a)
	defer a.stopLSP()
	// LSP was enabled earlier, in another project.
	a.prefs.EnableLSP = true
	testGoServer(t, a)
	a.tickDiagnostics(time.Now())
	if a.lsp != nil {
		t.Fatal("started a language client in an untrusted project")
	}
	waitExtensions(t, a, "gopls approval", func() bool { return a.picker != nil })
	pickMenu(t, a, "Deny")
	a.drawStatus()
	click := func(b box) {
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		}
	}
	click(a.status.language)
	l := a.serverLayout()
	if l.state != "Needs approval" || l.action != "Allow…" || a.lsp != nil {
		t.Fatal("opening the panel should offer approval", l)
	}
	click(l.buttons[serverRetry])
	waitExtensions(t, a, "gopls approval", func() bool { return a.picker != nil })
	pickMenu(t, a, "Allow for this project")
	a.tickDiagnostics(time.Now())
	if a.lsp == nil {
		t.Fatal("trusted project did not start a client")
	}

	reopen := func(root string) {
		t.Helper()
		a.stopLSP()
		must(t, a.persist())
		a.session.close()
		s, err := openSession(root)
		must(t, err)
		a.session = s
		a.focused = false
		a.open("a.go")
		a.tickDiagnostics(time.Now())
	}
	first := a.root
	reopen(first)
	if a.lsp == nil {
		t.Fatal("approval was not remembered")
	}
	other := t.TempDir()
	must(t, os.WriteFile(filepath.Join(other, "a.go"), []byte("package main"), 0600))
	reopen(other)
	if a.lsp != nil {
		t.Fatal("approval carried over to another project")
	}
	// The keyboard reaches the same button.
	a.focused = true
	testGoServer(t, a)
	a.status.menu, a.status.focus = statusLanguage, 0
	press(a, "Tab", shift)
	press(a, "Return", 0)
	waitExtensions(t, a, "gopls approval", func() bool { return a.picker != nil })
	pickMenu(t, a, "Allow for this project")
	a.tickDiagnostics(time.Now())
	if a.lsp == nil {
		t.Fatal("keyboard could not approve the server")
	}
}
