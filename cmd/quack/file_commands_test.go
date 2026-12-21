package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateFromPalette(t *testing.T) {
	a := previewApp(t)
	choose(t, a, "new folder", newFolder)
	a.typed("src")
	press(a, "Return", 0)
	if a.dialog != "" || a.entries[a.treeSelect].name != "src" || a.focus != "tree" {
		t.Fatal("new folder", a.notice)
	}
	choose(t, a, "new file", newFile)
	for _, base := range []string{"..", "../escape", "invalid/name", " ", ".git", "/absolute"} {
		a.field.set(base)
		press(a, "Return", 0)
		if a.dialog != "newFile" {
			t.Fatal(base)
		}
	}
	a.field.set("ok.go")
	press(a, "Return", 0)
	if a.activeName() != "src/ok.go" || a.current().Preview || !a.Expanded["src"] || a.doc().root.len() != 0 {
		t.Fatal(a.notice, a.activeName())
	}
	a.typed("unsaved")
	choose(t, a, "new file", newFile)
	a.typed("ok.go")
	press(a, "Return", 0)
	if a.dialog != "newFile" || contents(a.doc().root) != "unsaved" {
		t.Fatal("existing draft")
	}
	press(a, "Escape", 0)
	a.open("a.go")
	for _, folder := range []bool{false, true} {
		a.newEntry(folder)
		a.field.set("b.go")
		if a.finishCreate() == nil {
			t.Fatal("existing file")
		}
		b, err := os.ReadFile(filepath.Join(a.root, "b.go"))
		must(t, err)
		if string(b) != "hello world\n" {
			t.Fatal("overwritten")
		}
	}
}

func TestCloseSavedTabs(t *testing.T) {
	a := previewApp(t)
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		a.openMode(name, false)
	}
	first := a.Tabs[0].doc
	a.Tabs[1].doc.typeText("edit", false)
	saving := a.Tabs[2]
	a.saving = &saveBatch{items: []saveItem{{tab: saving}}}
	active := a.current()
	a.Tabs = append(a.Tabs, &tab{Name: "cold"}, &tab{Name: "conflict", Conflicts: []delta{{At: 2}}}, &tab{Name: "draft", Edits: []delta{{At: 0, Add: []byte("x")}}})
	choose(t, a, "close other saved", closeSaved)
	if a.current() != active || a.Active != 2 || len(a.Tabs) != 5 || a.Tabs[1] != saving || len(a.nav.closed) != 2 {
		t.Fatal(a.Active, len(a.Tabs), a.nav.closed)
	}
	if _, err := first.src.file.Stat(); err == nil {
		t.Fatal("left file open")
	}
	a.saving = nil
	if a.writing == nil {
		t.Fatal("missing checkpoint")
	}
	must(t, <-a.writing)
	a.writing = nil
	state, err := os.ReadFile(a.state)
	must(t, err)
	if len(state) == 0 || !a.Tabs[0].dirty() || !a.Tabs[3].dirty() || !a.Tabs[4].dirty() {
		t.Fatal("lost drafts")
	}
}

func TestCloseSavedDuringCheckpoint(t *testing.T) {
	a := previewApp(t)
	a.openMode("a.go", false)
	a.openMode("b.go", false)
	a.prefs.Minimap = false
	a.startCheckpoint()
	previous := a.writing
	a.closeSavedTabs()
	if a.writing != previous || a.checkpoint.IsZero() {
		t.Fatal("overlapping session writes")
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.writing != nil && time.Now().Before(deadline) {
		a.tick()
		time.Sleep(time.Millisecond)
	}
	if a.writing != nil || !a.checkpoint.IsZero() {
		t.Fatal("unfinished session")
	}
	state, err := os.ReadFile(a.state)
	must(t, err)
	if strings.Contains(string(state), "a.go") || !strings.Contains(string(state), "b.go") {
		t.Fatal(string(state))
	}
}

func TestContainingFolder(t *testing.T) {
	requireXDG(t)
	a := binaryApp(t, "\x00example")
	dir := t.TempDir()
	path := filepath.Join(dir, "opened")
	t.Setenv("PATH", dir)
	t.Setenv("QUACK_OPENED", path)
	must(t, os.WriteFile(filepath.Join(dir, "xdg-open"), []byte("#!/bin/sh\ncommand -p printf '%s' \"$1\" > \"$QUACK_OPENED\"\n"), 0700))
	choose(t, a, "open containing folder", openFolder)
	select {
	case err := <-a.openResult:
		must(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("folder did not open")
	}
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != a.root {
		t.Fatal(string(b))
	}
}
