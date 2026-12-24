package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSearchInFolder(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	sub := filepath.Join("src", "sub")
	file := filepath.Join(sub, "x.go")
	must(t, os.MkdirAll(filepath.Join(a.root, sub), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, file), nil, 0600))
	a.rebuild()
	names := func() (out []string) {
		for _, e := range a.entries {
			out = append(out, e.name)
		}
		return
	}
	full := len(a.entries)
	choose := func(name string) {
		t.Helper()
		treeContext(t, a, name)
		a.chooseTreeAction(2)
		if a.focus != "search" || a.options.Folder != name || a.clearBox().w == 0 || a.searchFilters().h != 0 {
			t.Fatal("folder search did not open", a.focus, a.options.Folder)
		}
	}
	choose("src")
	if !slices.Equal(names(), []string{sub}) || a.entries[0].depth != 0 {
		t.Fatal("tree not limited to the folder", a.entries)
	}
	a.openEntry(0)
	if !slices.Equal(names(), []string{sub, file}) || a.entries[1].depth != 1 {
		t.Fatal("wrong nested rows", a.entries)
	}
	a.collapseTree()
	if !slices.Equal(names(), []string{sub}) || a.treeSelect != 0 {
		t.Fatal("wrong rows after collapse", a.entries)
	}

	// Creating from empty space targets the folder. Cancelling keeps it.
	a.treeMenu = &treeMenu{fileTree: true}
	a.chooseTreeAction(0)
	if a.naming == nil || a.naming.parent != "src" {
		t.Fatal("new file left the folder", a.naming)
	}
	press(a, "Escape", 0)
	if a.options.Folder != "src" || !slices.Equal(names(), []string{sub}) {
		t.Fatal("cancel lost the folder", a.entries)
	}

	press(a, "Escape", 0)
	if a.options.Folder != "" || a.folderTree != nil || len(a.entries) != full+1 {
		t.Fatal("escape did not restore the project", a.entries)
	}
	choose("src")
	press(a, "F", ctrl|shift)
	if a.options.Folder != "" || a.folderTree != nil || len(a.entries) != full+1 {
		t.Fatal("project search kept the folder", a.entries)
	}
}
