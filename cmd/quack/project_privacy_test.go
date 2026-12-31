package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestSessionExcludesTerminalAndOutputContents(t *testing.T) {
	a := extensionApp(t)
	x := a.extensions.installed[0]
	a.session.capture = a.captureWorld
	a.TerminalClipboard = true
	channel := a.logs.channel(x, "Build")
	channel.add(parseOutput("private-log-line", nil))
	a.logs.visible = true
	pane := &termPane{
		id: 7, cols: 80, rows: 24,
		start: tb.Request{Dir: "/remote/work", SSH: []string{"private-ssh-argument"}, Text: "private-command"},
		frame: tb.Frame{Title: "private-window-title", Clipboard: "private-clipboard", Reconnect: "private-frame-socket"},
		lines: [][]tb.Run{{{Text: "private-shell-output"}}},
	}
	section := &termSection{active: pane, tabs: []*termPane{pane}}
	a.term = &terminalPanel{reconnect: "private-live-socket", current: section, sections: []*termSection{section}}
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	if bytes.Contains(data, []byte("private-")) {
		t.Fatal("saved transient terminal or program data in the session")
	}
	var saved session
	must(t, json.Unmarshal(data, &saved))
	if saved.OutputPanel == nil || saved.OutputPanel.Extension != x.ID || saved.OutputPanel.Channel != "Build" {
		t.Fatal("lost the selected output channel")
	}
	if !saved.TerminalClipboard || saved.World == nil || saved.World.Terminals == nil || len(saved.World.Terminals.Sections) != 1 {
		t.Fatal("lost terminal preference or layout")
	}
	tabs := saved.World.Terminals.Sections[0].Tabs
	if len(tabs) != 1 || tabs[0].ID != 7 || tabs[0].Local || string(tabs[0].Dir) != "/remote/work" {
		t.Fatal("lost the remote tab or working directory")
	}
}

