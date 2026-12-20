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
	a.current().Name = "file.go"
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
		if names["Disable LSP"] != enabled || names["Enable LSP"] == enabled || names["LSP: Go to Definition"] != enabled || names["LSP: Hover"] || names["LSP: Rename Symbol"] != enabled {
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
	a.runCommand(command{id: lspDefinition})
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
	a.lspLocations(lspbridge.Definition, []lspbridge.Location{{Name: a.activeName(), Line: 1, Character: 4}})
	if d.main().Head != strings.Index(text, "func") {
		t.Fatal(d.main())
	}
	a.lspLocations(lspbridge.Definition, []lspbridge.Location{{Name: "../outside.go"}})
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
  echo '{"Definitions":[{"Name":"file.go","Line":0,"Character":1}]}'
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
		a.askLSP(lspDefinition)
		wait(func() bool { a.pollScan(); return a.scanning == nil })
		if a.doc().main().Head != 1 {
			t.Fatal("missing definition", a.notice)
		}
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

func TestSymbolHoverAndMenu(t *testing.T) {
	a := scrollApp()
	a.current().Name = "file.ts"
	a.focused, a.focus = true, "code"
	d := a.doc()
	d.root = tiny("const value = 42\n")
	d.saved = d.root
	x, y := a.codeX()+11*a.cw-1, a.editorList().origin()+a.lh/2
	move := event{kind: evMouse, x: x, y: y}
	a.mouse(move)
	if a.lsp != nil {
		t.Fatal("disabled hover created a client")
	}
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	a.mouse(move)
	h := &a.lsp.hover
	if h.due.IsZero() || h.pending != nil || a.lsp.input != nil {
		t.Fatal("hover must wait for dwell")
	}
	token, anchor, ok := a.symbolAt(x, y)
	if !ok || token != (cursor{6, 11}) {
		t.Fatal(token, anchor)
	}
	if _, _, ok := a.symbolAt(x+1, y); ok {
		t.Fatal("space is not a symbol")
	}
	if _, _, ok := a.symbolAt(x, y+3*a.lh); ok {
		t.Fatal("below document")
	}
	// Supply a delayed result from the previously hovered token.
	h.pending = make(chan hoverResult, 1)
	h.pending <- hoverResult{h.ticket, lspbridge.HoverContent{Hover: "old"}}
	a.mouse(event{kind: evMouse, x: a.codeX() + 1, y: y})
	a.tickHover(time.Now())
	if h.card != nil || !d.main().empty() || d.main().Head != 0 {
		t.Fatal("late hover moved the caret or displayed stale text")
	}
	h.anchor = anchor
	h.due = time.Time{}
	h.pending = make(chan hoverResult, 1)
	h.pending <- hoverResult{h.ticket, lspbridge.HoverContent{Hover: "const value: 42"}}
	a.tickHover(time.Now())
	if h.card == nil || d.main().Head != 0 {
		t.Fatal("hover should appear without moving caret")
	}
	a.key(event{key: "Escape"})
	if h.card != nil {
		t.Fatal("hover survived Escape")
	}
	a.mouse(event{kind: evDown, button: 3, x: x, y: y})
	if a.treeMenu == nil || a.treeMenu.symbolDoc != d || d.main().Head != 6 || a.drag != "" {
		t.Fatal("right click missed token")
	}
	for i, action := range symbolActions {
		if a.treeMenu.action(i).label != action.name || action.method == lspbridge.Hover {
			t.Fatal("incorrect symbol menu", action)
		}
	}
	a.treeMenuKey(event{key: "Up"})
	a.treeMenuKey(event{key: "Return"})
	if a.picker == nil || a.picker.field.text != "value" || a.treeMenu != nil {
		t.Fatal("rename did not use clicked symbol")
	}
	a.finishCommands(false)
	a.stopLSP()
	a.prefs.EnableLSP = false
	a.mouse(event{kind: evDown, button: 3, x: x, y: y})
	if a.treeMenu != nil || a.lsp != nil {
		t.Fatal("disabled symbol menu")
	}
}

func TestRenameAcrossDrafts(t *testing.T) {
	a := scrollApp()
	a.root = t.TempDir()
	a.prefs.EnableLSP = true
	a.Tabs = []*tab{{Name: "one.ts"}}
	initial := "let a = 1\n"
	second := "/*😀*/ a\n"
	for name, text := range map[string]string{"one.ts": initial, "two.ts": second} {
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte(text), 0600))
	}
	must(t, a.loadTab(a.current()))
	defer func() {
		for _, tab := range a.Tabs {
			tab.doc.close()
		}
	}()
	a.doc().apply([]change{{0, 0, "// draft\n"}}, false)
	s, err := a.lspSnapshot(lspbridge.Rename, 13, "answer")
	must(t, err)
	file := func(name string, row, col int) renameFile {
		info, err := os.Stat(filepath.Join(a.root, name))
		must(t, err)
		e := lspbridge.TextEdit{NewText: "answer"}
		e.Range.Start = lspbridge.Position{Line: row, Character: col}
		e.Range.End = lspbridge.Position{Line: row, Character: col + 1}
		return renameFile{name, info, []lspbridge.TextEdit{e}}
	}
	before := a.doc().root
	first := file("one.ts", 1, 4)
	for _, bad := range []renameFile{file("two.ts", 0, 3), file("two.ts", 0, 88), file("two.ts", 1, 3)} {
		if a.applyRename(s, []renameFile{first, bad}) == nil || a.doc().root != before || len(a.Tabs) != 1 {
			t.Fatal("partial rename on invalid UTF-16 position")
		}
	}
	f := file("two.ts", 0, 7)
	must(t, a.applyRename(s, []renameFile{first, f}))
	if len(a.Tabs) != 2 || !a.doc().dirty() {
		t.Fatal("missing second draft")
	}
	for _, tab := range a.Tabs {
		d := tab.doc
		if !strings.Contains(string(d.root.read(0, d.root.len())), "answer") || len(d.carets) != 1 {
			t.Fatal(tab.Name)
		}
		raw, err := os.ReadFile(filepath.Join(a.root, tab.Name))
		must(t, err)
		if strings.Contains(string(raw), "answer") {
			t.Fatal("rename saved without user action")
		}
		d.history(false)
	}
	if a.doc().root != before || a.Tabs[1].doc.dirty() {
		t.Fatal("undo lost existing edits")
	}
	a.doc().apply([]change{{0, 0, "x"}}, false)
	if a.applyRename(s, []renameFile{first, f}) == nil {
		t.Fatal("stale rename applied")
	}
}

