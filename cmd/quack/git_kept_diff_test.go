package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	// The next session brings the comparisons back too.
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	var saved session
	must(t, json.Unmarshal(data, &saved))
	if len(saved.Tabs) != open+2 || saved.Active != open || saved.Tabs[0].Name != "a.go" || saved.Tabs[0].Diff != nil || saved.Tabs[open].Diff == nil {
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
		if a.inspection() != v || v.selected != -1 || a.revision != nil || a.guestFile() != "" || len(a.Tabs) != 0 || a.focus != "tree" {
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
	closed("opening a commit")
	press(a, "F8", 0)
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

	// With tabs open, closing always selects the one used before.
	a.open("b.go")
	a.openMode("a.go", false)
	file := a.current()
	inspect := func() {
		t.Helper()
		a.chooseHistory(historyIndex(t, a, "change"), -1, false)
		waitHistory(t, a)
		press(a, "F8", 0)
		waitHistory(t, a)
		v = a.inspection()
	}
	selected := func(want *tab) {
		t.Helper()
		if a.current() != want || a.inspection() != nil || a.revision != nil || a.doc() == nil || a.focus != "code" || a.history == nil {
			t.Fatal("expected the file", a.activeName(), a.inspection() != nil, a.focus)
		}
	}
	inspect()
	press(a, "W", ctrl)
	if a.inspection() != v || a.overview() == nil || a.current() != file {
		t.Fatal("closing a file should return to the overview")
	}
	press(a, "W", ctrl)
	if a.inspection() != nil || a.history == nil || a.doc() == nil || a.current() != file {
		t.Fatal("closing the overview should go back")
	}
	inspect()
	a.keepDiff()
	first := a.current()
	step(true)
	waitHistory(t, a)
	a.keepDiff()
	press(a, "W", ctrl)
	if a.current() != first || !a.showingKept() || a.inspection() != v {
		t.Fatal("expected the other comparison from the commit")
	}
	press(a, "W", ctrl)
	if a.overview() == nil || a.inspection() == nil {
		t.Fatal("expected the overview, which is still open")
	}
	press(a, "W", ctrl)
	selected(file)
}

func TestRestoreCommitTabs(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	write("a.go", "package a\n")
	write("b.go", "package b\n")
	run("add", ".")
	run("commit", "-qm", "base")
	id := func(rev string) string {
		out, err := gitRun(context.Background(), root, "", "rev-parse", rev)
		must(t, err)
		return strings.TrimSpace(out)
	}
	base := id("HEAD")
	write("a.go", "package a\n\nvar x int\n")
	write("b.go", "package b\n\nvar y int\n")
	run("commit", "-qam", "change")
	head := id("HEAD")
	a := historyApp(t, root)
	a.palette = &themes[0]
	a.session.capture = a.captureWorld

	// Save the session and open it in another window.
	reopen := func(a *app) *app {
		t.Helper()
		must(t, a.persist())
		data, err := os.ReadFile(a.state)
		must(t, err)
		b := historyApp(t, root)
		b.palette = &themes[0]
		b.graph = nil
		must(t, json.Unmarshal(data, b.session))
		b.restoreDiffs()
		b.loadProject("")
		waitHistory(t, b)
		b.tick()
		if b.returning != nil || b.focus != a.focus {
			t.Fatal("expected the same focus", b.returning != nil, a.focus, b.focus)
		}
		return b
	}
	at := func(a *app, id, file string, kept bool) {
		t.Helper()
		v := a.inspection()
		if v == nil || v.id != id || v.selected < 0 || v.paths[v.selected] != file || a.revision == nil || a.showingKept() != kept || a.comparedFile() != file {
			t.Fatal("wrong file on screen", v != nil, a.comparedFile(), a.revision != nil, a.showingKept())
		}
	}

	// A file open from a commit without a tab of its own.
	a.open("a.go")
	a.toggleHistory()
	waitHistory(t, a)
	a.inspectCommit(head, 0, "b.go", 0)
	waitHistory(t, a)
	at(a, head, "b.go", false)
	a.revision.showDraft(1)
	a = reopen(a)
	at(a, head, "b.go", false)
	if len(a.Tabs) != 1 || a.guestFile() != "b.go" || a.revision.draftPosition() != 1 {
		t.Fatal("the temporary tab changed", len(a.Tabs), a.revision.draftPosition())
	}

	// The commit alone.
	a.closeInspectedFile(a.inspection())
	a = reopen(a)
	if v := a.inspection(); v == nil || v.id != head || v.selected != -1 || a.revision != nil {
		t.Fatal("expected the commit with no file selected")
	}

	// Kept tabs, from a commit and from a comparison.
	a.inspectFile(a.inspection(), 0)
	waitHistory(t, a)
	a.keepDiff()
	a.inspectFile(a.inspection(), 1)
	waitHistory(t, a)
	a.keepDiff()
	a.compareHistory(historyRange{base: historyTarget{id: base, branch: "old"}, target: historyTarget{id: head, branch: "new"}, tips: true}, "b.go")
	waitHistory(t, a)
	a.keepDiff()
	at(a, head, "b.go", true)
	a = reopen(a)
	at(a, head, "b.go", true)
	if len(a.Tabs) != 4 || a.Active != 3 || a.current().title() != "b.go (old → new)" || a.inspection().comparison == nil {
		t.Fatal("wrong comparison", len(a.Tabs), a.Active, a.current().title())
	}
	if a.Tabs[1].diff.revisionPreview != nil {
		t.Fatal("a tab in the background should load once it is selected")
	}
	// Tabs that never loaded survive another restart.
	a = reopen(a)
	a.switchTab(1)
	if !a.showingKept() || a.guestFile() != "" {
		t.Fatal("the tab should take over before it loads")
	}
	waitHistory(t, a)
	at(a, head, "a.go", true)
	v := a.inspection()
	a.switchTab(2)
	waitHistory(t, a)
	at(a, head, "b.go", true)
	if a.inspection() != v || a.focus != "code" || len(a.Tabs) != 4 {
		t.Fatal("the same commit should stay open")
	}

	// A tab can close before it loads.
	a.switchTab(3)
	press(a, "W", ctrl)
	waitHistory(t, a)
	if len(a.Tabs) != 3 {
		t.Fatal("the closed tab came back")
	}
	at(a, head, "b.go", true) // the tab used before

	// A commit that is gone says so and keeps the rest.
	a.switchTab(1)
	waitHistory(t, a)
	must(t, a.persist())
	a.Tabs[1].diff.ref.ID = strings.Repeat("0", 40)
	a.Tabs[2].diff.ref.ID = "--help"
	a = reopen(a)
	if len(a.Tabs) != 2 || a.revision != nil || a.inspection().note == "" || !a.showingKept() {
		t.Fatal("wrong tabs for a missing commit", len(a.Tabs))
	}
	press(a, "W", ctrl)
	a.leaveInspection()
	if len(a.Tabs) != 1 || a.current().Name != "a.go" || a.doc() == nil {
		t.Fatal("expected the file")
	}
}

func TestCommitFileMenus(t *testing.T) {
	root, run := gitFixture(t)
	for _, name := range []string{"a.go", "b.go"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("first\n"), 0644))
	}
	run("add", ".")
	run("commit", "-qm", "base")
	must(t, os.WriteFile(filepath.Join(root, "b.go"), []byte("working\n"), 0644))
	a := historyApp(t, root)
	a.w = 1100
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.h = 700
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "base"), -1, false)
	waitHistory(t, a)
	v := a.inspection()
	row := func(i, button int) {
		s := a.sidebarList()
		a.inspectorPress(event{kind: evDown, button: button, x: 60, y: s.origin() + v.fileRow(i)*s.stride + 4}, s, v)
	}
	row(0, 1)
	a.layoutGuest(800)
	want := "a.go (" + v.id[:7] + ")"
	if a.tabRow.guest.title != want {
		t.Fatal(a.tabRow.guest.title)
	}
	tabContext(t, a, a.guest.x+35)
	m := a.treeMenu
	if m.tab != a.current() || m.tab.title() != want || m.disabled(2) || m.tab.path() != "a.go" {
		t.Fatal("expected a file tab menu before the comparison loaded")
	}
	a.chooseTreeAction(0)
	waitHistory(t, a)
	if !a.current().Pinned || !a.showingKept() || a.revision == nil {
		t.Fatal("pinning lost the pending diff")
	}
	row(1, 3)
	if m := a.treeMenu; m == nil || m.count() != 3 ||
		m.action(0).label != "Open Diff in Tab" || m.action(1).label != "Open Working File in Tab" ||
		m.action(2).label != "Copy Commit ID" || v.selected != 0 {
		t.Fatal("right click should offer file actions without changing selection")
	}
	a.chooseTreeAction(0)
	waitHistory(t, a)
	if !a.showingKept() || a.current().path() != "b.go" || a.current().Preview {
		t.Fatal("expected the second file in a kept diff tab")
	}
	row(1, 3)
	a.chooseTreeAction(1)
	if a.activeName() != "b.go" || a.current().Preview || contents(a.doc().root) != "working\n" {
		t.Fatal("expected the working file in a regular tab")
	}
}

func TestCommitDiffTabWidth(t *testing.T) {
	root, run := gitFixture(t)
	const name = "git_inspector.go"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("package main\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "base")
	a := historyApp(t, root)
	a.w, a.h = 1200, 700
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.open(name)
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "base"), -1, false)
	waitHistory(t, a)
	a.inspectFile(a.inspection(), 0)
	waitHistory(t, a)
	a.layoutGuest(900)
	width, title := a.guest.w, a.tabRow.guest.title
	if width < a.width(&a.italic, title)+tabLabel+tabEnd {
		t.Fatal("initial tab truncated the filename", width, title)
	}
	for _, i := range []int{0, 1} {
		a.switchTab(i)
		a.layoutGuest(900)
		if len(a.tabRow.titles) != 2 {
			t.Fatal("unexpected overview beside file preview")
		}
		if got := a.tabRow.titles[1]; got.w != width || got.label != title {
			t.Fatalf("switching to tab %d changed %q (%d) to %q (%d)", i, title, width, got.label, got.w)
		}
	}
}
