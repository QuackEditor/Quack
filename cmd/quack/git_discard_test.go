package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fileMenu(t *testing.T, a *app, item entry, label string) {
	t.Helper()
	a.gitMenu(event{x: 20, y: 200}, item, nil, "")
	for i := 0; i < a.treeMenu.count(); i++ {
		if a.treeMenu.action(i).label == label {
			a.chooseTreeAction(i)
			waitSync(t, a)
			return
		}
	}
	a.treeMenu = nil
	t.Fatal("no", label, "for", item.name)
}

func hasDiscard(a *app, item entry) bool {
	a.gitMenu(event{x: 20, y: 200}, item, nil, "")
	m := a.treeMenu
	a.treeMenu = nil
	for i := 0; i < m.count(); i++ {
		if m.action(i).mode == "discard" {
			return true
		}
	}
	return false
}

func TestSyncDiscard(t *testing.T) {
	a, run, git := amendApp(t)
	odd := "odd [one]"
	write(t, a, odd, "one\n")
	write(t, a, "odd o", "one\n")
	run("add", ".")
	run("commit", "-qm", "odd names")
	write(t, a, odd, "staged\n")
	run("add", ".")
	write(t, a, odd, "changed\n")
	write(t, a, "odd o", "keep\n")
	a.readStatus()
	item := entry{name: odd}
	fileMenu(t, a, item, "Discard Changes")
	if got := menuNames(a); !slices.Contains(got, "Discard changes in "+odd) {
		t.Fatal(got)
	}
	pickMenu(t, a, "Cancel")
	if disk(t, a, odd) != "changed\n" {
		t.Fatal("discarded without an answer")
	}
	fileMenu(t, a, item, "Discard Changes")
	pickMenu(t, a, "Discard changes in")
	// Back to what is staged, and nothing else that the name could match.
	if disk(t, a, odd) != "staged\n" || disk(t, a, "odd o") != "keep\n" || git("diff", "--cached", "--name-only") != odd {
		t.Fatal(a.notice)
	}

	// A file that changes while the question is open stays.
	a.readStatus()
	item = entry{name: "odd o"}
	fileMenu(t, a, item, "Discard Changes")
	write(t, a, "odd o", "newer\n")
	pickMenu(t, a, "Discard changes in")
	if disk(t, a, "odd o") != "newer\n" || a.notice != errChangeMoved.Error() {
		t.Fatal(a.notice)
	}

	must(t, os.Remove(filepath.Join(a.root, "odd o")))
	a.readStatus()
	fileMenu(t, a, item, "Discard Changes")
	pickMenu(t, a, "Discard changes in")
	if disk(t, a, "odd o") != "one\n" {
		t.Fatal(a.notice)
	}
}

func TestSyncDiscardDraft(t *testing.T) {
	a, run, _ := amendApp(t)
	write(t, a, "f", "one\n")
	run("add", ".")
	run("commit", "-qm", "f")
	write(t, a, "f", "two\n")
	a.open("f")
	d := a.doc()
	d.set(point(0))
	d.typeText("draft ", false)
	a.readStatus()
	fileMenu(t, a, entry{name: "f"}, "Discard Changes")
	pickMenu(t, a, "Discard changes and unsaved edits in f")
	now := a.current()
	if now.dirty() || string(now.doc.root.read(0, now.doc.root.len())) != "one\n" || disk(t, a, "f") != "one\n" {
		t.Fatal(a.notice, now.dirty())
	}
}

func TestSyncDiscardOffered(t *testing.T) {
	a, run, _ := amendApp(t)
	write(t, a, "gone", "one\n")
	write(t, a, "edited", "one\n")
	run("add", ".")
	run("commit", "-qm", "files")
	write(t, a, "edited", "two\n")
	write(t, a, "new", "new\n")
	write(t, a, "planned", "new\n")
	run("add", "-N", "planned")
	must(t, os.Remove(filepath.Join(a.root, "gone")))
	must(t, os.Mkdir(filepath.Join(a.root, "gone"), 0755))
	write(t, a, "gone/precious", "untracked\n")
	a.readStatus()
	for name, want := range map[string]bool{"edited": true, "gone": true, "new": false, "planned": false} {
		if hasDiscard(a, entry{name: name}) != want {
			t.Error(name, a.git.paths[name])
		}
	}
	if hasDiscard(a, entry{name: "edited", staged: true}) {
		t.Error("offered for a staged row")
	}
	// Restoring the file would take the new folder with it.
	fileMenu(t, a, entry{name: "gone"}, "Discard Changes")
	if a.picker != nil || !strings.Contains(a.notice, "directory") || disk(t, a, "gone/precious") != "untracked\n" {
		t.Fatal(a.notice)
	}
}
