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
