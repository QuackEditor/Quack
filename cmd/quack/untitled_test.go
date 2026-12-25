package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func untitledSave(a *app, name string) {
	press(a, "S", ctrl)
	a.field.set(name)
	press(a, "Return", 0)
}

func TestUntitledSaveCreatesFolders(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	press(a, "N", ctrl)
	tab := a.current()
	if !tab.Untitled || tab.Name != "Untitled-1" || len(a.Tabs) != 2 || a.doc() == nil {
		t.Fatal("no unnamed tab", tab)
	}
	a.typed("# hello")
	press(a, "S", ctrl)
	if a.dialog != "saveAs" || a.saving != nil {
		t.Fatal("did not ask for a name", a.dialog)
	}
	press(a, "Escape", 0)
	if a.dialog != "" || !tab.Untitled || !tab.dirty() {
		t.Fatal("cancel changed the tab")
	}
	untitledSave(a, "foo/bar/blah.md")
	name := filepath.Join("foo", "bar", "blah.md")
	data, err := os.ReadFile(filepath.Join(a.root, name))
	must(t, err)
	if string(data) != "# hello" || tab.Untitled || tab.Name != name || tab.dirty() || a.current() != tab || a.focus != "code" {
		t.Fatalf("saved %q as %+v", data, tab)
	}
	if a.treeSelect < 0 || a.entries[a.treeSelect].name != name {
		t.Fatal("not revealed in the tree")
	}
	// It is an ordinary file from here on, with its undo history intact.
	a.typed("!")
	press(a, "S", ctrl)
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal("second save", a.notice)
	}
	data, _ = os.ReadFile(filepath.Join(a.root, name))
	if string(data) != "# hello!" {
		t.Fatalf("second save wrote %q", data)
	}
	for i := 0; i < 5; i++ {
		press(a, "Z", ctrl)
	}
	if contents(a.doc().root) != "" {
		t.Fatal("lost undo history")
	}
}

func TestUntitledRejectsNames(t *testing.T) {
	a := previewApp(t)
	outside := t.TempDir()
	must(t, os.Symlink(outside, filepath.Join(a.root, "link")))
	a.newUntitled()
	a.typed("text")
	for _, name := range []string{"", "foo/", ".", "../x", "/tmp/x", ".git/x", "a.go", "a.go/x", "a.go/x/y", "link/x", "link/new/x"} {
		untitledSave(a, name)
		if a.dialog != "saveAs" || !a.current().Untitled || name != "" && !a.saveAs.failed(name) {
			t.Fatalf("accepted %q", name)
		}
		press(a, "Escape", 0)
	}
	data, err := os.ReadFile(filepath.Join(a.root, "a.go"))
	must(t, err)
	left, err := os.ReadDir(outside)
	must(t, err)
	if string(data) != "hello world\n" || len(left) != 0 {
		t.Fatal("wrote to an existing file or outside the project")
	}
}

func TestUntitledSkipsSaveAll(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	a.typed("scratch")
	blank := a.current()
	press(a, "S", ctrl|shift)
	if a.saving != nil || a.dialog != "" || a.hasDrafts() {
		t.Fatal("Save All included an unnamed tab")
	}
	a.open("a.go")
	a.typed("x")
	press(a, "S", ctrl|shift)
	if a.saving == nil || !a.finishSave(true) || a.current().dirty() || !blank.dirty() || !blank.Untitled {
		t.Fatal("Save All with an unnamed tab")
	}
}

func TestUntitledSurvivesRestart(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	a.typed("keep\nüs")
	a.newUntitled()
	if a.current().Name != "Untitled-2" {
		t.Fatal(a.current().Name)
	}
	must(t, a.persist())
	root := a.root
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	if len(a.Tabs) != 2 || !a.Tabs[0].Untitled || !a.Tabs[0].dirty() || a.Tabs[1].dirty() {
		t.Fatal("tabs not restored")
	}
	a.switchTab(0)
	if contents(a.doc().root) != "keep\nüs" || !a.current().dirty() || len(a.doc().conflict) != 0 {
		t.Fatalf("restored %q", contents(a.doc().root))
	}
	a.checkDisk()
	if a.current().missing || a.current().problem != "" {
		t.Fatal("looked for a file on disk")
	}
}