func TestRestrictedProjectLaunch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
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
	t.Chdir(root)
	if other, err := openRestrictedProject("."); err == nil {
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

func TestRestrictedProjectRestore(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	s, err := openSession(root)
	must(t, err)
	s.World = &world{
		Previous: []byte("a.go"),
		// Hidden terminal tabs are restored too, even without panel focus.
		Terminals: &savedTerminals{Sections: []savedTermSection{
			{Tabs: []savedTermPane{{ID: 1, Local: true, Dir: []byte(root)}}},
		}},
		WebSide: &savedWebView{Extension: "test.ext", View: "panel", Width: 320},
		WebTabs: []savedWebView{{Extension: "test.ext", View: "tab"}},
	}
	s.Extensions = map[string]string{"test.ext": "grant"}
	err = s.persist()
	s.close()
	must(t, err)

	for _, restricted := range []bool{false, true} {
		open := openSession
		if restricted {
			open = openRestrictedProject
		}
		s, err := open(root)
		must(t, err)
		a := scrollApp()
		a.session = s
		if s.World == nil {
			t.Fatal("lost saved layout")
		}
		a.recallWorld(s.World)
		s.close()
		if a.nav.previous != "a.go" || a.Extensions["test.ext"] != "grant" {
			t.Fatal("lost navigation or approval on restore")
		}
		if restricted {
			if a.term != nil || len(a.extensions.reopen) != 0 || a.web.requested != 0 {
				t.Fatal("restricted launch restored terminal or WebViews")
			}
		} else if a.term == nil || a.term.visible || a.term.current == nil || len(a.extensions.reopen) != 2 || a.web.requested != 320 {
			t.Fatal("ordinary launch did not restore terminal and both WebViews")
		}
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
	host := newExtensionClient()
	a.extensions.client = host
	server := a.languageClient()
	a.avatars.start(a.root)
	avatars := a.avatars.ctx
	stop := make(chan struct{})
	a.term = &terminalPanel{visible: true, stop: stop}
	a.queueWebViews(&world{WebSide: &savedWebView{Extension: ext.ID, View: "panel"}})
	a.reviewRestrictions()
	pickMenu(t, a, "Cancel")
	if a.Restricted || a.term == nil || host.ctx.Err() != nil || server.ctx.Err() != nil || avatars.Err() != nil || len(a.extensions.reopen) != 1 {
		t.Fatal("cancel applied")
	}
	a.reviewRestrictions()
	pickMenu(t, a, "Restrict project")
	select {
	case <-stop:
	default:
		t.Fatal("terminal did not receive shutdown")
	}
	if host.ctx.Err() == nil || server.ctx.Err() == nil || avatars.Err() == nil || len(a.extensions.reopen) != 0 {
		t.Fatal("restriction left work running or queued")
	}
	if !a.Restricted || a.extensions.client != nil || a.term != nil || a.lspAvailable() || a.needsServerApproval() || a.autoFetch(time.Now()) || a.extensionAllowed(ext) {
		t.Fatal("still active")
	}
	if _, err := a.callExtension(ext, extbridge.RunCommand, extbridge.Run{}); err == nil || a.extensions.client != nil {
		t.Fatal("started host")
	}
	a.askExtension(ext, func() { t.Fatal("approved") })
	a.newTerminal("", false, false)
	a.restoreTerminals(&savedTerminals{Visible: true})
	if a.picker != nil || a.term != nil || len(a.extensions.reopen) != 0 {
		t.Fatal("restored a blocked feature")
	}
	a.reviewRestrictions()
	pickMenu(t, a, "Allow tools")
	if !a.extensionAllowed(ext) || !a.lspAvailable() {
		t.Fatal("lost existing approval")
	}
	if a.term != nil || a.extensions.client != nil || a.lsp != nil || len(a.extensions.reopen) != 0 {
		t.Fatal("allowing tools restarted old work")
	}
}

func TestRestrictedConfirmationAfterProjectChange(t *testing.T) {
	a := extensionApp(t)
	prepareStatusPainter(a)
	first := a.session
	first.Restricted = true
	a.reviewRestrictions()
	second := scrollApp().session
	second.root, second.Restricted = t.TempDir(), true
	a.session = second
	pickMenu(t, a, "Allow tools")
	if !first.Restricted || !second.Restricted {
		t.Fatal("stale confirmation restored tool access")
	}
}

func TestTerminalClipboardPrivacy(t *testing.T) {
	for _, transport := range []string{"local", "ssh"} {
		t.Run(transport, func(t *testing.T) {
			active := func() (*app, *termPane) {
				a := scrollApp()
				p := &termPane{shown: true, id: 2}
				a.term = &terminalPanel{visible: true, current: &termSection{active: p}}
				a.focused, a.focus = true, "terminal"
				if transport == "ssh" {
					a.remote = &sshProject{}
					p.start.SSH = []string{"host"}
				}
				return a, p
			}
			a, p := active()
			if a.allowTerminalClipboard(p, p.id) {
				t.Fatal("default clipboard access")
			}
			a.TerminalClipboard = true
			if !a.allowTerminalClipboard(p, p.id) || a.allowTerminalClipboard(p, 0) || a.allowTerminalClipboard(p, 3) {
				t.Fatal("wrong pane")
			}
			a.TerminalClipboard = false
			if a.allowTerminalClipboard(p, p.id) {
				t.Fatal("revoked clipboard access still active")
			}
			for _, tc := range []struct {
				name   string
				change func(*app, *termPane)
			}{
				{"unfocused window", func(a *app, _ *termPane) { a.focused = false }},
				{"editor focus", func(a *app, _ *termPane) { a.focus = "code" }},
				{"hidden panel", func(a *app, _ *termPane) { a.term.visible = false }},
				{"hidden pane", func(_ *app, p *termPane) { p.shown = false }},
				{"closed panel", func(a *app, _ *termPane) { a.term = nil }},
				{"no section", func(a *app, _ *termPane) { a.term.current = nil }},
				{"unset ID", func(_ *app, p *termPane) { p.id = 0 }},
				{"other split", func(a *app, _ *termPane) { a.term.current.active = &termPane{shown: true, id: 3} }},
				{"reused ID", func(a *app, p *termPane) { a.term.current.active = &termPane{shown: true, id: p.id} }},
				{"dialog", func(a *app, _ *termPane) { a.dialog = "close" }},
				{"settings", func(a *app, _ *termPane) { a.settings = &settingsPage{} }},
				{"restricted", func(a *app, _ *termPane) { a.Restricted = true }},
				{"no session", func(a *app, _ *termPane) { a.session = nil }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					a, p := active()
					a.TerminalClipboard = true
					tc.change(a, p)
					if a.allowTerminalClipboard(p, p.id) {
						t.Fatal("clipboard write allowed")
					}
				})
			}
		})
	}
}

func TestPrivateStorageSwitch(t *testing.T) {
	a := extensionApp(t)
	a.settings = &settingsPage{}
	ext := a.extensions.installed[0]
	a.allowExtension(ext)
	for _, private := range []bool{false, true, false} {
		if old := a.extensions.client; old != nil {
			a.changeSetting(privateStorageSetting)
			if old.ctx.Err() == nil || a.extensions.client != nil {
				t.Fatal("storage switch kept old host alive")
			}
		}
		c := newExtensionClient()
		a.extensions.client = c
		_, err := a.callExtension(ext, extbridge.RunCommand, extbridge.Run{Command: "go"})
		must(t, err)
		if len(c.out) != 1 {
			t.Fatalf("got %d calls to the host, want one", len(c.out))
		}
		var run extbridge.Run
		must(t, json.Unmarshal((<-c.out).Data, &run))
		if run.PrivateStorage != private || run.Root != a.root || !a.extensionAllowed(ext) {
			t.Fatalf("wrong project, storage mode or grant after switch to private=%t", private)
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

func TestProjectPrivacySettingsScope(t *testing.T) {
	for _, mode := range []string{"ssh", "welcome", "no project", "no session"} {
		t.Run(mode, func(t *testing.T) {
			a := scrollApp()
			a.root = t.TempDir()
			a.settings = &settingsPage{}
			a.settings.preferences.category = gitTools
			switch mode {
			case "ssh":
				a.remote = &sshProject{}
			case "welcome":
				a.welcome = &welcomeScreen{}
			case "no project":
				a.root = ""
			case "no session":
				a.session = nil
			}
			clipboard := false
			for _, row := range a.preferenceRows() {
				switch row.id {
				case restrictProjectSetting, privateStorageSetting:
					t.Fatalf("local project control %v is visible", row.id)
				case terminalClipboardSetting:
					clipboard = true
				}
			}
			if clipboard != (mode == "ssh") {
				t.Fatalf("unexpected clipboard setting visibility: %t", clipboard)
			}
		})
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
