package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoverDeletedFile(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	path := filepath.Join(a.root, "a.go")
	captureDeleted(a.session, a.prefs, a.timelineWriter(), "a.go")
	must(t, os.Remove(path))
	a.current().setFileError(os.ErrNotExist)
	a.runCommand(command{id: recoverDeleted})
	deadline := time.Now().Add(5 * time.Second)
	for a.scanning != nil && time.Now().Before(deadline) {
		a.pollScan()
		time.Sleep(time.Millisecond)
	}
	if a.picker == nil || len(a.picker.menu) != 1 {
		t.Fatal("missing recovery picker", a.notice)
	}
	press(a, "Return", 0)
	if a.picker == nil || a.copying != nil {
		t.Fatal("expected version choice")
	}
	press(a, "Return", 0)
	for a.copying != nil && time.Now().Before(deadline) {
		a.finishCopy()
		time.Sleep(time.Millisecond)
	}
	rows, err := localTimeline(a.timelineDir("a.go"), "a.go")
	must(t, err)
	if len(rows) != 2 || rows[0].subject != "Restored" {
		t.Fatal("recovery missing from history", rows)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "hello world\n" || a.current().missing || contents(a.doc().root) != "drafthello world\n" {
		t.Fatal(string(data), a.current().missing, contents(a.doc().root))
	}
}

func TestRecoverDeletedFolder(t *testing.T) {
	a := previewApp(t)
	a.prefs.TimelineExclude = "*.secret"
	dir := filepath.Join(a.root, "folder")
	must(t, os.Mkdir(dir, 0700))
	for name, data := range map[string]string{"empty": "", "sub.txt": "\xef\xbb\xbfhello\r\n", "binary": "\x00", "key.secret": "password"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0600))
	}
	captureDeleted(a.session, a.prefs, a.timelineWriter(), "folder")
	must(t, os.RemoveAll(dir))
	list := func(folder string) []deletedFile {
		files, _, err := deletedFiles(t.Context(), a.root, filepath.Dir(a.timelineDir("")), folder, a.prefs)
		must(t, err)
		return files
	}
	if len(list("other")) != 0 || len(list("folder")) != 2 {
		t.Fatal(list(""))
	}
	for _, f := range list("folder") {
		path := f.versions[0].path
		must(t, restoreDeleted(a.root, f.name, path))
		data, err := os.ReadFile(filepath.Join(a.root, f.name))
		must(t, err)
		if filepath.Base(f.name) == "sub.txt" && string(data) != "\xef\xbb\xbfhello\r\n" {
			t.Fatal(data)
		}
		if restoreDeleted(a.root, f.name, path) == nil {
			t.Fatal("overwrote existing file")
		}
	}
	if len(list("")) != 0 {
		t.Fatal("restored files still offered")
	}
}

func TestRecoverDeletedSafety(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "copy.gz")
	must(t, writeSnapshot(path, []byte("body")))
	for _, name := range []string{"../outside", ".git/config", ".", filepath.Join(root, "absolute")} {
		if restoreDeleted(root, name, path) == nil {
			t.Fatal(name)
		}
	}
	if os.Symlink(t.TempDir(), filepath.Join(root, "link")) == nil && restoreDeleted(root, "link/file", path) == nil {
		t.Fatal("followed link")
	}
	must(t, os.WriteFile(path, []byte("bad"), 0600))
	if restoreDeleted(root, "lost", path) == nil {
		t.Fatal("corrupt snapshot accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "lost")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestRecoverDeletedAfterSave(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("new\n")
	a.saveFiles(false)
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !a.timeline.changed.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	path := filepath.Join(a.root, "a.go")
	must(t, os.Remove(path))
	dir := filepath.Dir(a.timelineDir("a.go"))
	files, legacy, err := deletedFiles(t.Context(), a.root, dir, "", a.prefs)
	if err != nil || legacy || len(files) != 1 || len(files[0].versions) != 2 {
		t.Fatal(files, legacy, err)
	}
	must(t, os.Remove(filepath.Join(a.timelineDir("a.go"), "path")))
	files, legacy, err = deletedFiles(t.Context(), a.root, dir, "", a.prefs)
	if err != nil || !legacy || len(files) != 0 {
		t.Fatal(files, legacy, err)
	}
	old := missingHistory(a.root, dir, "a.go", "", a.prefs)
	if len(old.versions) != 2 {
		t.Fatal("old history unreachable")
	}
	capture := timelineCapture{a.timelineWriter(), a.timelineJob("a.go", a.prefs)}
	must(t, capture.recoverDeleted(a.root, "a.go", nil, old.versions[1].path))
	rows, err := localTimeline(a.timelineDir("a.go"), "a.go")
	must(t, err)
	if len(rows) != 4 || rows[0].file.plus != 1 || rows[0].file.minus != 0 || rows[0].file.before != "" {
		t.Fatal("expected recovery of the original one-line version", rows)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "hello world\n" {
		t.Fatal(string(data))
	}
}

func restoreDeleted(root, name, path string) error {
	return (timelineCapture{}).recoverDeleted(root, name, nil, path)
}