func TestUntitledClose(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	press(a, "W", ctrl)
	if len(a.Tabs) != 0 || len(a.nav.closed) != 0 {
		t.Fatal("empty tab did not close")
	}
	a.newUntitled()
	a.typed("x")
	press(a, "W", ctrl)
	if a.dialog != "close" {
		t.Fatal("closed a draft without asking")
	}
	press(a, "Return", 0)
	if a.dialog != "saveAs" {
		t.Fatal("Save did not ask for a name", a.dialog)
	}
	a.field.set("new.txt")
	press(a, "Return", 0)
	if _, err := os.Stat(filepath.Join(a.root, "new.txt")); err != nil || len(a.Tabs) != 0 {
		t.Fatal("did not save and close", err)
	}
}

func TestUntitledYieldsItsLabel(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	a.typed("draft")
	blank := a.current()
	must(t, os.WriteFile(filepath.Join(a.root, "Untitled-1"), []byte("file"), 0600))
	a.open("Untitled-1")
	if a.current() == blank || contents(a.doc().root) != "file" || blank.Name != "Untitled-2" || contents(blank.doc.root) != "draft" {
		t.Fatal("unnamed tab hid a file with the same name")
	}
}

func TestNewTabButton(t *testing.T) {
	a := previewApp(t)
	a.w, a.h, a.Width = 900, 500, 240
	a.strip, _ = layoutBar(a.w, a.Width, bar, false, customFrame)
	a.strip.buttons[newTabButton] = box{300, 0, newTabWidth, bar}
	a.mouse(event{kind: evDown, button: 1, x: 310, y: bar / 2})
	if len(a.Tabs) != 1 || !a.current().Untitled || a.focus != "code" {
		t.Fatal("+ did not open a tab")
	}
}

func TestUntitledSSH(t *testing.T) {
	root, raw := sshFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "old.txt"), []byte("old"), 0600))
	a := scrollApp()
	a.session = sshOpen(t, raw)
	a.newUntitled()
	a.typed("remote")
	untitledSave(a, "old.txt")
	if !a.current().Untitled || !a.saveAs.failed("old.txt") {
		t.Fatal("replaced a remote file")
	}
	press(a, "Escape", 0)
	untitledSave(a, "x/y/new.txt")
	path := filepath.Join(root, "x", "y", "new.txt")
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "remote" || a.current().Untitled || a.current().dirty() {
		t.Fatalf("saved %q, %s", data, a.saveAs.problem)
	}
	a.typed("!")
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal("second save", a.notice)
	}
	data, _ = os.ReadFile(path)
	if string(data) != "remote!" {
		t.Fatalf("second save wrote %q", data)
	}
}

func TestUntitledTitle(t *testing.T) {
	a := previewApp(t)
	a.files.glyphs = make(map[rune]glyph)
	for _, r := range "Untitled-12 notes/today üs draft new.txt…" {
		a.files.glyphs[r] = glyph{advance: 8}
	}
	a.newUntitled()
	tab := a.current()
	title := func(want string) {
		t.Helper()
		a.layoutTabs(900)
		strip := a.tabRow.titles[a.Active]
		if tab.title() != want || tab.label() != want || strip.name != want || strip.width != a.width(&a.files, want) {
			t.Fatalf("title %q, strip %q, want %q", tab.title(), strip.name, want)
		}
	}
	title("Untitled-1")
	a.typed("\n \t\n")
	title("Untitled-1")
	a.typed("  notes/today\tüs ")
	title("notes/today üs")
	a.typed("\nmore")
	title("notes/today üs")
	if tab.Name != "Untitled-1" {
		t.Fatal("the title replaced the tab's identity", tab.Name)
	}

	// Another tab is active after the restart, so this one is not loaded.
	a.newUntitled()
	must(t, a.persist())
	root := a.root
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	tab = a.Tabs[0]
	if tab.doc != nil || tab.title() != "notes/today üs" {
		t.Fatalf("restored title %q", tab.title())
	}
	a.switchTab(0)
	title("notes/today üs")

	press(a, "A", ctrl)
	press(a, "Delete", 0)
	title("Untitled-1")
	a.typed("draft")
	title("draft")
	untitledSave(a, "folder/new.txt")
	if tab.title() != "new.txt" || tab.label() != tab.Name || tab.Title != "" {
		t.Fatal("saved tab kept its draft title", tab.title())
	}
}

func TestFirstLineIsBounded(t *testing.T) {
	d := blankDocument("x")
	d.typeText(strings.Repeat("ü", 5000), false)
	if got := firstLine(d.root); got != strings.Repeat("ü", 100) {
		t.Fatalf("%d bytes", len(got))
	}
}
