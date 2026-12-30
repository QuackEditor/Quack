package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQuickActions(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	choose(t, a, "Pin or Unpin Tab", pinTab)
	a.open("b.go")
	press(a, "Q", alt)
	if a.activeName() != "a.go" || !a.current().Pinned {
		t.Fatal(a.activeName())
	}
	press(a, "Q", alt)
	a.closeSavedTabs()
	if len(a.Tabs) != 2 || a.activeName() != "b.go" {
		t.Fatal(a.Tabs)
	}
	must(t, os.WriteFile(filepath.Join(a.root, "b_test.go"), []byte("test"), 0600))
	a.switchTest()
	if a.activeName() != "b_test.go" {
		t.Fatal(a.activeName())
	}
	a.switchTest()
	a.doc().set(point(11))
	a.typed(" hel")
	press(a, "Space", ctrl)
	press(a, "Return", 0)
	if got := contents(a.doc().root); got != "hello world hello\n" {
		t.Fatal(got)
	}
	a.recentCommands()
	if a.picker == nil || a.picker.matches[0].id != pinTab {
		t.Fatal("recent")
	}
}

func TestPaletteGlobalRecency(t *testing.T) {
	a, b := previewApp(t), previewApp(t)
	a.open("a.go")
	b.open("b.go")
	choose(t, a, "Duplicate Line Up", duplicateUp)
	choose(t, a, "Duplicate Line Up", duplicateUp)
	choose(t, b, "Pin or Unpin Tab", pinTab)

	a.openCommands()
	check := func(first, second commandID) {
		t.Helper()
		matches := a.picker.matches
		if len(matches) < 2 || matches[0].id != first || matches[1].id != second {
			t.Fatalf("unexpected first matches: %v", matches[:min(len(matches), 3)])
		}
	}
	check(pinTab, duplicateUp)
	// Both are subsequence matches and should beat the Paste prefix.
	a.typed("pa")
	check(pinTab, duplicateUp)
	a.finishCommands(false)
	choose(t, b, "Duplicate Line Up", duplicateUp)
	a.recentCommands()
	check(duplicateUp, pinTab)
	if len(a.picker.matches) != 2 {
		t.Fatal(a.picker.matches)
	}
}
