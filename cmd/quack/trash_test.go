package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requestTrash(t *testing.T, a *app, name string) {
	t.Helper()
	treeContext(t, a, name)
	row := a.treeMenuLayout().rows[a.treeMenu.count()-1]
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: row.x + 8, y: row.y + 8})
	}
	if a.treeMenu != nil || a.dialog != "trash" || a.trash == nil || a.trash.name != name || a.closeFocus != closeCancel || a.trashing() {
		t.Fatal("expected a confirmation with Cancel focused", a.dialog, a.notice)
	}
}

func waitForTrash(t *testing.T, a *app) {
	t.Helper()
	if !a.trashing() {
		t.Fatal("no trash request")
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.trashing() {
		a.finishTrash()
		if time.Now().After(deadline) {
			t.Fatal("trash request timed out")
		}
		time.Sleep(time.Millisecond)
	}
	if a.dialog != "" || a.trash != nil {
		t.Fatal("trash dialog left open")
	}
}

func TestTrashConfirmation(t *testing.T) {
	a := previewApp(t)
	a.h = 500
	a.open("a.go")
	a.typed("draft")
	for _, action := range []string{"Escape", "Return", "click"} {
		requestTrash(t, a, "b.go")
		a.mouse(event{kind: evDown, x: 60, y: bar + 10, button: 1})
		a.mouse(event{kind: evWheel, x: 80, y: bar + 10, dy: -1})
		press(a, "D", 0)
		press(a, "S", 0)
		press(a, ",", ctrl)
		a.typed("x")
		if a.trashing() || a.dialog != "trash" || a.settings != nil || a.scrolling() || contents(a.doc().root) != "drafthello world\n" {
			t.Fatal("an unrelated action escaped the dialog")
		}
		if action == "click" {
			clickPart(a, closeCancel)
		} else {
			press(a, action, 0)
		}
		if a.dialog != "" || a.trash != nil || a.activeName() != "a.go" {
			t.Fatal("cancel failed", action)
		}
		_, err := os.Stat(filepath.Join(a.root, "b.go"))
		must(t, err)
	}
}

func TestTrashFailureLeavesOriginal(t *testing.T) {
	requireXDG(t)
	a := previewApp(t)
	a.h = 500
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	a.open("a.go")
	requestTrash(t, a, "a.go")
	clickPart(a, moveToTrash)
	waitForTrash(t, a)
	if !strings.Contains(a.notice, "gio") || a.current().missing {
		t.Fatal("missing trash helper", a.notice)
	}
	path := filepath.Join(a.root, "a.go")
	_, err := os.Stat(path)
	must(t, err)

	// A desktop can refuse to trash an item on an unsupported drive.
	must(t, os.WriteFile(filepath.Join(bin, "gio"), []byte("#!/bin/sh\nexit 1\n"), 0700))
	requestTrash(t, a, "a.go")
	clickPart(a, moveToTrash)
	waitForTrash(t, a)
	if !strings.Contains(a.notice, "Could not move") || a.current().missing {
		t.Fatal("trash failure", a.notice)
	}
	_, err = os.Stat(path)
	must(t, err)

	requestTrash(t, a, "a.go")
	must(t, os.Rename(path, path+".old"))
	must(t, os.WriteFile(path, []byte("replacement"), 0600))
	clickPart(a, moveToTrash)
	waitForTrash(t, a)
	if !strings.Contains(a.notice, "changed") {
		t.Fatal("did not detect replacement", a.notice)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "replacement" {
		t.Fatal("replacement affected", err)
	}
	rows, err := localTimeline(a.timelineDir("a.go"), "a.go")
	must(t, err)
	for _, row := range rows {
		if row.file.event == timelineDelete {
			t.Fatal("failed Trash recorded as a deletion")
		}
	}
}

func TestSystemTrash(t *testing.T) {
	requireXDG(t)
	if _, err := exec.LookPath("gio"); err != nil {
		t.Skip("gio unavailable")
	}
	// Keep the real desktop helper and its restore metadata inside the fixture.
	home := t.TempDir()
	data := filepath.Join(home, "data")
	must(t, os.Mkdir(data, 0700))
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("GIO_USE_VFS", "local")
	a := previewApp(t)
	a.h = 500
	file := func(name string) string { return filepath.Join(a.root, name) }
	must(t, os.Mkdir(file("src"), 0700))
	must(t, os.WriteFile(file("src/main.go"), []byte("saved"), 0600))
	must(t, os.Symlink("b.go", file("link")))
	a.rebuild()
	a.openMode("a.go", false)
	a.open("src/main.go")
	a.typed("unsaved ")
	a.Tabs = append(a.Tabs, &tab{Name: "src/cold.go"}, &tab{Name: "src2/other.go"})

	for _, name := range []string{"a.go", "link", "src"} {
		requestTrash(t, a, name)
		if name == "link" {
			press(a, "Tab", 0)
			press(a, "Return", 0)
		} else {
			clickPart(a, moveToTrash)
		}
		waitForTrash(t, a)
		if _, err := os.Lstat(file(name)); !os.IsNotExist(err) {
			t.Fatalf("%s still present: %v, %s", name, err, a.notice)
		}
		info, err := os.ReadFile(filepath.Join(data, "Trash/info", name+".trashinfo"))
		must(t, err)
		if !strings.Contains(string(info), "Path="+file(name)+"\n") {
			t.Fatalf("missing restore location: %s", info)
		}
		for _, e := range a.entries {
			if e.name == name {
				t.Fatal("stale tree entry", name)
			}
		}
	}
	for _, name := range []string{"a.go", "src/main.go"} {
		rows, err := localTimeline(a.timelineDir(name), name)
		must(t, err)
		if len(rows) != 2 || rows[0].subject != "Deleted" || rows[0].file.blob != rows[1].file.blob {
			t.Fatal(name, rows)
		}
	}
	if _, err := os.Stat(file("b.go")); err != nil {
		t.Fatal("trashed link target", err)
	}
	if !a.Tabs[0].missing || !a.current().missing || !a.Tabs[2].missing || a.Tabs[3].missing || !a.git.requested {
		t.Fatal("wrong tabs or Git status")
	}
	if !a.current().dirty() || contents(a.doc().root) != "unsaved saved" {
		t.Fatal("draft lost")
	}
	trashed := filepath.Join(data, "Trash/files/src")
	saved, err := os.ReadFile(filepath.Join(trashed, "main.go"))
	must(t, err)
	if string(saved) != "saved" {
		t.Fatal("changed the on-disk contents")
	}
	must(t, os.Rename(trashed, file("src")))
	press(a, "R", ctrl)
	if a.current().missing || contents(a.doc().root) != "unsaved saved" {
		t.Fatal("restoring the folder lost the draft")
	}
}
