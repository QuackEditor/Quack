package main

import (
	"math"
	"slices"
)

func (n *groupNode) handle() box {
	b := n.divider
	if n.down {
		b.y -= splitGrab
		b.h += splitGrab * 2
	} else {
		b.x -= splitGrab
		b.w += splitGrab * 2
	}
	return b
}

func (gs *editorGroups) at(x, y int) (*editorGroup, *groupNode) {
	if gs.single {
		if gs.focus.area.has(x, y) {
			return gs.focus, nil
		}
		return nil, nil
	}
	n := gs.root
	if !n.area.has(x, y) {
		return nil, nil
	}
	for n.leaf == nil {
		// During a tab drag the resize handles belong to the nearest pane.
		if gs.drag == nil && n.handle().has(x, y) {
			return nil, n
		}
		if n.down && y <= n.divider.y || !n.down && x <= n.divider.x {
			n = n.first
		} else {
			n = n.second
		}
	}
	return n.leaf, nil
}

// Find a perpendicular divider that actually reaches the requested edge.
// For example, at a vertical split look along the right edge of the left
// subtree and the left edge of the right subtree for horizontal lines.
func (n *groupNode) edgeDivider(down, far bool, pos int) *groupNode {
	for n.leaf == nil {
		second := far
		if n.down == down {
			delta := pos - n.axis()
			if abs(delta) <= 2*splitGrab {
				return n
			}
			second = delta > 0
		}
		if second {
			n = n.second
		} else {
			n = n.first
		}
	}
	return nil
}

func (n *groupNode) axis() int {
	if n.down {
		return n.divider.y
	}
	return n.divider.x
}

func (n *groupNode) cornerAt(x, y int) splitCorner {
	pos := y
	if n.down {
		pos = x
	}
	first := n.first.edgeDivider(!n.down, true, pos)
	second := n.second.edgeDivider(!n.down, false, pos)
	// Capture both arms of a cross. For two nearby T junctions, take
	// only the nearer arm so grabbing one never snaps the other to it.
	if first == nil || second != nil && abs(second.axis()-pos) < abs(first.axis()-pos) {
		first, second = second, first
	}
	if first == nil {
		return splitCorner{}
	}
	if second != nil && second.axis() != first.axis() {
		second = nil
	}
	v, h := n, first
	if n.down {
		v, h = first, n
	}
	return splitCorner{dx: x - v.axis(), dy: y - h.axis(), groups: [3]*groupNode{n, first, second}}
}

func (n *groupNode) resize(x, y int) {
	size, at := n.area.w-1, x-n.area.x
	if n.down {
		size, at = n.area.h-1, y-n.area.y
	}
	n.share = max(.05, min(.95, float64(at)/float64(max(1, size))))
}

func (n *groupNode) grow(g *editorGroup, delta float64) bool {
	if n.leaf != nil {
		return false
	}
	if n.first.leaf == g || n.second.leaf == g {
		if n.second.leaf == g {
			delta = -delta
		}
		n.share = max(.05, min(.95, n.share+delta))
		return true
	}
	return n.first.grow(g, delta) || n.second.grow(g, delta)
}

func (a *app) groupKey(id commandID) {
	gs := a.groups
	switch id {
	case splitRight, splitDown:
		a.splitEditor(id == splitDown)
	case nextGroup, prevGroup, moveNextGroup, movePrevGroup:
		step := 1
		if id == prevGroup || id == movePrevGroup {
			step = -1
		}
		a.cycleGroup(step, id == moveNextGroup || id == movePrevGroup)
	case maximizeGroup:
		gs.maximized = !gs.maximized
		a.groupChanged()
	case joinEditors:
		active := a.current()
		tabs := make([]*tab, 0, len(a.Tabs))
		seen := make(map[*tab]bool)
		gs.root.each(func(g *editorGroup) {
			for _, t := range g.tabs {
				if !seen[t] {
					tabs = append(tabs, t)
					seen[t] = true
				}
			}
		})
		if len(tabs) == len(a.Tabs) && slices.Contains(tabs, active) {
			a.Tabs, a.Active = tabs, slices.Index(tabs, active)
		}
		a.joinGroups()
		a.groupChanged()
	case growGroup, shrinkGroup:
		delta := .05
		if id == shrinkGroup {
			delta = -delta
		}
		gs.root.grow(gs.focus, delta)
		a.groupChanged()
	}
}

func (a *app) groupTab(i int) int {
	if a.grouped() {
		tabs := a.groups.focus.tabs
		if i < 0 || i >= len(tabs) {
			return -1
		}
		return slices.Index(a.Tabs, tabs[i])
	}
	return i
}

type groupDrag struct {
	from, over             *editorGroup
	title                  tabTitle
	grab, grabY            int
	tab                    *tab
	x, y                   int
	moving, close, discard bool
}

