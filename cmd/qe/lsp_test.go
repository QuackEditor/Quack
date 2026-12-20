package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"qe/internal/lspbridge"
)

func TestLSPPreference(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.win = &window{pixelScale: 1}
	a.Font = 16
	a.palette = &themes[0]
	a.focus = "code"
	check := func(enabled bool) {
		t.Helper()
		p, err := loadPreferences()
		must(t, err)
		if a.prefs.EnableLSP != enabled || p.EnableLSP != enabled || a.lsp != nil || a.scanning != nil {
			t.Fatalf("want enabled=%v with no helper, got prefs=%v saved=%v client=%v", enabled, a.prefs.EnableLSP, p.EnableLSP, a.lsp)
		}
		a.openCommands()
		names := map[string]bool{}
		for _, c := range a.picker.all {
			names[c.name] = true
		}
		if names["Disable LSP"] != enabled || names["Enable LSP"] == enabled || names["LSP: Go to Definition"] != enabled || names["LSP: Hover"] != enabled {
			t.Fatal("wrong LSP commands")
		}
		a.finishCommands(false)
	}
	run := func(name string) {
		t.Helper()
		a.openCommands()
		a.typed(name)
		if len(a.picker.matches) == 0 || a.picker.matches[0].name != name {
			t.Fatal("missing", name)
		}
		a.finishCommands(true)
	}
	// A stale command cannot start a scan on an old or default configuration.
	a.runCommand(command{id: lspHover})
	check(false)
	path, err := settingsPath()
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte(`{"FontSize":16}`), 0600))
	check(false)
	run("Enable LSP")
	check(true)
	a.settings = &settingsPage{}
	a.changeSetting(enableLSP)
	a.settings = nil
	check(false)
	a.settings = &settingsPage{}
	a.changeSetting(enableLSP)
	a.settings = nil
	check(true)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.lsp = &lspClient{ctx: ctx, stop: stop}
	run("Disable LSP")
	if ctx.Err() == nil {
		t.Fatal("helper still running")
	}
	check(false)
	run("Enable LSP")
	a.settings = &settingsPage{}
	a.changeSetting(resetDefaults)
	a.settings = nil
	check(false)
	if len(a.usage.recent) != 0 {
		t.Fatal("stale LSP command in history")
	}
}

func TestLSPDefinition(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	text := "start\r\n\t😀éfunc"
	d.root = tiny(text)
	d.saved = d.root
	a.lspDefinitions([]lspbridge.Location{{Name: a.activeName(), Line: 1, Character: 4}})
	if d.main().Head != strings.Index(text, "func") {
		t.Fatal(d.main())
	}
	a.lspDefinitions([]lspbridge.Location{{Name: "../outside.go"}})
	if d != a.doc() || !strings.Contains(a.notice, "outside") {
		t.Fatal("accepted outside project", a.notice)
	}
}

func TestLSPOnDemand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell helper")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir)
	a := scrollApp()
	a.root = dir
	a.current().Name = "file.go"
	a.focus = "code"
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	must(t, os.WriteFile(filepath.Join(dir, "qe-lsp"), []byte(`#!/bin/sh
echo started >> starts
while IFS= read -r line; do
  echo "$line" >> requests
  echo '{"Hover":"func demo()"}'
done
echo stopped > stopped
`), 0700))
	a.typed("draft")
	if a.lsp != nil {
		t.Fatal("typing launched LSP")
	}
	wait := func(check func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for !check() {
			if time.Now().After(end) {
				t.Fatal("timed out", a.notice)
			}
			time.Sleep(time.Millisecond)
		}
	}
	for i := 0; i < 2; i++ {
		a.askLSP(lspHover)
		wait(func() bool { a.pollScan(); return a.scanning == nil })
		if a.picker == nil || a.picker.all[0].name != "func demo()" {
			t.Fatal("missing hover", a.notice)
		}
		a.finishCommands(false)
	}
	a.runCommand(command{id: toggleLSP})
	wait(func() bool { _, err := os.Stat(filepath.Join(dir, "stopped")); return err == nil })
	starts, err := os.ReadFile(filepath.Join(dir, "starts"))
	must(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "requests"))
	must(t, err)
	if string(starts) != "started\n" || strings.Count(string(data), `"Text":"draft`) != 2 {
		t.Fatal("lost draft or did not reuse helper")
	}
}
