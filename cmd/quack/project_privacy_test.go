package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestRestrictedProjectLaunch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	file := filepath.Join(root, "a.go")
	must(t, os.WriteFile(file, []byte("package a"), 0600))
	for _, arg := range []string{"", file, filepath.Join(root, "missing")} {
		if s, err := openRestrictedProject(arg); err == nil {
			s.close()
			t.Fatalf("opened %q", arg)
		}
	}
	s, err := openRestrictedProject(root)
	must(t, err)
	if !s.Restricted {
		t.Fatal("unrestricted start")
	}
	if other, err := openRestrictedProject(root); err == nil {
		other.close()
		t.Fatal("shared a live session")
	}
	s.PrivateStorage = true
	s.TerminalClipboard = true
	must(t, s.persist())
	s.close()
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	if !s.Restricted || !s.PrivateStorage || !s.TerminalClipboard {
		t.Fatal("lost privacy settings")
	}
	other, err := openSession(t.TempDir())
	must(t, err)
	defer other.close()
	if other.Restricted || other.PrivateStorage || other.TerminalClipboard {
		t.Fatal("settings crossed projects")
	}
}

func TestRestrictedProjectTools(t *testing.T) {
	a := extensionApp(t)
	ext := a.extensions.installed[0]
	a.allowExtension(ext)
	prepareStatusPainter(a)
	a.current().Name = "a.go"
	a.prefs.EnableLSP = true
	approveTestServers(a)
	a.prefs.AutoFetch = true
	a.git.branch = "main"
	a.focused = true
	a.syncUI.auto = time.Now().Add(-time.Hour)
	if !a.extensionAllowed(ext) || !a.lspAvailable() || !a.autoFetch(time.Now()) {
		t.Fatal("fixture is not enabled")
	}
	a.extensions.client = newExtensionClient()
	a.term = &terminalPanel{visible: true, stop: make(chan struct{})}
	a.reviewRestrictions()
	pickMenu(t, a, "Cancel")
	if a.Restricted || a.term == nil {
		t.Fatal("cancel applied")
	}
	a.reviewRestrictions()
	pickMenu(t, a, "Restrict project")
	if !a.Restricted || a.extensions.client != nil || a.term != nil || a.lspAvailable() || a.needsServerApproval() || a.autoFetch(time.Now()) || a.extensionAllowed(ext) {
		t.Fatal("still active")
	}
	if _, err := a.callExtension(ext, extbridge.RunCommand, extbridge.Run{}); err == nil || a.extensions.client != nil {
		t.Fatal("started host")
	}
	a.askExtension(ext, func() { t.Fatal("approved") })
	a.newTerminal("", false, false)
	a.restoreTerminals(&savedTerminals{Visible: true})
	a.queueWebViews(&world{WebSide: &savedWebView{}})
	if a.picker != nil || a.term != nil || len(a.extensions.reopen) != 0 {
		t.Fatal("restored a blocked feature")
	}
	a.reviewRestrictions()
	pickMenu(t, a, "Allow tools")
	if !a.extensionAllowed(ext) || !a.lspAvailable() {
		t.Fatal("lost existing approval")
	}
}

func TestTerminalClipboardPrivacy(t *testing.T) {
	a := scrollApp()
	p := &termPane{shown: true, id: 2}
	a.term = &terminalPanel{visible: true, current: &termSection{active: p}}
	a.focused, a.focus = true, "terminal"
	if a.allowTerminalClipboard(p, 2) {
		t.Fatal("default clipboard access")
	}
	a.TerminalClipboard = true
	if !a.allowTerminalClipboard(p, 2) || a.allowTerminalClipboard(p, 0) || a.allowTerminalClipboard(p, 3) {
		t.Fatal("wrong pane")
	}
	for _, change := range []func(){func() { a.focused = false }, func() { a.term.visible = false }, func() { a.term.current.active = &termPane{} }, func() { a.Restricted = true }, func() { a.settings = &settingsPage{} }} {
		a.focused, a.term.visible, a.term.current.active, a.Restricted, a.settings = true, true, p, false, nil
		change()
		if a.allowTerminalClipboard(p, 2) {
			t.Fatal("clipboard access outside active pane")
		}
	}
}

func TestProjectPrivacySettings(t *testing.T) {
	a := extensionApp(t)
	prepareStatusPainter(a)
	a.settings = &settingsPage{}
	a.settings.preferences.category = gitTools
	rows := a.preferenceRows()
	for _, id := range []setting{restrictProjectSetting, privateStorageSetting, terminalClipboardSetting} {
		found := false
		for _, row := range rows {
			if row.id == id && !row.on {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing switch %v", id)
		}
	}
	a.changeSetting(privateStorageSetting)
	a.changeSetting(terminalClipboardSetting)
	if !a.PrivateStorage || !a.TerminalClipboard {
		t.Fatal("failed to toggle privacy")
	}
	a.changeSetting(restrictProjectSetting)
	if a.picker == nil || a.Restricted {
		t.Fatal("restriction must be confirmed")
	}
	pickMenu(t, a, "Restrict project")
	if !a.Restricted {
		t.Fatal("no restriction")
	}
}

func TestRestrictedPendingFormat(t *testing.T) {
	a := extensionApp(t)
	cancelled := false
	current := a.current()
	a.saving = &saveBatch{stopFormat: func() { cancelled = true }, pending: map[*tab]saveItem{current: {format: &formatJob{}}}}
	a.setRestricted(true)
	if !cancelled || a.saving.pending[current].format != nil {
		t.Fatal("formatter still queued")
	}
}
