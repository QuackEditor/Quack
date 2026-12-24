package main

import (
	"path/filepath"
	"slices"
)

// folderTree keeps the project listing while Search in Folder shows one folder.
type folderTree struct {
	entries []entry
	row     position
}

// setSearchFolder limits project search and the file tree to a folder.
// An empty name restores the whole project.
func (a *app) setSearchFolder(name string) {
	if a.options.Folder == name {
		return
	}
	if t := a.folderTree; t != nil {
		selected := a.options.Folder
		if a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
			selected = a.entries[a.treeSelect].name
		}
		a.entries, a.TreeRow, a.folderTree = t.entries, t.row, nil
		a.treeSelect = slices.IndexFunc(a.entries, func(e entry) bool { return e.name == selected })
		a.sideMotion = wheelMotion{}
	}
	a.options.Folder = name
	a.paint = true
	if name == "" {
		return
	}
	listed := true
	for dir := name; dir != "."; dir = filepath.Dir(dir) {
		if !a.Expanded[dir] {
			a.Expanded[dir], listed = true, false
		}
	}
	if listed {
		a.filterTree("")
	} else {
		a.rebuild()
	}
}

// filterTree replaces a full listing with the contents of the search folder.
func (a *app) filterTree(selected string) {
	if a.folderTree == nil {
		a.folderTree = &folderTree{row: a.TreeRow}
		a.TreeRow, a.sideMotion = 0, wheelMotion{}
	}
	a.folderTree.entries = a.entries
	folder, depth := a.options.Folder, 0
	var rows []entry
	a.treeSelect = -1
	for _, e := range a.folderTree.entries {
		if e.name == folder {
			depth = e.depth + 1
		} else if withinEntry(e.name, folder) {
			if e.name == selected {
				a.treeSelect = len(rows)
			}
			e.depth -= depth
			rows = append(rows, e)
		}
	}
	a.entries = rows
}
