package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

// The edit row is visual only. It never becomes a path in entries.
type treeNaming struct {
	scope               string
	transfer            *selectionTransfer
	path                string // Original row, or "." for empty space.
	parent              string // Folder that will contain the confirmed name.
	row, depth          int
	dir                 bool
	focus               string
	search              input
	quick, quickSymbols bool
	problem             string
}

func (a *app) beginNaming(mode string, target entry) {
	if target.staged {
		return
	}
	if a.workspace != nil && a.workspace.byKey[target.name] != nil && (mode == "rename" || mode == "duplicate") {
		a.message("Use the workspace folder menu")
		return
	}
	if r := a.remoteFor(target.name); r != nil && (r.server == nil || a.restricted()) && mode == "duplicate" {
		a.message("Duplicate is unavailable over SSH")
		return
	}
	if a.moving != nil {
		a.message(waitForRename)
		return
	}
	if mode == "duplicate" && a.copying != nil {
		a.message("Wait for the current copy to finish")
		return
	}
	if target.name == "" {
		target = entry{name: ".", dir: true}
	}
	if !filepath.IsLocal(target.name) {
		return
	}
	existing := mode == "rename" || mode == "duplicate"
	parent := target.name
	if existing || !target.dir {
		parent = filepath.Dir(target.name)
	}
	a.closeGitView()
	a.closeHistory()
	a.stopScroll()
	a.naming = &treeNaming{path: target.name, parent: parent, focus: a.focus, search: a.search, quick: a.quick, quickSymbols: a.quickSymbols, scope: a.options.Folder}
	a.clearSearch()
	a.dialog, a.focus, a.drag = mode, "dialog", ""
	a.suppressText = false
	a.field.set("")
	expand := false
	for dir := parent; dir != "."; dir = filepath.Dir(dir) {
		if !a.Expanded[dir] {
			a.Expanded[dir], expand = true, true
		}
	}
	if expand {
		a.rebuild()
	} else {
		a.locateNaming()
	}
	if a.naming == nil {
		return
	}
	if existing {
		base := filepath.Base(target.name)
		ext := filepath.Ext(base)
		if a.naming.dir || ext == base {
			ext = ""
		}
		if mode == "duplicate" {
			stem := base[:len(base)-len(ext)] + " copy"
			base = stem + ext
			for i := 2; ; i++ {
				_, err := os.Lstat(a.absolutePath(filepath.Join(parent, base)))
				if err != nil {
					break
				}
				base = stem + " " + strconv.Itoa(i) + ext
			}
		}
		a.field.set(base)
		a.field.at -= len(ext)
	}
}

func (a *app) locateNaming() {
	n := a.naming
	create := a.dialog == "newFile" || a.dialog == "newFolder"
	n.row, n.depth = 0, 0
	n.dir = a.dialog == "newFolder"
	if n.path != "." {
		i := 0
		for i < len(a.entries) && a.entries[i].name != n.path {
			i++
		}
		if i == len(a.entries) || create && a.entries[i].dir != (n.path == n.parent) {
			a.endNaming(true)
			a.message("The selected item is no longer in the file tree")
			return
		}
		e := a.entries[i]
		n.row, n.depth = i, e.depth
		if create {
			n.row++
			if e.dir {
				n.depth++
			}
		} else {
			n.dir = e.dir
			if a.dialog == "duplicate" {
				// Insert beside the source, after any expanded children.
				n.row++
				for n.row < len(a.entries) && a.entries[n.row].depth > e.depth {
					n.row++
				}
			}
		}
	}
	a.revealTreeRow(n.row, 1)
}

func (a *app) endNaming(cancel bool) {
	n := a.naming
	a.naming, a.dialog, a.focus, a.drag = nil, "", "tree", ""
	a.paint = true
	if a.win != nil && a.mx < a.Width && a.my >= a.sidebarList().top() {
		a.win.pointer(cursorArrow)
	}
	if cancel {
		a.setSearchFolder(n.scope)
		a.focus, a.search, a.quick = n.focus, n.search, n.quick
		a.quickSymbols = n.quickSymbols
		if a.searchMode() {
			a.scheduleSearch()
		}
	}
}

func (a *app) namingKey(e event) {
	switch e.key {
	case "Escape":
		a.endNaming(true)
	case "Return", "Keypad Enter":
		var err error
		switch a.dialog {
		case "rename":
			err = a.finishRename()
		case "duplicate":
			err = a.startCopy()
		default:
			err = a.finishCreate()
		}
		if errors.Is(err, os.ErrExist) {
			a.naming.problem = "That name is already in use"
		} else if err != nil {
			a.naming.problem = err.Error()
		}
	default:
		before := a.field.text
		a.field.key(e)
		if before != a.field.text {
			a.naming.problem = ""
		}
	}
	a.paint = true
}

func (a *app) namingBox() box {
	n, s := a.naming, a.sidebarList()
	x := min(36+n.depth*16, a.Width-110)
	return box{x, s.origin() + n.row*s.stride + 1, a.Width - x - 16, s.stride - 2}
}

func namingTextBox(b box) box {
	// At fractional scales a one-unit inset can round to less than the
	// border width. Keep the selection and caret inside all four edges.
	return b.inset(2)
}

func (a *app) drawNaming() {
	b := a.namingBox()
	if a.naming.dir {
		a.icon(iconRight, b.x-17, b.y+b.h/2, a.dim)
	} else {
		a.fileIcon(b.x-24, b.y+b.h/2, a.field.text)
	}
	border := a.blue
	if a.naming.problem != "" {
		border = a.red
	}
	a.outlined(b, 4, border, a.bg)
	a.inputBox(&a.field, namingTextBox(b), "", true)
}

func (a *app) namingMouse(e event) {
	a.mx, a.my = e.x, e.y
	b := a.namingBox()
	inside := b.has(e.x, e.y)
	switch e.kind {
	case evDown:
		if !inside {
			a.endNaming(true)
			return
		}
		if e.button == 1 {
			a.clickInput(&a.field, namingTextBox(b), e)
		}
	case evMouse:
		icon := cursorArrow
		if inside {
			icon = cursorText
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
	}
	a.paint = true
}
