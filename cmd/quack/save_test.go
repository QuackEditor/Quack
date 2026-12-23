package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlappingSaveRequests(t *testing.T) {
	a := previewApp(t)
	a.openMode("a.go", false)
	first := a.current()
	a.typed("1")
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	a.typed("2")
	if !a.saveFiles(false) {
		t.Fatal("second save rejected", a.notice)
	}
	a.openMode("b.go", false)
	a.typed("B")
	if !a.saveFiles(true) || !a.busy(first) || !a.busy(a.current()) {
		t.Fatal("pending files are not protected")
	}
	a.typed("draft")
	if !a.finishSave(true) || a.saving != nil {
		t.Fatal(a.notice)
	}
	if first.dirty() || !a.current().dirty() || contents(a.doc().root) != "Bdrafthello world\n" {
		t.Fatal("wrong saved revision")
	}
	for name, want := range map[string]string{"a.go": "12hello world\n", "b.go": "Bhello world\n"} {
		b, err := os.ReadFile(filepath.Join(a.root, name))
		must(t, err)
		if string(b) != want {
			t.Fatalf("%s = %q", name, b)
		}
	}
	a.doc().close()
	a.current().doc = nil
	must(t, a.loadTab(a.current()))
	if contents(a.doc().root) != "Bdrafthello world\n" {
		t.Fatal("lost draft")
	}
}

func TestSaveUndoSave(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("1")
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	a.doc().history(false)
	if !a.saveFiles(false) || !a.finishSave(true) || a.doc().dirty() {
		t.Fatal("save after undo", a.notice)
	}
	b, err := os.ReadFile(a.doc().path)
	must(t, err)
	if string(b) != "hello world\n" {
		t.Fatalf("save after undo wrote %q", b)
	}
}

func TestQueuedSaveExternalChange(t *testing.T) {
	a := previewApp(t)
	a.openMode("a.go", false)
	a.typed("1")
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	a.typed("2")
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	<-a.saving.done
	path := a.doc().path
	must(t, os.WriteFile(path, []byte("external\n"), 0600))
	a.openMode("b.go", false)
	a.typed("B")
	if !a.saveFiles(false) || a.finishSave(true) || !a.Tabs[0].dirty() || a.current().dirty() {
		t.Fatal("conflict handling", a.notice)
	}
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "external\n" {
		t.Fatalf("overwrote %q", b)
	}
}

func TestHardLinkSaveAndUndo(t *testing.T) {
	body := strings.Repeat("original\n", 100000)
	path := fixture(t, "main", body)
	alias := path + ".alias"
	before, err := os.Stat(path)
	must(t, err)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	must(t, os.Link(path, alias))
	other, err := loadDoc(alias)
	must(t, err)
	defer other.close()
	d.src.indexResults()
	other.src.indexResults()
	d.set(cursor{0, len(body) - 9})
	d.typeText("short\n", false)
	check := func(want string) {
		t.Helper()
		must(t, d.save())
		for _, name := range []string{path, alias} {
			info, err := os.Stat(name)
			must(t, err)
			data, err := os.ReadFile(name)
			must(t, err)
			if !os.SameFile(info, before) || string(data) != want {
				t.Fatalf("%s changed inode or content (%d bytes)", name, len(data))
			}
		}
	}
	check("short\noriginal\n")
	waitForIndex(t, d)
	waitForIndex(t, other)
	if contents(other.root) != body || contents(d.root) != "short\noriginal\n" {
		t.Fatal("in-place save mutated readers")
	}
	other.typeText("stale", false)
	if other.save() == nil {
		t.Fatal("stale alias overwrote save")
	}
	d.history(false)
	if contents(d.root) != body || d.root.lines() != 100001 {
		t.Fatal("undo lost source bytes")
	}
	check(body)
	d.history(true)
	check("short\noriginal\n")
	files, err := os.ReadDir(filepath.Dir(path))
	must(t, err)
	if len(files) != 2 {
		t.Fatal("left temporary files", files)
	}
}

func TestSSHHardLinkSave(t *testing.T) {
	dir, url := sshFixture(t)
	path := filepath.Join(dir, "main")
	alias := path + ".alias"
	must(t, os.WriteFile(path, []byte("original"), 0750))
	must(t, os.Link(path, alias))
	s := sshOpen(t, url)
	d, err := s.remote.load("main", false, 0)
	must(t, err)
	defer d.close()
	d.set(cursor{0, 8})
	d.typeText("new", false)
	must(t, d.save())
	b, err := os.ReadFile(alias)
	must(t, err)
	if string(b) != "new" {
		t.Fatalf("alias %q", b)
	}
	d.history(false)
	must(t, d.save())
	b, err = os.ReadFile(alias)
	must(t, err)
	if string(b) != "original" {
		t.Fatalf("undo %q", b)
	}
}
