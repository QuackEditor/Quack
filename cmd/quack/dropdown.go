package main

// Resolve the control on each layout so the list follows window and panel resizes.
type dropdown struct {
	anchor  func() box
	current int
	row     position
}

func (a *app) dropdownButton(b box, id symbol, label string) {
	open := a.treeMenu != nil && a.treeMenu.dropdown != nil && a.treeMenu.dropdown.anchor() == b
	over := open || a.overTool(b)
	if b.w < 8+chevronWidth+toolIconSpace {
		a.toolIcon(b, iconDown, over, false)
		return
	}
	if b.w < 48+toolIconSpace {
		label = ""
	}
	if !over {
		a.fillBox(b, a.toolRest())
	}
	a.toolFace(b, over, false)
	a.toolLabel(b, id, label, true, a.fg)
}

// Share popup dismissal, keyboard navigation and release-to-choose with menus.
func (a *app) showDropdown(anchor func() box, current int, choices ...menuAction) {
	if len(choices) == 0 {
		return
	}
	d := &dropdown{anchor: anchor, current: current}
	// The checkmark tracks the value. Only a pointer over a row or a
	// navigation key should highlight it, including on the opening frame.
	a.treeMenu = &treeMenu{dropdown: d, selected: -1, actions: choices}
	s := a.treeMenuLayout().scroll
	if s.pos == nil {
		a.treeMenu = nil
		return
	}
	s.moveTo((current+1)*s.stride - s.height)
	a.paint = true
}

func (a *app) dropdownLayout(m *treeMenu) treeMenuLayout {
	const gap, pad = 3, 4
	d := m.dropdown
	b := d.anchor()
	stride := max(24, a.fieldLine()+4)
	below := a.h - pad - b.y - b.h - gap
	above := b.y - gap - max(bar, a.barHeight()) - pad
	count := len(m.actions)
	up := count*stride+2*pad > below && above > below
	space := below
	if up {
		space = above
	}
	n := min(count, (space-2*pad)/stride)
	if b.w <= 0 || b.h <= 0 || n < 1 || a.windowWidth() < 64 {
		return treeMenuLayout{}
	}

	w := b.w
	for _, item := range m.actions {
		w = max(w, a.width(&a.small, item.label)+44+toolIconSpace)
	}
	if n < count {
		w += scrollW
	}
	w = min(w, a.windowWidth()-2*pad)
	h := n*stride + 2*pad
	x, y := b.x, b.y+b.h+gap
	if b.x+b.w/2 > a.windowWidth()/2 {
		x += b.w - w
	}
	if up {
		y = b.y - gap - h
	}
	x = clamp(x, pad, a.windowWidth()-pad-w)
	l := treeMenuLayout{panel: box{x, y, w, h}, list: box{x + pad, y + pad, w - 2*pad, h - 2*pad}}
	l.scroll = scrollList{header: l.list.y, height: l.list.h, stride: stride, count: count, pos: &d.row, motion: &a.wheel}
	l.scroll.bound()
	if n < count {
		l.list.w -= scrollW
		l.track = box{l.list.x + l.list.w, l.list.y, scrollW, l.list.h}
	}
	l.rows = make([]box, count)
	for i := range l.rows {
		l.rows[i] = box{l.list.x, l.scroll.origin() + i*stride, l.list.w, stride}
	}
	return l
}

func (a *app) drawDropdown(m *treeMenu, l treeMenuLayout) {
	if l.panel.w == 0 {
		a.treeMenu = nil
		return
	}
	a.panel(l.panel, 6)
	a.clip = l.list
	a.shiftY = l.scroll.shift(a.scale)
	for i, r := range l.rows {
		if r.y+r.h <= l.list.y || r.y >= l.list.y+l.list.h {
			continue
		}
		glyph := a.menuRowIcon(m, i, r, a.dim, a.blue)
		mid := r.y + r.h/2
		item := m.actions[i]
		a.icon(item.icon, r.x+15, mid, glyph)
		a.note(r.x+8+toolIconSpace, mid+4, a.fitName(&a.small, item.label, r.w-36-toolIconSpace), a.fg)
		if i == m.dropdown.current {
			a.icon(iconCheck, r.x+r.w-13, mid, a.fg)
		}
	}
	a.shiftY = scrollShift{}
	a.clipWindow()
	if l.track.w > 0 {
		a.drawScrollbar(l.scroll, l.track.x+l.track.w, a.drag == "dropdown" || l.track.has(a.mx, a.my))
	}
}
