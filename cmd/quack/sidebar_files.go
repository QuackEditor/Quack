package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func (a *app) rebuild() {
	var row entry
	if a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
		row = a.entries[a.treeSelect]
	}
	if v := a.gitView; v != nil {
		v.stale = true
		a.listGit(row)
		return
	}
	selected := row.name
	if a.workspace != nil {
		a.listWorkspace(selected, true)
	} else if r := a.remote; r != nil {
		list := r.initial
		r.initial = nil
		if list == nil {
			var err error
			list, err = r.list(a.Expanded)
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
		}
		if a.saving != nil {
			list = slices.DeleteFunc(list, uploading)
		}
		a.entries = list
		for i, item := range list {
			if item.name == selected {
				a.treeSelect = i
				break
			}
		}
	} else {
		a.listLocal(selected)
	}
	a.treeSelect = min(a.treeSelect, len(a.entries)-1)
	if a.options.Folder != "" {
		a.filterTree(selected)
	}
	if a.naming != nil {
		a.locateNaming()
	}
	a.paint = true
}

func (a *app) collapseTree() {
	if folder := a.options.Folder; folder != "" {
		for name := range a.Expanded {
			if name != folder && withinEntry(name, folder) {
				delete(a.Expanded, name)
			}
		}
		a.TreeRow, a.sideMotion = 0, wheelMotion{}
		a.rebuild()
		return
	}
	clear(a.Expanded)
	// Both local and SSH listings already contain every root entry in order.
	// Keep the selected row's top-level ancestor without another directory read.
	top := a.entries[:0]
	selected := -1
	for i, e := range a.entries {
		if e.depth == 0 {
			top = append(top, e)
			if i <= a.treeSelect {
				selected = len(top) - 1
			}
		}
	}
	clear(a.entries[len(top):])
	a.entries, a.treeSelect = top, selected
	a.TreeRow, a.sideMotion = 0, wheelMotion{}
	a.paint = true
}

func (a *app) listLocal(selected string) {
	clear(a.entries)
	a.entries = a.entries[:0]
	if e := a.listDirectory(a.root, "", selected, 0); e != nil {
		a.notify(iconWarning, e.Error())
	}
}
func (a *app) listDirectory(directory, parent, selected string, depth int) error {
	items, e := os.ReadDir(directory)
	if e != nil {
		return e
	}
	// ReadDir already sorts by name. Preserve that order in both groups.
	a.entries = slices.Grow(a.entries, len(items))
	a.visitLocalItems(parent, items, func(name string, dir bool) {
		if name == selected {
			a.treeSelect = len(a.entries)
		}
		a.entries = append(a.entries, entry{name: name, dir: dir, depth: depth})
		if dir && a.Expanded[name] {
			if e := a.listDirectory(filepath.Join(directory, filepath.Base(name)), name, selected, depth+1); e != nil {
				a.notify(iconWarning, e.Error())
			}
		}
	})
	return nil
}

// Keep folder pickers and the sidebar in the same order, excluding temporary files.
func (a *app) visitLocalItems(parent string, items []os.DirEntry, visit func(string, bool)) {
	for _, dirs := range []bool{true, false} {
		for _, item := range items {
			if item.IsDir() != dirs || item.Name() == ".git" {
				continue
			}
			name := item.Name()
			if parent != "" {
				name = parent + string(filepath.Separator) + name
			}
			if a.moving != nil && strings.HasPrefix(item.Name(), ".quack-move-") {
				continue
			}
			if a.copying != nil && name == a.copying.stage {
				continue
			}
			visit(name, dirs)
		}
	}
}

func (a *app) openEntry(i int) {
	if i < 0 || i >= len(a.entries) {
		return
	}
	a.treeSelect = i
	e := a.entries[i]
	if e.dir {
		if v := a.gitView; v != nil {
			if v.collapsed[e] {
				delete(v.collapsed, e)
			} else {
				v.collapsed[e] = true
			}
			a.listGit(e)
		} else {
			a.Expanded[e.name] = !a.Expanded[e.name]
			a.rebuild()
		}
		a.focus = "tree"
	} else if r := a.changesRepo(); r != nil {
		a.openFolderChange(*r, e, nil)
	} else if e.staged || a.gitView != nil && a.git.mark(e.name).work == gitDeleted {
		a.openReview(e)
		a.focus = "tree"
	} else if a.gitView != nil && a.git.mark(e.name).kind == gitConflict {
		a.openConflictFile(a.git.prefix + e.name)
	} else {
		a.open(e.name)
	}
}
func (a *app) rename(name string) {
	if name != "" {
		a.beginNaming("rename", entry{name: name})
	}
}
func (a *app) finishRename() error {
	if a.saving != nil {
		return errors.New("Wait for the save to finish before renaming")
	}
	old, name := a.naming.path, a.field.text
	if a.copying != nil && withinEntry(a.copying.source, old) {
		return errors.New("Wait for the copy to finish before renaming this item")
	}
	if err := a.checkName(filepath.Dir(old), name); err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(old), name)
	if a.remoteFor(old) == nil && (runtime.GOOS == "netbsd" || runtime.GOOS == "openbsd") && a.naming.dir && path != old {
		if a.copying != nil {
			return errors.New("Wait for the copy to finish before renaming")
		}
		a.startMove(old, path)
		return nil
	}
	if err := a.session.rename(old, name, a.prefs); err != nil {
		return err
	}
	a.nav.rename(old, path)
	a.git.requested = true
	a.endNaming(false)
	a.revealEntry(path)
	return nil
}

const waitForRename = "Wait for the folder rename to finish"

type moveJob struct {
	old, next string
	done      chan error
}

// On systems without exclusive directory rename, scanning and moving a
// folder is proportional to the tree size. Only the UI updates live drafts.
func (a *app) startMove(old, next string) {
	j := &moveJob{old, next, make(chan error, 1)}
	a.moving = j
	a.endNaming(false)
	a.selectEntry(old)
	src, dst := a.absolutePath(old), a.absolutePath(next)
	go func() { j.done <- renameExclusive(src, dst) }()
}

func (a *app) finishMove() {
	j := a.moving
	var err error
	select {
	case err = <-j.done:
	default:
		return
	}
	a.moving = nil
	a.git.requested = true
	reveal := a.focus == "tree" && a.treeMenu == nil && a.treeSelect >= 0 && a.entries[a.treeSelect].name == j.old
	if err != nil {
		a.notify(iconWarning, "Could not rename "+j.old+" · "+err.Error())
	} else {
		a.session.renameTimeline(j.old, j.next, true, nil, a.prefs)
		a.nav.rename(j.old, j.next)
		if err := a.session.renamed(j.old, j.next); err != nil {
			a.notify(iconWarning, "Renamed, but could not save session · "+err.Error())
		}
		if reveal {
			a.revealEntry(j.next)
			return
		}
	}
	a.rebuild()
	if a.searchMode() {
		a.scheduleSearch()
	}
}
