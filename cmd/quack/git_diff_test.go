package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func waitDiff(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.pollDiff(time.Now().Add(time.Second))
		if a.changes.result == nil && a.changes.due.IsZero() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("git diff timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestGitHunks(t *testing.T) {
	root, run := gitFixture(t)
	dir := filepath.Join(root, "nested")
	must(t, os.Mkdir(dir, 0700))
	name := "-[a] file.txt"
	path := filepath.Join(dir, name)
	write := func(s string) { t.Helper(); must(t, os.WriteFile(path, []byte(s), 0600)) }
	write("remove\nkeep\nold\nold2\nkeep2\nend\n")
	run("add", ".")
	run("commit", "-qm", "fixture")
	write("keep\nchanged\nkeep2\nend\n")
	run("add", ".")
	disk := "keep\nchanged\nkeep2\nnew\nend\n"
	write(disk)
	a := scrollApp()
	a.session = &session{root: dir, Width: 200}
	a.open(name)
	d := a.doc()
	defer d.close()
	defer a.changes.stop()
	a.git.gitStatus = readGitStatus(context.Background(), dir, gitStatus{})
	if !a.git.mark(name).staged || !a.git.mark(name).unstaged {
		t.Fatal("expected staged and unstaged changes")
	}
	waitDiff(t, a)
	want := []gitHunk{{0, 0, 0, 1, 0}, {1, 1, 2, 2, 1}, {3, 1, 5, 0, 3}}
	if !slices.Equal(a.changes.hunks, want) || contents(a.changes.before) != "remove\nold\nold2\n" {
		t.Fatalf("disk diff: %+v %q", a.changes.hunks, contents(a.changes.before))
	}
	d.set(point(d.root.len()))
	a.typed("draft")
	a.pollDiff(time.Now())
	if a.changes.due.IsZero() || a.changes.result != nil {
		t.Fatal("draft diff not debounced")
	}
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, append(want, gitHunk{5, 1, 6, 0, 3})) {
		t.Fatal("missing unsaved insertion", a.changes.hunks)
	}
	got, err := os.ReadFile(path)
	must(t, err)
	if string(got) != disk {
		t.Fatal("diff wrote to the editor file")
	}
	a.key(event{ctrl: true, key: "Z"})
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, want) {
		t.Fatal("undo did not update hunks")
	}
	run("add", ".")
	run("commit", "-qm", "include changes")
	a.git.gitStatus = readGitStatus(context.Background(), dir, a.git.gitStatus)
	waitDiff(t, a)
	if len(a.changes.hunks) > 0 {
		t.Fatal("commit left stale markers")
	}
	d.set(point(0))
	a.typed("hello")
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, []gitHunk{{0, 1, 0, 1, 0}}) {
		t.Fatal("draft on clean file", a.changes.hunks)
	}
	run("mv", "nested/"+name, "nested/new.txt")
	a.current().Name = "new.txt"
	a.git.gitStatus = readGitStatus(context.Background(), dir, a.git.gitStatus)
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, []gitHunk{{0, 1, 0, 1, 0}}) {
		t.Fatal("rename lost original text", a.changes.hunks)
	}
	d.set(cursor{0, d.root.len()})
	d.erase(true, false)
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, []gitHunk{{removed: 5}}) || contents(a.changes.before) != disk {
		t.Fatal("empty draft lost the deletion", a.changes.hunks)
	}
	if h, _ := a.gutterHit(a.markerX(), bar+codePad-2); h == nil {
		t.Fatal("cannot click the deletion above the first line")
	}
}

func TestNewFileHunk(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.git.gitStatus = parseGitStatus("# branch.head main\x00? a.go\x00! b.go\x00", "")
	waitDiff(t, a)
	if !slices.Equal(a.changes.hunks, []gitHunk{{added: 1}}) {
		t.Fatal("extra trailing row marked", a.changes.hunks)
	}
	a.doc().set(point(a.doc().root.len()))
	a.typed("draft")
	waitDiff(t, a)
	if a.changes.hunks[0].added != 2 {
		t.Fatal("missing final line")
	}
	a.open("b.go")
	waitDiff(t, a)
	if len(a.changes.hunks) != 0 {
		t.Fatal("ignored file has markers")
	}
}

func TestInlineDiff(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.src = &source{}
	d.row = 4.25
	a.h = bar + statusHeight + 10*a.lh
	g := &a.changes
	g.name, g.snapshot = a.activeName(), d.root
	g.hunks = []gitHunk{{line: 5, added: 2, removed: 2}, {line: 8, removed: 1}, {line: 10, added: 1}}
	g.before = tiny("old\n" + strings.Repeat("x", 200) + "\nlast\n")
	click := func(x, y int) {
		a.mouse(event{kind: evDown, x: x, y: y, clicks: 1, button: 1})
		a.mouse(event{kind: evUp, x: x, y: y, clicks: 1, button: 1})
	}
	top := func(row int) int { return a.editorList().origin() + row*a.lh }
	x := a.markerX()
	before := d.main()
	click(x, top(6)+5)
	if g.open != &g.hunks[0] || a.editorList().count != d.root.lines()+3 || d.main() != before || a.drag != "" {
		t.Fatal("second changed row should open the full hunk without moving cursor")
	}
	if a.editorColumns().count != 203 {
		t.Fatal("removed line not horizontally scrollable")
	}
	click(a.codeX()+30, top(6)+5)
	if d.main() != before || g.open == nil {
		t.Fatal("click edited a virtual row")
	}
	click(a.codeX()+20, top(9)+5)
	if d.main().Head != d.root.start(6)+2 {
		t.Fatal("wrong position below diff", d.main())
	}
	click(x, top(11)-3)
	if g.open != &g.hunks[1] {
		t.Fatal("missed deletion boundary below expanded hunk")
	}
	a.key(event{key: "Escape"})
	if g.open != nil || d.row != 4.25 || d.main().Head != d.root.start(6)+2 {
		t.Fatal("escape changed scroll or selection")
	}
	a.prefs.LineNumbers = false
	click(a.markerX(), top(10)+2)
	if g.open != &g.hunks[2] {
		t.Fatal("markers require line numbers")
	}
	click(a.codeRight()-15, top(10)+10)
	if g.open != nil {
		t.Fatal("header did not dismiss diff")
	}
	a.prefs.LineNumbers = true
	click(x-12, top(5)+10)
	if d.main() != (cursor{d.root.start(5), d.root.start(6)}) {
		t.Fatal("line number no longer selects a line")
	}
	click(x, top(5)+10)
	a.typed("hi")
	if g.open != nil || string(d.root.read(d.root.start(5), d.root.start(5)+2)) != "hi" {
		t.Fatal("editing with diff open")
	}
}

func TestLargeAdditionKeepsViewport(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.row = 70.24
	g := &a.changes
	g.name, g.snapshot = a.activeName(), d.root
	g.hunks = []gitHunk{{added: 100}}
	x, y := a.markerX(), bar+2*a.lh
	before := a.at(a.codeX(), y)
	h, _ := a.gutterHit(x, y)
	if h == nil {
		t.Fatal("missing addition in scrolled view")
	}
	a.toggleHunk(h)
	if a.at(a.codeX(), y) != before {
		t.Fatal("opening an addition jumped to the start of the file")
	}
	a.editorList().moveTo(81*a.lh + 3)
	a.closeHunk()
	if a.editorList().offset() != 80*a.lh+3 {
		t.Fatal("closing the diff left an extra row in the scroll offset")
	}
}
