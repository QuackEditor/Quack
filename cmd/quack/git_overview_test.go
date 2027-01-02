package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPatch(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	body := strings.Repeat("same\n", 20)
	write("text", "one\n"+body+"last\n")
	write("mode", "script\n")
	write("gone", "-- a line like a header\n")
	write("old name", body)
	write("type", "file\n")
	run("add", ".")
	run("commit", "-qm", "root")
	write("text", "@@ -1 +1 @@\n"+body+"diff --git a/x b/x")
	run("mv", "old name", "new\tname")
	run("rm", "-q", "gone")
	must(t, os.Remove(filepath.Join(root, "type")))
	must(t, os.Symlink("text", filepath.Join(root, "type")))
	write("binary", "a\x00b")
	write("empty", "")
	write("wide", strings.Repeat("é", 50000)+"\nnext\r\n")
	write("wide CR", strings.Repeat("a", overviewText)+"\r"+strings.Repeat("a", 1<<16))
	write("long", strings.Repeat("x\n", overviewFileLines+5))
	run("add", ".")
	run("update-index", "--chmod=+x", "mode")
	run("commit", "-qm", "change")

	ctx := context.Background()
	id, err := gitObject(ctx, root, "HEAD")
	must(t, err)
	c, err := readCommit(ctx, root, id, 0)
	must(t, err)
	list, err := c.readOverview(ctx, root)
	must(t, err)
	if len(list) != len(c.paths) {
		t.Fatal(len(list), c.paths)
	}
	files := map[string]overviewFile{}
	for _, f := range list {
		files[f.name] = f
		if f.stagedFile != c.files[f.name] {
			t.Fatal("a file differs from the sidebar", f.name)
		}
	}
	for name, info := range map[string]string{
		"mode": "Mode changed · 100644 → 100755", "new\tname": "Renamed without changes", "binary": "Binary file", "empty": "Empty file",
	} {
		if f := files[name]; f.info != info || len(f.lines) != 0 {
			t.Errorf("%q: %q", name, f.info)
		}
	}
	text := files["text"]
	if text.added != 2 || text.removed != 2 || len(text.lines) != 12 || text.lines[0].sign != '@' || text.lines[2] != (overviewLine{'+', 0, 1, "@@ -1 +1 @@"}) || text.lines[11] != (overviewLine{'+', 0, 22, "diff --git a/x b/x"}) || text.lines[10].old != 22 {
		t.Error(text.lines)
	}
	if f := files["gone"]; f.removed != 1 || f.lines[1].text != "-- a line like a header" {
		t.Error(f)
	}
	if f := files["type"]; f.added != 1 || f.removed != 1 || len(f.lines) != 4 {
		t.Error("changed type", f)
	}
	if f := files["wide"]; len(f.lines) != 3 || len(f.lines[1].text) > overviewText+3 || !strings.HasSuffix(f.lines[1].text, "…") || strings.ContainsRune(f.lines[1].text, '\uFFFD') || f.lines[2].text != "next" {
		t.Error("wide lines")
	}
	if f := files["wide CR"]; len(f.lines) != 2 || !strings.HasSuffix(f.lines[1].text, "…") {
		t.Error("wide line with a CR at the cut")
	}
	if f := files["long"]; f.added != overviewFileLines+5 || f.left != 6 || len(f.lines) != overviewFileLines {
		t.Error("long file", f.added, f.left, len(f.lines))
	}
	for _, bad := range []string{"junk", ":1 2 3 4 M\x00a\x00\x00diff --git a/a b/a\n@@ -1 +1 @@\n?x\n", ":1 2 3 4 M\x00a\x00\x00diff --git a/a b/a\ndiff --git a/b b/b\n"} {
		if _, err := readPatch(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestCommitOverview(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	line := func(n int, s string) string { return strings.Repeat("\n", n) + s + "\n" }
	write("a.go", line(60, "end"))
	write("b.go", line(60, "end"))
	run("add", ".")
	run("commit", "-qm", "base")
	write("a.go", "first\n"+line(60, "last"))
	write("b.go", strings.Repeat("new line\n", 80)+line(60, "end"))
	run("commit", "-qam", "change")
	a := historyApp(t, root)
	a.w, a.h, a.Width = 900, 500, 260
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.toggleHistory()
	waitHistory(t, a)
	a.layoutGuest(600)
	a.chooseHistory(historyIndex(t, a, "change"), -1, false)
	a.layoutGuest(600)
	start := a.tabRow.last
	a.animateTabs(start.Add(tabResizeTime / 2))
	a.layoutGuest(600)
	half := a.overviewTab.w
	a.animateTabs(start.Add(tabResizeTime))
	a.layoutGuest(600)
	if half <= tabOverlap || half >= a.overviewTab.w {
		t.Fatal("commit preview did not grow", half, a.overviewTab)
	}
	waitHistory(t, a)
	v, o := a.inspection(), a.overview()
	if o == nil || v.selected != -1 || a.doc() != nil || len(o.files) != 2 || o.added != 82 || o.removed != 1 {
		t.Fatal("expected every change", o)
	}
	a.codeView()
	s := a.overviewList()
	click := func(e event) {
		e.kind, e.button = evDown, 1
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
	}
	y := func(row int) int { s := a.overviewList(); return s.origin() + row*s.stride + 2 }

	// Copy lines of the page.
	click(event{x: 500, y: y(2)})
	click(event{x: 500, y: y(3), shift: true})
	if got := o.selection(); a.focus != "code" || got != "first\n\n" {
		t.Fatalf("%q", got)
	}

	// The header stays on top until the next one pushes it out.
	o.row = position(o.heads[1] - 5)
	if file, top := a.pinnedFile(a.overviewList()); file != 0 || top != s.top() {
		t.Fatal("not pinned", file, top)
	}
	o.row = position(o.heads[1] + 10)
	if r, ok := a.overviewAt(500, s.top()+2); !ok || r.file != 1 || r.line != overviewHead {
		t.Fatal("wrong header", r)
	}

	// All of a header is part of it, above its own row too.
	o.row = position(o.heads[1] - 5)
	for dy, want := range map[int]int{-a.overviewRise() - 1: overviewGap, -a.overviewRise(): overviewHead, a.lh - 1: overviewHead, a.lh: 0} {
		if r, ok := a.overviewAt(500, y(o.heads[1])-2+dy); !ok || r.file != 1 || r.line != want {
			t.Fatal("header height", dy, r)
		}
	}
	o.row = position(o.heads[1] + 10)

	// Folding from the pinned header keeps that header in view.
	rows := len(o.rows)
	click(event{x: a.Width + 12, y: s.top() + 2})
	if !o.files[1].folded || len(o.rows) >= rows || int(o.row) > o.heads[1] {
		t.Fatal("not folded")
	}
	a.codeView()
	a.foldOverview(o, 1)

	// The wheel and keys scroll. Another width keeps the line on top.
	o.row = position(o.heads[1] + 10)
	at := o.rows[int(o.row)]
	a.Width = 300
	a.overviewList()
	if got := o.rows[int(o.row)]; got.file != at.file || got.line != at.line {
		t.Fatal("lost the place")
	}
	a.Width = 260
	a.focus = "tree" // as after opening the commit
	a.stopScroll()
	o.row = 0
	next := func(mod modifiers) overviewSpot {
		press(a, "F7", mod)
		r := o.rows[int(a.overviewList().destination())/a.lh+1]
		return overviewSpot{r.file, r.line}
	}
	first, second := next(0), next(0)
	if o.files[first.file].lines[first.line].sign != '@' || !first.before(second) || next(shift) != first {
		t.Fatal("F7", first, second)
	}
	a.focus = "code"
	press(a, "Home", 0)
	if a.overviewList().destination() != 0 {
		t.Fatal("Home")
	}
	a.stopScroll()
	o.row = 0
	a.scroll(event{kind: evWheel, x: 500, y: 300, dy: -3})
	if a.overviewList().destination() <= 0 {
		t.Fatal("wheel")
	}
	a.stopScroll()
	o.row = 0
	a.overviewList()

	// A double click opens the file there. Going back preserves the scroll position.
	o.row = position(o.heads[1] + 6)
	want := o.files[1].lines[o.rows[int(o.row)+3].line].line
	row := o.row
	click(event{x: 500, y: y(int(o.row) + 3), clicks: 2})
	waitHistory(t, a)
	if v.selected != 1 || a.revision == nil || a.overview() != nil {
		t.Fatal("file not open")
	}
	if got := a.revision.draft.root.prefix(a.revision.draft.main().Head).lines + 1; got != want {
		t.Fatal("wrong line", got, want)
	}
	a.returnToOverview(v)
	if a.overview() != o || o.busy() || o.row != row {
		t.Fatal("the page was not kept")
	}

	// A header opens its file, and the files heading goes back.
	o.row = 0
	click(event{x: a.Width + 80, y: y(0)})
	waitHistory(t, a)
	if v.selected != 0 || a.revision == nil {
		t.Fatal("header did not open the file")
	}
	list := a.sidebarList()
	click(event{x: 14, y: list.origin() + (v.messageRows+1)*list.stride + 4})
	if a.overview() != o {
		t.Fatal("the heading did not return")
	}

	// The place is part of the session.
	o.row = 7
	if saved := a.current().diff.save(); !a.showingKept() || saved.Row != 7 {
		t.Fatal("place not saved", saved)
	}
}

func overviewGlyphs(a *app) {
	for _, r := range "→−" {
		a.small.glyphs[r] = a.small.glyphs['.']
	}
	a.files, a.italic, a.ui, a.code = a.small, a.small, a.small, a.small
}

func TestKeepOverview(t *testing.T) {
	root, run := gitFixture(t)
	commit := func(s string) {
		must(t, os.WriteFile(filepath.Join(root, "a.go"), []byte(s), 0644))
		must(t, os.WriteFile(filepath.Join(root, "b.go"), []byte(s), 0644))
		run("add", ".")
		run("commit", "-qm", s)
	}
	commit("one")
	commit("two")
	commit("three")
	a := historyApp(t, root)
	a.w, a.h, a.Width = 1100, 500, 260
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.session.capture = a.captureWorld
	a.toggleHistory()
	waitHistory(t, a)
	open := func(subject string) *commitOverview {
		t.Helper()
		if a.inspection() != nil {
			a.leaveInspection()
		}
		a.chooseHistory(historyIndex(t, a, subject), -1, false)
		waitHistory(t, a)
		if a.overview() == nil {
			t.Fatal("no overview")
		}
		a.layoutGuest(700)
		a.animateTabs(a.tabRow.last.Add(tabResizeTime))
		a.layoutGuest(700)
		return a.overview()
	}
	press2 := func(b box, x, clicks int) {
		a.mouse(event{kind: evDown, button: 1, clicks: clicks, x: b.x + x, y: b.y + b.h/2})
		a.mouse(event{kind: evUp, button: 1, x: b.x + x, y: b.y + b.h/2})
		waitHistory(t, a)
		a.layoutGuest(700)
	}

	// A file replaces the temporary overview. Closing it leaves the commit.
	open("two")
	id := a.inspection().id
	press(a, "F8", 0)
	waitHistory(t, a)
	a.layoutGuest(700)
	if a.guest.w == 0 || a.overviewTab.w != 0 || a.overviewSelected() {
		t.Fatal("expected only the file preview", a.overviewTab, a.guest)
	}
	a.closePreview()
	a.layoutGuest(700)
	if a.inspection() != nil || a.history == nil || a.overview() != nil || a.guest.w != 0 || a.overviewTab.w != 0 || len(a.Tabs) != 0 {
		t.Fatal("closing the file revived the overview")
	}

	// A double click keeps it beside the next commit.
	one := open("two")
	press2(a.overviewTab, 60, 1)
	press2(a.overviewTab, 60, 2)
	if len(a.Tabs) != 1 || a.overview() != one || !a.showingKept() || a.overviewTab.w != 0 || a.current().title() != "Changes ("+id[:7]+")" {
		t.Fatal("not kept", len(a.Tabs))
	}
	two := open("three")
	if two == one || a.showingKept() || a.overviewTab.w == 0 || len(a.Tabs) != 1 {
		t.Fatal("expected a second overview")
	}
	a.keepDiff()
	a.layoutGuest(700)
	a.switchTab(0)
	if a.overview() != one || a.inspection().id != id || !a.showingKept() {
		t.Fatal("wrong overview")
	}
	// Opening the commit again selects the tab that has it.
	if open("three") != two || a.Active != 1 || len(a.Tabs) != 2 {
		t.Fatal("expected the kept tab")
	}
	// Files still open from it, and closing them returns to it.
	press(a, "F8", 0)
	waitHistory(t, a)
	if a.showingKept() || a.guestFile() != "a.go" {
		t.Fatal("no file")
	}
	press(a, "W", ctrl)
	if a.overview() != two || !a.showingKept() {
		t.Fatal("did not return to the kept overview")
	}
	// Going back leaves the tab, with its page still on screen.
	a.leaveInspection()
	if a.inspection() != nil || a.overview() != two || !a.showingKept() {
		t.Fatal("the tab lost its page")
	}
	a.codeView()
	a.openOverview(two, two.rows[0])
	waitHistory(t, a)
	if a.revision == nil || a.inspection() == nil {
		t.Fatal("could not open a file without the commit")
	}
	a.closePreview()

	// Both tabs return with the session.
	two.row = 1
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	b := historyApp(t, root)
	b.palette, b.graph = &themes[0], nil
	must(t, json.Unmarshal(data, b.session))
	b.restoreDiffs()
	b.loadProject("")
	waitHistory(t, b)
	b.tick()
	if len(b.Tabs) != 2 || b.Active != 1 || b.overview() == nil || !b.showingKept() || b.overview().row != 1 {
		t.Fatal("tabs not restored", len(b.Tabs))
	}
	b.switchTab(0)
	waitHistory(t, b)
	if b.overview() == nil || b.inspection().id != id {
		t.Fatal("the other tab did not load")
	}

	// Closing a kept overview selects the tab before it, then goes back.
	press(a, "W", ctrl)
	if len(a.Tabs) != 1 || a.overview() != one {
		t.Fatal("expected the other overview")
	}
	press(a, "W", ctrl)
	if len(a.Tabs) != 0 || a.inspection() != nil || a.overview() != nil {
		t.Fatal("closing the last overview should go back")
	}
}

func TestDoubleClickCommitKeepsOverview(t *testing.T) {
	a, _ := graphPanelApp(t)
	click := func(i, clicks int, y func() int) {
		t.Helper()
		x := a.historyLayout(&a.commits().rows[i]).hash + 2
		at := y()
		for n := 1; n <= clicks; n++ {
			a.mouse(event{kind: evDown, button: 1, clicks: n, x: x, y: at})
			a.mouse(event{kind: evUp, button: 1, clicks: n, x: x, y: at})
		}
		waitGraph(t, a)
	}
	row := func(i int) func() int {
		return func() int {
			s := a.graphPane().scrollList
			if !a.listInPanel() {
				s = a.sidebarList()
			}
			return s.origin() + i*s.stride + s.stride/2
		}
	}
	check := func(want int, id string) {
		t.Helper()
		if v := a.inspection(); len(a.Tabs) != want || v == nil || v.id != id || a.overview() == nil {
			t.Fatal("wrong tabs", len(a.Tabs), want)
		}
	}
	clickBranch(a)
	waitGraph(t, a)
	open := len(a.Tabs)
	rows := a.commits().rows
	click(0, 1, row(0))
	check(open, rows[0].id)
	click(0, 2, row(0))
	check(open+1, rows[0].id)
	if !a.showingKept() {
		t.Fatal("not kept")
	}
	click(0, 2, row(0)) // already kept
	check(open+1, rows[0].id)
	click(1, 1, row(1))
	check(open+1, rows[1].id)
	if a.showingKept() {
		t.Fatal("a single click kept the commit")
	}
	a.leaveInspection()

	// In the full list the commit covers the row before the second click.
	a.toggleHistory()
	waitGraph(t, a)
	if a.listInPanel() {
		t.Fatal("expected the full list")
	}
	click(1, 2, row(1))
	check(open+2, rows[1].id)
	if !a.showingKept() || a.graphBar().w == 0 != !a.graphPanelOpen() {
		t.Fatal("not kept from the list")
	}
}

func TestCommitStaysAcrossTabs(t *testing.T) {
	root, run := gitFixture(t)
	for _, s := range []string{"one", "two", "three"} {
		must(t, os.WriteFile(filepath.Join(root, "a.go"), []byte(s), 0644))
		must(t, os.WriteFile(filepath.Join(root, "b.go"), []byte(s), 0644))
		run("add", ".")
		run("commit", "-qm", s)
	}
	a := historyApp(t, root)
	a.palette = &themes[0]
	a.open("a.go")
	a.keepPreview()
	file := a.current()
	a.toggleHistory()
	waitHistory(t, a)
	open := func(subject string) {
		t.Helper()
		if a.inspection() != nil {
			a.leaveInspection()
		}
		if a.history == nil {
			a.toggleHistory()
			waitHistory(t, a)
		}
		a.chooseHistory(historyIndex(t, a, subject), -1, false)
		waitHistory(t, a)
	}
	tabs := func(want ...string) {
		t.Helper()
		var got []string
		for _, t := range a.Tabs {
			got = append(got, t.title())
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatal("wrong tabs", got, want)
		}
	}
	open("two")
	id := a.inspection().id[:7]
	whole, one := "Changes ("+id+")", a.overview()

	// The overview waits while the file is on screen.
	a.switchTab(0)
	if a.current() != file || a.inspection() != nil || a.doc() == nil {
		t.Fatal("the file is not on screen")
	}
	tabs("a.go", whole)
	a.switchTab(1)
	if a.overview() != one || !a.showingKept() || a.inspection() == nil || a.inspection().ref.ID[:7] != id {
		t.Fatal("the overview is not on screen")
	}

	// A temporary overview already in the tab strip is replaced too.
	press(a, "F8", 0)
	waitHistory(t, a)
	tabs("a.go")
	a.switchTab(0)
	tabs("a.go", "a.go ("+id+")")
	a.switchTab(1)
	a.returnToOverview(a.inspection())
	waitHistory(t, a)
	tabs("a.go", whole)
	if !a.current().Preview || !a.showingKept() {
		t.Fatal("expected only the overview preview after returning")
	}
	// Explicitly keeping the overview lets files open beside it.
	a.keepPreview()
	one = a.overview()
	press(a, "F8", 0)
	waitHistory(t, a)
	p := a.revision
	a.switchTab(0)
	tabs("a.go", whole, "a.go ("+id+")")
	a.switchTab(2)
	if a.revision != p || a.comparedFile() != "a.go" {
		t.Fatal("the comparison is not on screen")
	}
	// Another file takes its place.
	press(a, "F8", 0)
	waitHistory(t, a)
	tabs("a.go", whole)
	if a.guestFile() != "b.go" {
		t.Fatal("expected the next file")
	}
	a.switchTab(1)
	tabs("a.go", whole, "b.go ("+id+")")
	a.switchTab(2)
	press(a, "W", ctrl)
	tabs("a.go", whole)
	if a.overview() != one {
		t.Fatal("closing the file should return to the overview")
	}

	// An ordinary preview leaves the kept overview in place.
	a.openMode("b.go", true)
	tabs("a.go", whole, "b.go")
	a.removeTab(2, false)
	if a.overview() != one {
		t.Fatal("expected the tab used before")
	}

	// Closing the kept overview also dismisses the temporary file beside it.
	press(a, "F8", 0)
	waitHistory(t, a)
	a.switchTab(1)
	tabs("a.go", whole, "a.go ("+id+")")
	press(a, "W", ctrl)
	tabs("a.go")
	if a.current() != file || a.inspection() != nil || a.doc() == nil {
		t.Fatal("closing should go back to the file")
	}

	// Another commit replaces a temporary one, but not a kept one.
	open("two")
	a.switchTab(0)
	open("three")
	tabs("a.go")
	a.switchTab(0)
	if len(a.Tabs) != 2 || a.Tabs[1].title() == whole {
		t.Fatal("expected the second commit")
	}
	next := a.Tabs[1].title()
	a.switchTab(1)
	a.keepPreview()
	a.switchTab(0)
	open("two")
	a.switchTab(0)
	tabs("a.go", next, whole)

	// Switching before the commit has loaded loads it later.
	open("one")
	a.leaveInspection()
	a.chooseHistory(historyIndex(t, a, "two"), -1, false)
	a.switchTab(0)
	tabs("a.go", next, whole)
	a.switchTab(2)
	waitHistory(t, a)
	if a.overview() == nil || a.inspection().id[:7] != id {
		t.Fatal("the commit did not load")
	}
}

func TestCommitPreviewFirstDrag(t *testing.T) {
	root, run := gitFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("first\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "base")
	for _, state := range []string{"loading", "loaded"} {
		t.Run(state, func(t *testing.T) {
			a := historyApp(t, root)
			a.w, a.h, a.Width = 1100, 600, 260
			prepareStatusPainter(a)
			overviewGlyphs(a)
			a.openMode("a.go", false)
			file := a.current()
			a.toggleHistory()
			waitHistory(t, a)
			a.chooseHistory(historyIndex(t, a, "base"), -1, false)
			waitHistory(t, a)
			a.layoutGuest(700)
			v := a.inspection()
			s := a.sidebarList()
			a.inspectorPress(event{kind: evDown, button: 1, x: 60, y: s.origin() + v.fileRow(0)*s.stride + 4}, s, v)
			a.layoutGuest(700)
			if a.guest.w == 0 || a.overviewTab.w != 0 {
				t.Fatal("file must replace the overview")
			}
			if state == "loaded" {
				waitHistory(t, a)
			}
			// Motion and release can precede the next paint.
			x := a.guest.x + 35
			a.mouse(event{kind: evDown, button: 1, x: x, y: tabMid})
			a.mouse(event{kind: evMouse, x: a.Width + 15, y: tabMid})
			a.mouse(event{kind: evUp, button: 1, x: a.Width + 15, y: tabMid})
			waitHistory(t, a)
			if len(a.Tabs) != 2 || a.Active != 0 || !a.current().Preview || a.Tabs[1] != file || !a.showingKept() || a.comparedFile() != "a.go" {
				t.Fatal("first drag did not move the preview", len(a.Tabs), a.Active)
			}
			press(a, "W", ctrl)
			a.layoutGuest(700)
			if len(a.Tabs) != 1 || a.current() != file || a.inspection() != nil || a.revision != nil || a.guest.w != 0 || a.overviewTab.w != 0 {
				t.Fatal("closing the moved preview should leave only the original file")
			}
		})
	}
}
