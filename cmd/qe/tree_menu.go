package main

// The file tree, editor and title bar duck share an anchored menu.
type treeMenu struct {
	logo         bool
	doc          *document
	symbolOffset int // -1 when the editor menu has no symbol actions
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
	{"copyPath", "Copy path", iconClipboard},
	{"duplicate", "Duplicate", iconDuplicate},
	{"delete", "Delete", iconTrash},
}

var logoActions = [...]treeAction{
	{"switchProject", "Switch project", iconFolder},
	{"newWindow", "Open new window", iconRestore},
}

type editorAction struct {
	command
	method string
	icon   symbol
}

var clipboardActions = [...]editorAction{
	{command{"Copy", "C", ctrl, existingKey}, "", iconDuplicate},
	{command{"Cut", "X", ctrl, existingKey}, "", iconCut},
	{command{"Paste", "V", ctrl, existingKey}, "", iconClipboard},
}

func editorMenuAction(i int) editorAction {
	if i < len(clipboardActions) {
		return clipboardActions[i]
	}
	return symbolActions[i-len(clipboardActions)]
}

func (a *app) openEditorMenu(x, y int) {
	d := a.doc()
	m := &treeMenu{x: x, y: y, selected: -1, doc: d, version: d.version, symbolOffset: -1}
	selection := a.selectionAt(x, y)
	at := a.at(x, y)
	if a.lspAvailable() {
		if token, _, hit := a.symbolAt(x, y); hit {
			m.symbolOffset = token.lo()
		} else if !selection.empty() {
			if token := selectedSymbol(d.root, selection, at); !token.empty() {
				m.symbolOffset = token.lo()
			}
		}
	}
	// Paste at the clicked insertion point, independently of the LSP target.
	if selection.empty() {
		d.rememberSelection()
		d.set(point(at))
		a.block = boxSelection{}
	}
	a.treeMenu = m
}

func (m *treeMenu) count() int {
	if m.logo {
		return len(logoActions)
	}
	if m.doc != nil {
		if m.symbolOffset >= 0 {
			return len(clipboardActions) + len(symbolActions)
		}
		return len(clipboardActions)
	}
	if m.item.name == "" {
		return 2
	}
	n := 0
	if m.item.dir {
		n++
	}
	if m.remote {
		return len(treeActions) - 2 + n // Duplicate and Delete require a local filesystem.
	}
	return len(treeActions) + n
}
func (m *treeMenu) action(i int) treeAction {
	if m.logo {
		return logoActions[i]
	}
	if m.doc != nil {
		action := editorMenuAction(i)
		return treeAction{action.method, action.name, action.icon}
	}
	if m.item.dir && i == m.count()-1 {
		return treeAction{"search", "Search in Folder", iconSearch}
	}
	return treeActions[i]
}

type treeMenuLayout struct {
	panel box
	rows  [max(len(treeActions)+1, len(clipboardActions)+len(symbolActions))]box
}

// Prefer below and to the right. Flip each axis independently when the
// menu fits on the other side of the pointer.
func menuOrigin(at, size, start, end int) int {
	const gap = 2
	if at+gap+size > end && at-gap-size >= start {
		return at - gap - size
	}
	return clamp(at+gap, start, end-size)
}

func (a *app) treeMenuLayout() treeMenuLayout {
	topBar := a.barHeight()
	m := a.treeMenu
	gaps := 12
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			gaps += 9
		}
	}
	rowH := min(30, (a.h-topBar-gaps-6)/m.count())
	h := m.count()*rowH + gaps
	width := 200
	if m.doc != nil && m.symbolOffset >= 0 {
		width = min(288, a.w-12)
	}
	b := box{menuOrigin(m.x, width, 6, a.w-6), menuOrigin(m.y, h, topBar, a.h-6), width, h}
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
	if m.doc != nil {
		return m.symbolOffset >= 0 && (i == len(clipboardActions) || i == m.count()-1)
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
		if m.doc != nil {
			if key := profileShortcut(a.prefs.KeyboardMode, editorMenuAction(i).shortcut()); key != "" {
				a.keycap(r.x+r.w-9, r.y+r.h/2, key, a.dim)
			}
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
	if m.doc != nil {
		if a.doc() != m.doc || m.doc.version != m.version {
			return
		}
		action := editorMenuAction(i)
		if action.id == existingKey {
			a.runCommand(action.command)
		} else {
			a.askLSPAt(action.id, m.symbolOffset)
		}
		return
	}
	switch mode := m.action(i).mode; mode {
	case "switchProject":
		a.closeProject = true
	case "newWindow":
		a.newWindow = true
	case "copyPath":
		a.copyEntryPath(m.item.name)
	case "search":
		a.clearSearch()
		a.options.Folder = m.item.name
		a.focus = "search"
	case "delete":
		a.promptTrash(m.item)
	default:
		a.beginNaming(mode, m.item)
	}
}

func (a *app) treeMenuKey(e event) {
	m := a.treeMenu
	m.keyboard, m.pressed = true, 0
	if m.doc != nil && e.ctrl && !e.alt && !e.shift {
		for i, action := range clipboardActions {
			if e.key == action.key && profileShortcut(a.prefs.KeyboardMode, action.shortcut()) != "" {
				a.chooseTreeAction(i)
				return
			}
		}
	}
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
		if !m.logo && m.doc == nil {
			a.chooseTreeAction(2)
		} else if m.doc != nil && m.symbolOffset >= 0 {
			a.chooseTreeAction(m.count() - 1)
		}
	}
	a.paint = true
}

func (a *app) treeMenuMouse(e event) {
	a.mx, a.my = e.x, e.y
	l := a.treeMenuLayout()
	// In a small window the symbol menu can cover the click on both axes.
	// Keep that point outside for both hover and dismissal.
	inside := l.panel.has(e.x, e.y) && (e.x != a.treeMenu.x || e.y != a.treeMenu.y)
	hit := -1
	if inside {
		for i, r := range l.rows {
			if r.has(e.x, e.y) {
				hit = i
				break
			}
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
		if e.kind == evDown && !inside {
			a.treeMenu = nil
		} else if a.treeMenu.pressed.clicked(e, hit+1) {
			a.chooseTreeAction(hit)
		}
	}
}
