package main

type treeMenu struct {
	item     entry // An empty path denotes blank space below the tree.
	x, y     int
	selected int
}

var treeActions = [...]struct{ mode, label string }{
	{"newFile", "New file"},
	{"newFolder", "New folder"},
	{"rename", "Rename"},
	{"duplicate", "Duplicate"},
}

func (m *treeMenu) count() int {
	if m.item.name == "" {
		return 2
	}
	return len(treeActions)
}

type treeMenuLayout struct {
	panel box
	rows  [len(treeActions)]box
}

func (a *app) treeMenuLayout() treeMenuLayout {
	m := a.treeMenu
	h := m.count()*30 + 12
	if m.count() > 2 {
		h += 9
	}
	b := box{clamp(m.x, 6, a.w-190), clamp(m.y, bar, a.h-h-6), 184, h}
	l := treeMenuLayout{panel: b}
	y := b.y + 6
	for i := 0; i < m.count(); i++ {
		if i == 2 {
			y += 9
		}
		l.rows[i] = box{b.x + 6, y, b.w - 12, 30}
		y += 30
	}
	return l
}

func (a *app) drawTreeMenu() {
	m, l := a.treeMenu, a.treeMenuLayout()
	a.full()
	a.panel(l.panel, 10)
	for i, r := range l.rows {
		if r.w == 0 {
			break
		}
		if i == m.selected {
			a.rounded(r, 5, a.active)
		}
		if i == 2 {
			a.fill(r.x+6, r.y-5, r.w-12, 1, a.border)
			a.note(r.x+r.w-29, r.y+19, "F2", a.dim)
		}
		a.text(r.x+10, r.y+20, treeActions[i].label, a.fg)
	}
}

func (a *app) chooseTreeAction(i int) {
	m := a.treeMenu
	a.treeMenu, a.paint = nil, true
	if i < 0 || i >= m.count() {
		return
	}
	a.beginNaming(treeActions[i].mode, m.item)
}

func (a *app) treeMenuKey(e event) {
	m := a.treeMenu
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
		a.chooseTreeAction(2)
	}
	a.paint = true
}

func (a *app) treeMenuMouse(e event) {
	a.mx, a.my = e.x, e.y
	hit := -1
	for i, r := range a.treeMenuLayout().rows {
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
		if a.treeMenu.selected != hit {
			a.treeMenu.selected, a.paint = hit, true
		}
	case evDown:
		if e.button != 1 {
			hit = -1
		}
		a.chooseTreeAction(hit)
	}
}
