package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func treeContext(t *testing.T, a *app, name string) {
	t.Helper()
	s := a.sidebarList()
	i := 0
	if name != "" {
		for i < len(a.entries) && a.entries[i].name != name {
			i++
		}
		if i == len(a.entries) {
			t.Fatal("missing tree entry", name)
		}
		s.reveal(i, 0)
	}
	y := s.origin() + i*s.stride + s.stride/2
	if name == "" {
		s.moveTo(0)
		y = bar + 1 // padding above the first row
	}
	a.mouse(event{kind: evDown, x: 68, y: y, button: 3})
	a.mouse(event{kind: evUp, x: 68, y: y, button: 3})
	if a.treeMenu == nil || a.treeMenu.item.name != name || a.naming != nil {
		t.Fatalf("menu for %q: %+v", name, a.treeMenu)
	}
}

func clickTreeAction(t *testing.T, a *app, i int) {
	t.Helper()
	r := a.treeMenuLayout().rows[i]
	if r.w == 0 {
		t.Fatal("missing action", i)
	}
	a.mouse(event{kind: evMouse, x: r.x + 6, y: r.y + 12})
	if a.treeMenu.selected != i {
		t.Fatal("hovered wrong action")
	}
	a.mouse(event{kind: evDown, button: 1, x: r.x + 6, y: r.y + 12})
	if a.treeMenu == nil {
		t.Fatal("tree action ran before release")
	}
	a.mouse(event{kind: evUp, button: 1, x: r.x + 6, y: r.y + 12})
	if a.treeMenu != nil || a.naming == nil || a.dialog != treeActions[i].mode {
		t.Fatal("did not start naming", a.dialog, a.notice)
	}
}