type groupDrop struct {
	to                  *editorGroup
	area                box
	row                 bool
	split, down, before bool
	at                  int
}

func (a *app) groupDrop() groupDrop {
	x, y, bar := a.mx, a.my, a.barHeight()
	r := box{a.Width, bar, a.w - a.Width, a.editorBottom() - a.findBarHeight() - bar}
	var drop groupDrop
	if gs := a.groups; gs != nil {
		if gs.drag == nil || !gs.drag.moving {
			return drop
		}
		g, _ := gs.at(x, y)
		if g == nil {
			return drop
		}
		drop.to = g
		drop.at = len(g.tabs)
		r = g.area
		if y < r.y+bar {
			r.h = bar
			drop.row, drop.area = true, r
			return drop
		}
		r.y += bar
		r.h -= bar
	} else if a.tabRow.drag == nil || a.current() == nil || a.current().doc == nil || a.gitPreviewOpen() || !r.has(x, y) {
		return drop
	}
	left, right, top, bottom := x-r.x, r.x+r.w-1-x, y-r.y, r.y+r.h-1-y
	side := min(left, right)
	vertical := min(top, bottom)
	// The center of another group accepts a move. Everywhere else in
	// the editor, including the source pane's center, split at the nearest edge.
	if drop.to != nil && drop.to != a.groups.drag.from && side >= min(100, r.w/4) && vertical >= min(85, r.h/4) {
		drop.area = r
		return drop
	}
	if side <= vertical {
		drop.before = left < right
		if drop.before {
			r.w /= 2
		} else {
			r.x += r.w / 2
			r.w -= r.w / 2
		}
	} else {
		drop.down, drop.before = true, top < bottom
		if drop.before {
			r.h /= 2
		} else {
			r.y += r.h / 2
			r.h -= r.h / 2
		}
	}
	drop.area, drop.split = r, true
	return drop
}

func (a *app) drawGroupDrop() {
	if a.tabRow.drag == nil && (a.groups == nil || a.groups.drag == nil) {
		return
	}
	drop := a.groupDrop()
	b := drop.area
	if b.w <= 0 || drop.row {
		return
	}
	a.full()
	a.fillBox(b, a.blue.opacity(45))
	// Keep the full separator highlight inside the target, even at window edges.
	d := a.drawRect(b)
	a.emit(d.x, d.y, d.w, handlePixels, -1, 0, a.blue)
	a.emit(d.x, d.y+d.h-handlePixels, d.w, handlePixels, -1, 0, a.blue)
	a.emit(d.x, d.y, handlePixels, d.h, -1, 0, a.blue)
	a.emit(d.x+d.w-handlePixels, d.y, handlePixels, d.h, -1, 0, a.blue)
}

func (a *app) dropGroupTab(d *groupDrag, drop groupDrop) {
	if drop.area.w == 0 || !slices.Contains(d.from.tabs, d.tab) || d.tab.doc == nil {
		return
	}
	to := drop.to
	if drop.split {
		to = &editorGroup{selected: d.tab, reveal: true}
		a.groups.insert(drop.to, to, drop.down, drop.before)
		if d.from == drop.to && len(d.from.tabs) == 1 {
			to.tabs = []*tab{d.tab}
			d.tab.cloneView(to)
			a.focusGroup(to, d.tab)
			return
		}
		drop.at = 0
	}
	a.moveGroupTab(d.from, to, d.tab, drop.at)
}

func (a *app) cancelGroupDrag() bool {
	if a.corner.groups[0] != nil {
		a.corner = splitCorner{}
		a.paint = true
		if a.drag == "corner" {
			a.drag = ""
			a.groupChanged()
			return true
		}
	}
	if a.session == nil || a.groups == nil || a.groups.drag == nil && a.groups.resize == nil {
		return false
	}
	a.finishGroupDrag(groupDrop{})
	a.groups.resize = nil
	a.paint = true
	return true
}

func (a *app) groupCapture(e event) bool {
	gs := a.groups
	if gs == nil || gs.drag == nil && gs.resize == nil {
		return false
	}
	a.mx, a.my, a.paint = e.x, e.y, true
	if !a.grouped() {
		a.cancelGroupDrag()
		return false
	}
	if n := gs.resize; n != nil {
		if e.kind == evMouse {
			n.resize(e.x, e.y)
		}
		if e.kind == evUp && e.button == 1 {
			gs.resize = nil
			a.groupChanged()
		}
		return true
	}
	d := gs.drag
	if e.kind == evMouse && !d.close && (d.moving || abs(e.x-d.x)+abs(e.y-d.y) >= 4) {
		d.moving = true
		a.trackGroupDrag(a.groupDrop())
	}
	if e.kind == evUp && e.button == 1 {
		drop := a.groupDrop()
		a.finishGroupDrag(drop)
		if d.close {
			if i := d.from.hit(a, e.x, e.y); i >= 0 && d.from.tabs[i] == d.tab && a.groupCloseAt(d.from, i) {
				if d.tab.Pinned {
					a.pinTab(d.tab)
				} else {
					a.removeTab(slices.Index(a.Tabs, d.tab), d.discard)
				}
			}
		}
	}
	return true
}

