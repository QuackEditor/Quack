package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitWorkingActions(t *testing.T) {
	root, run := gitFixture(t)
	name := "height.txt"
	path := filepath.Join(root, name)
	write := func(s string) { must(t, os.WriteFile(path, []byte(s), 0644)) }
	write("100\nkeep\nfooter")
	run("add", ".")
	run("commit", "-qm", "initial")
	write("120\nkeep\nfooter")
	run("add", ".")
	write("130\nkeep\nother")
	a := historyApp(t, root)
	a.h = 550
	a.open(name)
	d := a.doc()
	d.apply([]change{{0, 3, "140\nmore"}}, false)
	a.toggleGitView()
	waitDiff(t, a)
	p := a.revision
	if p == nil || !p.right || !p.working || len(p.hunks) != 2 || contents(p.old.root) != "120\nkeep\nfooter" {
		t.Fatal("missing working comparison")
	}
	click := func(row int) {
		t.Helper()
		x := a.Width + a.documentGutter(p.old) - 8
		a.revisionPress(event{button: 3, x: x, y: a.editorList().origin() + row*a.lh + 4})
	}
	click(1)
	if a.treeMenu != nil {
		t.Fatal("alignment padding offered a change")
	}
	click(0)
	if a.treeMenu == nil || a.treeMenu.action(0).label != "Stage This Change" || a.treeMenu.action(1).label != "Restore This Change" {
		t.Fatal("missing block menu")
	}
	a.chooseTreeAction(1)
	awaitScan(t, a)
	if contents(d.root) != "120\nkeep\nother" {
		t.Fatal(contents(d.root), a.notice)
	}
	press(a, "Z", ctrl)
	waitDiff(t, a)
	if contents(d.root) != "140\nmore\nkeep\nother" {
		t.Fatal("missing undo", contents(d.root))
	}
	click(0)
	a.chooseTreeAction(0)
	if a.dialog != "stage" {
		t.Fatal("missing save prompt")
	}
	press(a, "Escape", 0)
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "130\nkeep\nother" {
		t.Fatal("cancel wrote to disk")
	}
	click(0)
	a.chooseTreeAction(0)
	press(a, "Return", 0)
	a.finishSave(true)
	waitGitAction(t, a)
	gitText(t, root, ":height.txt", "140\nmore\nkeep\nfooter")
	b, err = os.ReadFile(path)
	must(t, err)
	if string(b) != "140\nmore\nkeep\nother" {
		t.Fatal(string(b))
	}
}

func TestGitPickBothPanes(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	name := "values.txt"
	write := func(s string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644))
	}
	write("100\r\nkeep\r\nend")
	run("add", ".")
	run("commit", "-qm", "base")
	write("120\r\nkeep\r\nstaged")
	run("add", ".")
	write("130\r\nkeep\r\nunstaged")
	a := historyApp(t, root)
	a.h = 550
	a.open(name)
	d := a.doc()
	d.apply([]change{{0, 3, "140"}}, false)
	d.set(point(2))
	before, caret := d.root, d.main()
	a.toggleGitView()
	waitDiff(t, a)
	a.open(name)
	waitDiff(t, a)
	if p := a.revision; p == nil || !p.working || p.draft != d {
		t.Fatal("reopening a file lost its working comparison")
	}
	e := entry{name: name, staged: true}
	a.openReview(e)
	waitReview(t, a)
	p := a.revision
	if p == nil || len(p.hunks) != 2 {
		t.Fatal("missing staged preview")
	}
	y := a.editorList().origin() + 3
	for _, x := range []int{a.Width + 90, a.revisionDivider() + 90} {
		a.revisionPress(event{button: 1, ctrl: true, x: x, y: y})
	}
	a.revisionPress(event{button: 3, x: a.Width + 90, y: y})
	if m := a.treeMenu; m == nil || m.action(0).label != "Unstage Selection" || !m.git.selection.added[0] || !m.git.selection.removed[0] {
		t.Fatal("missing combined selection")
	}
	a.chooseTreeAction(0)
	waitGitAction(t, a)
	gitText(t, root, ":values.txt", "100\r\nkeep\r\nstaged")
	if d.root != before || d.main() != caret || !d.dirty() {
		t.Fatal("unstaging changed the draft")
	}
	b, err := os.ReadFile(filepath.Join(root, name))
	must(t, err)
	if string(b) != "130\r\nkeep\r\nunstaged" {
		t.Fatal("unstaging wrote to disk")
	}
}

func TestGitWorkingStaleRestore(t *testing.T) {
	root, run := gitFixture(t)
	path := filepath.Join(root, "values.txt")
	must(t, os.WriteFile(path, []byte("first\nlast"), 0644))
	run("add", ".")
	run("commit", "-qm", "initial")
	must(t, os.WriteFile(path, []byte("first\n"), 0644))
	a := historyApp(t, root)
	a.h = 550
	a.open("values.txt")
	d := a.doc()
	a.toggleGitView()
	waitDiff(t, a)
	p := a.revision
	if p == nil || len(p.hunks) != 1 || p.hunks[0].added != 0 {
		t.Fatal("missing final deletion")
	}
	a.restoreWorking(p, &p.hunks[0])
	awaitScan(t, a)
	if contents(d.root) != "first\nlast" {
		t.Fatal("lost unterminated final line", contents(d.root))
	}
	press(a, "Z", ctrl)
	waitDiff(t, a)
	p = a.revision
	run("add", ".")
	a.restoreWorking(p, &p.hunks[0])
	awaitScan(t, a)
	if contents(d.root) != "first\n" || a.notice != errChangeMoved.Error() {
		t.Fatal("restored a stale revision", contents(d.root), a.notice)
	}
	gitText(t, root, ":values.txt", "first\n")
}