func waitForCopy(t *testing.T, a *app) {
	t.Helper()
	if a.copying == nil {
		t.Fatal("copy did not start", a.notice)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.copying != nil {
		a.finishCopy()
		if time.Now().After(deadline) {
			t.Fatal("copy timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTreeMenuTargetAndDismissal(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.h = 480
	a.win = &window{}
	treeContext(t, a, "b.go")
	a.typed("hidden")
	if a.doc().dirty() || a.activeName() != "a.go" {
		t.Fatal("menu affected the editor")
	}
	press(a, "Up", 0)
	if a.treeMenu.selected != 4 {
		t.Fatal("up did not wrap")
	}
	press(a, "Escape", 0)
	treeContext(t, a, "b.go")
	a.mouse(event{kind: evDown, x: 52, y: bar + treePad + 3*a.sidebarList().stride + 2, button: 1})
	if a.treeMenu != nil || a.activeName() != "a.go" {
		t.Fatal("dismissal click opened a file")
	}
	a.mouse(event{kind: evDown, x: 75, y: a.contentBottom() - 2, button: 3})
	if a.treeMenu == nil || a.treeMenu.count() != 2 {
		t.Fatal("empty space should only offer creation")
	}
	if b := a.treeMenuLayout().panel; b.y+b.h > a.h {
		t.Fatal("popup exceeded window", b)
	}
	press(a, "Escape", 0)
	treeContext(t, a, "b.go")
	// The same row can belong to a different file by the time Rename runs.
	must(t, os.WriteFile(filepath.Join(a.root, "0"), nil, 0600))
	a.rebuild()
	clickTreeAction(t, a, 2)
	if a.field.text != "b.go" || a.field.at != 1 || a.entries[a.naming.row].name != "b.go" || a.sidebarList().count != len(a.entries) {
		t.Fatal("rename lost its original target")
	}
	a.typed("c")
	press(a, "Return", 0)
	if a.naming == nil || !strings.Contains(a.naming.problem, "already") {
		t.Fatal("collision closed the field")
	}
	press(a, "Home", 0)
	a.typed("new-")
	press(a, "Return", 0)
	if a.naming != nil || a.entries[a.treeSelect].name != "new-c.go" || a.activeName() != "a.go" {
		t.Fatal("wrong item after rename", a.notice)
	}
}

func TestInlineCreationAndCancel(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	treeContext(t, a, "")
	if a.treeMenu.count() != 2 {
		t.Fatal("padding selected first file")
	}
	clickTreeAction(t, a, 1)
	a.typed("src")
	press(a, "Return", 0)
	treeContext(t, a, "src")
	if a.Expanded["src"] {
		t.Fatal("right click expanded directory")
	}
	clickTreeAction(t, a, 0)
	n := a.naming
	if !a.Expanded["src"] || n.depth != 1 || n.row != 1 || a.sidebarList().count != len(a.entries)+1 {
		t.Fatal("wrong pending child row", n)
	}
	a.typed("inside.go")
	press(a, "Return", 0)
	if a.activeName() != "src/inside.go" || a.current().Preview {
		t.Fatal("new file location", a.activeName())
	}
	treeContext(t, a, "src/inside.go")
	clickTreeAction(t, a, 1)
	if row := a.naming.row; row == 0 || a.entries[row-1].name != "src/inside.go" || a.naming.depth != 1 {
		t.Fatal("sibling input moved away from the clicked file")
	}
	a.typed("sibling")
	press(a, "Return", 0)
	if a.entries[a.treeSelect].name != "src/sibling" {
		t.Fatal("created in the wrong folder")
	}
	press(a, "P", ctrl)
	a.typed("inside")
	press(a, "F2", 0)
	if a.naming == nil || a.searchMode() || a.field.text != "inside.go" {
		t.Fatal("F2 did not reveal the active file")
	}
	press(a, ",", ctrl)
	a.typed("edited")
	press(a, "Escape", 0)
	if !a.quick || a.search.text != "inside" || a.focus != "search" || a.settings != nil || a.naming != nil || a.activeName() != "src/inside.go" {
		t.Fatal("cancel lost Quick Open or changed file")
	}
}

func TestDuplicateSavedFile(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	must(t, os.WriteFile(filepath.Join(a.root, "a copy.go"), nil, 0600))
	treeContext(t, a, "a.go")
	press(a, "Up", 0)
	press(a, "Up", 0)
	press(a, "Return", 0)
	if a.field.text != "a copy 2.go" || a.field.at != len("a copy 2") {
		t.Fatal(a.field)
	}
	a.typed("a")
	press(a, "Return", 0)
	if a.naming == nil || a.copying != nil {
		t.Fatal("collision overwrote the original")
	}
	a.field.set("copy.go")
	press(a, "Return", 0)
	press(a, "F", ctrl|shift)
	a.typed("hello")
	waitForCopy(t, a)
	data, err := os.ReadFile(filepath.Join(a.root, "copy.go"))
	must(t, err)
	if string(data) != "hello world\n" || !a.doc().dirty() || !strings.Contains(contents(a.doc().root), "draft") {
		t.Fatal("duplicate did not preserve the saved file and draft separately")
	}
	if a.focus != "search" || a.search.text != "hello" || a.startSearch.IsZero() || !a.git.requested {
		t.Fatal("completion stole focus or lost the search")
	}
}

func TestDuplicateFolderAndLinks(t *testing.T) {
	a := previewApp(t)
	p := func(name string) string { return filepath.Join(a.root, name) }
	must(t, os.MkdirAll(p("src.v1/sub/.git"), 0755))
	must(t, os.WriteFile(p("src.v1/sub/.hidden"), []byte("hello"), 0755))
	must(t, os.Symlink("../missing", p("src.v1/link")))
	a.rebuild()
	treeContext(t, a, "src.v1")
	clickTreeAction(t, a, 3)
	if a.field.at != len("src.v1 copy") || a.Expanded["src.v1"] {
		t.Fatal("folder treated as file")
	}
	a.typed("backup")
	press(a, "Return", 0)
	waitForCopy(t, a)
	if a.entries[a.treeSelect].name != "backup" {
		t.Fatal("did not select new folder", a.notice)
	}
	link, err := os.Readlink(p("backup/link"))
	must(t, err)
	info, err := os.Stat(p("backup/sub/.hidden"))
	must(t, err)
	if link != "../missing" || info.Size() != 5 || info.Mode()&0100 == 0 {
		t.Fatal("link or hidden executable not preserved")
	}
	if _, err := os.Stat(p("backup/sub/.git")); !os.IsNotExist(err) {
		t.Fatal("copied git metadata", err)
	}
	must(t, unix.Mkfifo(p("src.v1/pipe"), 0600))
	treeContext(t, a, "src.v1")
	clickTreeAction(t, a, 3)
	press(a, "Return", 0)
	waitForCopy(t, a)
	if !strings.Contains(a.notice, "special file") {
		t.Fatal(a.notice)
	}
	for _, e := range a.entries {
		if strings.HasPrefix(e.name, ".qe-copy-") || e.name == "src.v1 copy" {
			t.Fatal("partial copy left behind")
		}
	}
}

func TestCopyDoesNotOverwriteLateArrival(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "staging")
	must(t, os.Mkdir(stage, 0700))
	must(t, os.WriteFile(filepath.Join(root, "original"), []byte("file"), 0600))
	target := filepath.Join(root, "destination")
	must(t, os.WriteFile(target, []byte("keep"), 0600))
	job := copyJob{"original", "destination", "staging", make(chan error, 1)}
	job.run(root)
	if err := <-job.done; !os.IsExist(err) {
		t.Fatalf("publish should fail on collision, got %v", err)
	}
	data, err := os.ReadFile(target)
	must(t, err)
	if string(data) != "keep" {
		t.Fatal("overwrote a file created while copying")
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatal("staging directory survived failed publish", err)
	}
}

func TestInlineRenameFolderKeepsDraft(t *testing.T) {
	a := previewApp(t)
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0755))
	must(t, os.WriteFile(filepath.Join(a.root, "src/.env"), []byte("original"), 0600))
	a.open("src/.env")
	a.typed("draft")
	d := a.doc()
	press(a, "F2", 0)
	if a.field.at != len(".env") || !a.Expanded["src"] {
		t.Fatal("hidden filename selection or expansion")
	}
	press(a, "Escape", 0)
	treeContext(t, a, "src")
	clickTreeAction(t, a, 2)
	a.typed("dest")
	press(a, "Return", 0)
	if a.doc() != d || a.activeName() != "dest/.env" || !d.dirty() || contents(d.root) != "draftoriginal" || !a.Expanded["dest"] {
		t.Fatal("rename lost folder or draft", a.activeName())
	}
}
