package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestKeepDiffTab(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	write("a.go", "package a\n")
	write("b.go", "package b\n")
	run("add", ".")
	run("commit", "-qm", "base")
	write("a.go", "package a\n\nvar x int\n")
	write("b.go", "package b\n\nvar y int\n")
	run("commit", "-qam", "change")
	a := historyApp(t, root)
	a.palette = &themes[0]
	a.open("a.go")
	open := len(a.Tabs)
	file := a.current()
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "change"), -1, false)
	waitHistory(t, a)
	v := a.inspection()
	s := a.sidebarList()
	click := func(i, clicks int) {
		a.inspectorPress(event{kind: evDown, button: 1, clicks: clicks, x: 60, y: s.origin() + v.fileRow(i)*s.stride + 4}, s, v)
	}
	// The second click can arrive before the comparison does.
	click(1, 1)
	click(1, 2)
	if len(a.Tabs) != open || !v.keep {
		t.Fatal("expected to keep the comparison once it loads")
	}
	waitHistory(t, a)
	if len(a.Tabs) != open+1 || !a.showingKept() || a.inspection() != v || a.guestFile() != "" || a.comparedFile() != "b.go" {
		t.Fatal("the comparison did not become a tab beside its commit")
	}
	kept, p := a.current(), a.revision
	if kept.title() != "b.go ("+v.id[:7]+")" {
		t.Fatal(kept.title())
	}
	// Another file is temporary again. Its tab can be kept too.
	click(0, 1)
	waitHistory(t, a)
	if a.showingKept() || a.guestFile() != "a.go" {
		t.Fatal("another file reused the kept tab")
	}
	click(1, 1)
	if a.revision != p || len(a.Tabs) != open+1 || !a.showingKept() {
		t.Fatal("expected the tab that is already open")
	}
	click(0, 1)
	waitHistory(t, a)
	a.guestPress(event{kind: evDown, button: 1, clicks: 2})
	if len(a.Tabs) != open+2 || a.comparedFile() != "a.go" {
		t.Fatal("double-clicking the tab did not keep it")
	}
	a.leaveInspection()
	a.tick()
	if a.inspection() != nil || !a.showingKept() || a.doc() == nil || !a.doc().readOnly {
		t.Fatal("going back closed the comparison")
	}
	a.switchTab(0)
	if a.revision != nil || a.current() != file || a.doc() != file.doc {
		t.Fatal("expected the file")
	}
	a.switchTab(open)
	a.tick()
	if a.current() != kept || a.revision != p {
		t.Fatal("expected the first comparison")
	}
	opened := a.inspection()
	if opened == nil || opened.id != v.id || opened.paths[opened.selected] != "b.go" || opened.message != v.message || a.focus != "code" {
		t.Fatal("expected its commit beside it, with the file selected")
	}
	a.switchTab(open + 1)
	if a.inspection() != opened || opened.paths[opened.selected] != "a.go" || a.comparedFile() != "a.go" {
		t.Fatal("another tab of the same commit should only change the selection")
	}
	a.leaveInspection()
	if a.inspection() != nil || !a.showingKept() {
		t.Fatal("going back should leave the comparison")
	}
	a.switchTab(open + 1)
	if v := a.inspection(); v == nil || v.paths[v.selected] != "a.go" {
		t.Fatal("selecting the current tab should bring the commit back")
	}
	a.switchTab(open)
	press(a, "S", ctrl)
	if a.dialog != "" || a.saving != nil {
		t.Fatal("saved a comparison")
	}
	// A comparison never opens as an ordinary file in the next session.
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	var saved session
	must(t, json.Unmarshal(data, &saved))
	if len(saved.Tabs) != open || saved.Active != open-1 || saved.Tabs[0].Name != "a.go" {
		t.Fatal("wrong tabs in the session", len(saved.Tabs), saved.Active)
	}
	press(a, "W", ctrl)
	if len(a.Tabs) != open+1 || a.revision == p {
		t.Fatal("the comparison did not close")
	}
}

func TestCloseInspectedFile(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	names := []string{"a.go", "b.go", "c.go"}
	for _, name := range names {
		write(name, "package a\n")
	}
	run("add", ".")
	run("commit", "-qm", "base")
	for _, name := range names {
		write(name, "package a\n\nvar x int\n")
	}
	run("commit", "-qam", "change")
	a := historyApp(t, root)
	a.palette = &themes[0]
	a.open("a.go")
	open, file := len(a.Tabs), a.current()
	a.caption.glyphs = make(map[rune]glyph)
	for _, r := range "3 files changed" {
		a.caption.glyphs[r] = glyph{advance: 6}
	}
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "change"), -1, false)
	waitHistory(t, a)
	v := a.inspection()
	closed := func(how string) {
		t.Helper()
		if a.inspection() != v || v.selected != -1 || a.revision != nil || a.guestFile() != "" || len(a.Tabs) != open || a.focus != "tree" {
			t.Fatal(how, "should close only the file", a.inspection() == v, v.selected, len(a.Tabs), a.focus)
		}
	}
	shows := func(name string) {
		t.Helper()
		waitHistory(t, a)
		if a.inspection() != v || a.comparedFile() != name || a.revision == nil {
			t.Fatal("expected", name, "got", a.comparedFile())
		}
	}
	shows("a.go")
	a.guestPress(event{kind: evDown, button: 2})
	closed("middle click")

	// The arrows pick up from there and wrap around.
	step := func(down bool) {
		b := a.fileSteps(v, a.sidebarList())
		x := b.x + 2
		if down {
			x = b.x + b.w - 8
		}
		if b.w == 0 || !a.overFileSteps(x, b.y+2) {
			t.Fatal("no arrows", b)
		}
		a.mouse(event{kind: evDown, button: 1, x: x, y: b.y + 2})
	}
	for _, tc := range []struct {
		down bool
		want string
	}{{false, "c.go"}, {true, "a.go"}, {true, "b.go"}, {false, "a.go"}} {
		step(tc.down)
		shows(tc.want)
	}
	press(a, "W", ctrl)
	closed("Ctrl+W")
	step(true)
	shows("a.go")

	// A comparison kept in a tab closes the same way.
	a.keepDiff()
	if !a.showingKept() {
		t.Fatal("not kept")
	}
	press(a, "W", ctrl)
	closed("Ctrl+W on a kept tab")
	a.leaveInspection()
	if a.inspection() != nil || a.current() != file || a.doc() != file.doc || file.doc == nil {
		t.Fatal("Back should return to the file")
	}
}
