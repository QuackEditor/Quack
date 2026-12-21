package main

import (
	"os"
	"path/filepath"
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
