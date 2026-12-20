package main

// Both the file tree and code symbols use the same anchored menu.
type treeMenu struct {
	symbolDoc    *document
	symbolOffset int
	version      uint64
	item         entry // An empty path denotes blank space below the tree.
	x, y         int
	selected     int
	keyboard     bool
	remote       bool
	pressed      menuPress
}

type treeAction struct {
	mode, label string
	icon        symbol
}

var treeActions = [...]treeAction{
	{"newFile", "New file", iconNewFile},
	{"newFolder", "New folder", iconNewFolder},
	{"rename", "Rename", iconRename},
	{"duplicate", "Duplicate", iconDuplicate},
	{"delete", "Delete", iconTrash},
}

func (m *treeMenu) count() int {
	if m.symbolDoc != nil {
		return len(symbolActions)
	}
	if m.item.name == "" {
		return 2
	}
	n := 0
	if m.item.dir {
		n++
	}
	if m.remote {
		return 3 + n // Create and rename. Trash and duplication require a local filesystem.
	}
	return len(treeActions) + n
}
func (m *treeMenu) action(i int) treeAction {
	if m.symbolDoc != nil {
		action := symbolActions[i]
		return treeAction{action.method, action.name, action.icon}
	}
	if m.item.dir && i == m.count()-1 {
		return treeAction{"search", "Search in Folder", iconSearch}
	}
	return treeActions[i]
}

type treeMenuLayout struct {
	panel box
	rows  [len(treeActions) + 1]box
}

func (a *app) treeMenuLayout() treeMenuLayout {
	topBar := a.barHeight()
	m := a.treeMenu
	gaps := 12
	if m.count() > 2 {
		gaps += 9
	}
	if m.symbolDoc == nil && m.count() >= len(treeActions) {
		gaps += 9
	}
	rowH := min(30, (a.h-topBar-gaps-6)/m.count())
	h := m.count()*rowH + gaps
	width := 200
	if m.symbolDoc != nil {
		width = min(288, a.w-12)
	}
	b := box{clamp(m.x, 6, a.w-width-6), clamp(m.y, topBar, a.h-h-6), width, h}
	l := treeMenuLayout{panel: b}
	y := b.y + 6
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			y += 9
		}
		l.rows[i] = box{b.x + 6, y, b.w - 12, rowH}
		y += rowH
	}
	return l
}

func (m *treeMenu) divider(i int) bool {
	if m.symbolDoc != nil {
		return i == m.count()-1
	}
	return i == 2 || m.action(i).mode == "delete"
}

func (a *app) drawTreeMenu() {
	m, l := a.treeMenu, a.treeMenuLayout()
	a.full()
	a.panel(l.panel, 10)
	for i, r := range l.rows {
		if r.w == 0 {
			break
		}
		action := m.action(i)
		fg, glyph, accent := a.fg, a.dim, a.blue
		if action.mode == "delete" {
			fg, glyph, accent = a.red, a.red, a.red
		}
		if i == m.selected {
			a.menuHighlight(r, accent, m.keyboard, int(m.pressed) == i+1)
			glyph = accent
		}
		if m.divider(i) {
			a.divider(r.x+6, r.y-5, r.w-12)
		}
		if m.symbolDoc != nil {
			a.keycap(r.x+r.w-9, r.y+r.h/2, symbolActions[i].shortcut(), a.dim)
		} else if action.mode == "rename" {
			a.keycap(r.x+r.w-9, r.y+r.h/2, "F2", a.dim)
		}
		a.icon(action.icon, r.x+18, r.y+r.h/2, glyph)
		a.text(r.x+37, r.y+r.h/2+5, action.label, fg)
	}
}

func (a *app) chooseTreeAction(i int) {
	m := a.treeMenu
	a.treeMenu, a.paint = nil, true
	if i < 0 || i >= m.count() {
		return
	}
	if m.symbolDoc != nil {
		if a.doc() == m.symbolDoc && m.symbolDoc.version == m.version {
			a.askLSPAt(symbolActions[i].id, m.symbolOffset)
		}
		return
	}
	if m.action(i).mode == "search" {
		a.clearSearch()
		a.options.Folder = m.item.name
		a.focus = "search"
		return
	}
	if m.action(i).mode == "delete" {
		a.promptTrash(m.item)
		return
	}
	a.beginNaming(m.action(i).mode, m.item)
}

func (a *app) treeMenuKey(e event) {
	m := a.treeMenu
	m.keyboard, m.pressed = true, 0
	switch e.key {
	case "Escape":
		a.treeMenu = nil
	case "Up", "Down":
		if e.key == "Up" {
			m.selected = (max(0, m.selected) + m.count() - 1) % m.count()
		} else {
			m.selected = (m.selected + 1) % m.count()
		}
	case "Return", "Keypad Enter":
		if m.selected >= 0 {
			a.chooseTreeAction(m.selected)
		}
	case "F2":
		if m.symbolDoc != nil {
			a.chooseTreeAction(m.count() - 1)
		} else {
			a.chooseTreeAction(2)
		}
	}
	a.paint = true
}

func (a *app) treeMenuMouse(e event) {
	a.mx, a.my = e.x, e.y
	l := a.treeMenuLayout()
	hit := -1
	for i, r := range l.rows {
		if r.has(e.x, e.y) {
			hit = i
			break
		}
	}
	switch e.kind {
	case evMouse:
		if a.win != nil {
			a.win.pointer(cursorArrow)
		}
		if a.treeMenu.selected != hit || a.treeMenu.keyboard {
			a.treeMenu.keyboard = false
			a.treeMenu.selected, a.paint = hit, true
		}
	case evDown, evUp:
		a.paint = true
		if e.kind == evDown && !l.panel.has(e.x, e.y) {
			a.treeMenu = nil
		} else if a.treeMenu.pressed.clicked(e, hit+1) {
			a.chooseTreeAction(hit)
		}
	}
}
