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