func (a *app) groupCloseAt(g *editorGroup, i int) bool {
	for _, h := range g.hits {
		if h.idx == i {
			return a.tabClose(h.box).has(a.mx, a.my)
		}
	}
	return false
}

func (a *app) groupMouse(e event) bool {
	if e.kind == evUp || !a.grouped() || a.drag != "" || a.popupOpen() || a.confirming() || a.onSplit(e.x) || a.problemsHandle().has(e.x, e.y) || a.strip.hit(e.x, e.y) != noButton {
		return false
	}
	gs := a.groups
	g, n := gs.at(e.x, e.y)
	if g == nil && n == nil {
		return false
	}
	if n != nil {
		icon := cursorWE
		if n.down {
			icon = cursorNS
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
		a.paint = true
		if e.kind == evDown && e.button == 1 {
			if e.clicks == 2 {
				n.share = .5
				a.groupChanged()
			} else {
				gs.resize = n
			}
		}
		return true
	}
	if e.y >= g.area.y+a.barHeight() {
		if g == gs.focus {
			return false
		}
		switch e.kind {
		case evDown:
			a.blurFind()
			a.focusGroup(g, g.selected)
			a.syncFind()
			return !a.grouped()
		case evWheel:
			a.withGroup(g, func(d *document) {
				s := a.editorList()
				delta := -e.dy
				if math.Abs(e.dx) > math.Abs(e.dy) && !d.binary() && a.handlers != &wrappedEditor {
					s = a.editorColumns()
					delta = e.dx
				}
				s.moveTo(s.offset() + int(math.Round(delta*a.prefs.wheelDistance(e, a.lh))))
			})
			a.paint = true
		case evMouse:
			icon := cursorArrow
			a.withGroup(g, func(*document) {
				if h := a.scopeAt(e.x, e.y); h != nil && (h.line >= 0 || h.label != "") {
					icon = cursorHand
					return
				}
				switch a.editorRegion(e.x, e.y) {
				case editorText:
					if a.inGutter(e.x) && a.foldHit(e.x, e.y) >= 0 {
						icon = cursorHand
					} else if !a.inGutter(e.x) {
						icon = cursorText
						if a.prefs.EnableLSP && !e.settled {
							a.scheduleHover(e.x, e.y)
						}
					}
				case editorHexOpen:
					icon = cursorHand
				}
			})
			if a.win != nil {
				a.win.pointer(icon)
			}
			a.paint = true
		}
		return true
	}
	i := g.hit(a, e.x, e.y)
	a.paint = true
	switch e.kind {
	case evWheel:
		delta := -e.dy
		if math.Abs(e.dx) > math.Abs(e.dy) {
			delta = e.dx
		}
		r := &g.row
		r.follow = false
		r.offset = position(clamp(r.offset.pixels(1)+int(math.Round(delta*a.prefs.wheelDistance(e, a.lh))), 0, max(0, r.extent-r.view.w)))
	case evMouse:
		if a.win != nil {
			icon := cursorArrow
			if g.add.has(e.x, e.y) || g.maximize.has(e.x, e.y) || i >= 0 && a.groupCloseAt(g, i) {
				icon = cursorHand
			}
			a.win.pointer(icon)
		}
	case evDown:
		a.blurFind()
		if g != gs.focus {
			a.focusGroup(g, g.selected)
		}
		if i < 0 {
			if e.button == 3 {
				a.openTabMenuAt(e.x, e.y, -1)
			} else if e.button == 1 {
				if g.add.has(e.x, e.y) {
					a.newUntitled()
				} else if g.maximize.has(e.x, e.y) {
					a.groupKey(maximizeGroup)
				}
			}
			return true
		}
		t := g.tabs[i]
		idx := slices.Index(a.Tabs, t)
		if idx < 0 {
			return true
		}
		switch e.button {
		case 3:
			a.openTabMenuAt(e.x, e.y, idx)
		case 2:
			a.removeTab(idx, true)
		case 1:
			close := a.groupCloseAt(g, i)
			if !close {
				a.switchTab(idx)
				if e.clicks == 2 {
					a.keepPreview()
				}
			}
			if a.grouped() {
				title := g.row.titles[i]
				left := g.row.view.x + title.x + int(math.Round(title.shift)) - g.row.offset.pixels(1)
				gs.drag = &groupDrag{from: g, tab: t, title: title, x: e.x, y: e.y,
					grab: e.x - left, grabY: e.y - g.area.y - tabTop, close: close, discard: e.ctrl}
			}
		}
	}
	return true
}