func TestHoverLayout(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.Font, a.h, a.w = 16, 500, 370
	// Proportional, monospace and emphasis runs have different advances.
	for f, step := range map[*face]int{&a.ui: 7, &a.code: 10, &a.italic: 8} {
		f.glyphs = make(map[rune]glyph)
		for r := ' '; r <= '~'; r++ {
			f.glyphs[r] = glyph{advance: step}
		}
	}
	sig := "function city(name: string): string"
	text := sig + "\nSee city docs and examples."
	link := strings.Index(text, "docs")
	card := &hoverCard{text: text, mdn: "https://developer.mozilla.org/docs/Web", runs: []lspbridge.HoverRun{
		{Start: 0, End: len(sig), Style: lspbridge.CodeBlock, Language: "typescript"},
		{Start: len(sig) + 5, End: len(sig) + 9, Style: lspbridge.InlineCode},
		{Start: link, End: link + 4, Style: lspbridge.Emphasis, URL: "https://example.com/"},
	}}
	a.layoutHover(card, box{60, 50, 45, 24})
	if len(card.lines) != 3 || card.lines[1].indent == 0 || card.lines[0].cells[0].color != a.purple || card.lines[1].cells[0].color != a.teal {
		t.Fatalf("signature lost highlighting on wrap: %+v", card.lines)
	}
	x, y := card.panel.x+18, card.panel.y+39
	at, url := a.hoverHit(card, x+5*7+4*10+2, y+2*card.step)
	if at != link || url != "https://example.com/" {
		t.Fatal("mixed style link hit", at, link, url)
	}
	start, _ := a.hoverHit(card, x, y)
	end, _ := a.hoverHit(card, x+300, y+card.step)
	if card.text[start:end] != sig {
		t.Fatal("soft wrapping changed selected text", card.text[start:end])
	}
	empty := &hoverCard{text: "\n\ntext", runs: []lspbridge.HoverRun{{End: 1, Style: lspbridge.CodeBlock}}}
	a.layoutHover(empty, box{})
	if len(empty.lines) != 3 || empty.lines[2].cells[0].color != a.fg {
		t.Fatal("empty fence swallowed prose", empty.lines)
	}
}
