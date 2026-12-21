package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMovedTabKeepsDraftAndRecovers(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft ")
	tab, d := a.current(), a.doc()
	a.open("b.go")
	moved := filepath.Join(a.root, "moved.go")
	must(t, os.Rename(d.path, moved))

	// Switch without a window focus change or manual refresh.
	press(a, "1", ctrl)
	if a.current() != tab || !tab.missing || a.notice != missingFileTitle || tab.problem != missingFileTitle {
		t.Fatal("missing file notice", a.notice, tab.problem)
	}
	if a.doc() != d || !tab.dirty() || contents(d.root) != "draft hello world\n" {
		t.Fatal("lost the open buffer")
	}
	press(a, "2", ctrl)
	if !tab.missing || a.current().missing || a.notice != "" {
		t.Fatal("missing state leaked across tabs")
	}
	press(a, "1", ctrl)
	if a.notice != missingFileTitle {
		t.Fatal("did not repeat notice on switch")
	}
	must(t, os.Rename(moved, d.path))
	press(a, "R", ctrl)
	if tab.missing || a.notice != "" || tab.problem != "" || a.doc() != d || !tab.dirty() {
		t.Fatal("did not restore the original tab")
	}
}

func TestDeletedTabRefreshAndReplacement(t *testing.T) {
	a := binaryApp(t, "\x00original")
	tab := a.current()
	a.keepPreview()
	a.open("a.go")
	path := tab.doc.path
	must(t, os.Remove(path))
	a.checkDisk()
	if !tab.missing || a.notice != "" || a.current().missing {
		t.Fatal("background deletion")
	}
	must(t, os.WriteFile(path, []byte("\x00replacement"), 0600))
	a.switchTab(0)
	if tab.missing || tab.problem != "" || a.notice != "" || contents(a.doc().root) != "\x00replacement" {
		t.Fatal("replacement on disk was not loaded")
	}
}

func TestMissingSessionTabRetry(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft ")
	must(t, a.persist())
	path := a.doc().path
	root := a.root
	a.session.close()
	must(t, os.Remove(path))
	s, err := openSession(root)
	must(t, err)
	a.session = s
	a.activate(0)
	if a.doc() != nil || !a.current().missing || !a.current().dirty() || strings.Contains(a.notice, root) {
		t.Fatal("missing draft in restored session", a.notice)
	}
	must(t, os.WriteFile(path, []byte("hello world\n"), 0600))
	press(a, "R", ctrl)
	if a.current().missing || a.notice != "" || a.doc() == nil || contents(a.doc().root) != "draft hello world\n" {
		t.Fatal("restoring the original did not recover edits")
	}
}

func TestMissingFileSaveAndOtherErrors(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft ")
	must(t, os.Remove(a.doc().path))
	if !a.saveFiles(false) || a.finishSave(true) || !a.current().missing || !a.current().dirty() ||
		strings.Contains(a.notice, a.root) || !strings.Contains(a.notice, missingFileTitle) {
		t.Fatal("save error", a.notice)
	}
	if _, err := os.Stat(a.doc().path); !os.IsNotExist(err) {
		t.Fatal("recreated deleted file")
	}
	a.current().setFileError(&os.PathError{Op: "stat", Path: a.doc().path, Err: os.ErrPermission})
	if a.current().missing || a.current().problem == "" {
		t.Fatal("permission failure marked as a deletion")
	}
}
