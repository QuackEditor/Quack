package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLSPProjectTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := keyApp(t, regularMode, "package main")
	a.w, a.h, a.focused = 1000, 400, true
	prepareStatusPainter(a)
	defer a.stopLSP()
	// LSP was enabled earlier, in another project.
	a.prefs.EnableLSP = true
	a.tickDiagnostics(time.Now())
	if a.lsp != nil {
		t.Fatal("started a language client in an untrusted project")
	}
	a.drawStatus()
	click := func(b box) {
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		}
	}
	click(a.status.language)
	l := a.serverLayout()
	if l.state != "Not trusted" || l.action != "Trust" || a.lsp != nil {
		t.Fatal("opening the panel should only offer trust", l)
	}
	click(l.buttons[serverRetry])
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
		a.open("a.go")
		a.tickDiagnostics(time.Now())
	}
	first := a.root
	reopen(first)
	if a.lsp == nil {
		t.Fatal("trust was not remembered")
	}
	other := t.TempDir()
	must(t, os.WriteFile(filepath.Join(other, "a.go"), []byte("package main"), 0600))
	reopen(other)
	if a.lsp != nil {
		t.Fatal("trust carried over to another project")
	}
	// The keyboard reaches the same button.
	a.status.menu, a.status.focus = statusLanguage, 0
	press(a, "Tab", shift)
	press(a, "Return", 0)
	a.tickDiagnostics(time.Now())
	if a.lsp == nil {
		t.Fatal("keyboard could not trust the project")
	}
}
