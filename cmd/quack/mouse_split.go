package main

// Drag the sidebar's right edge to resize it.
func (a *app) onSplit(x int) bool { return a.Width > 0 && abs(x-a.Width) <= splitGrab }

// Keep the edges chosen at mouse-down even when the pointer crosses another
// divider. The offsets prevent a jump when grabbing just beside the lines.
type splitCorner struct {
	side, right, graph, bottom bool
	groups                     [3]*groupNode // through line and up to two arms
	dx, dy                     int
}

func (c splitCorner) active() bool { return c.graph || c.bottom || c.groups[0] != nil }

func (a *app) splitCornerAt(x, y int) splitCorner {
	edge := a.Width
	right := a.web.width > 0 && abs(x-a.w) <= splitGrab
	var root *groupNode
	if a.grouped() && !a.groups.single && a.groups.root.area.w > 0 {
		root = a.groups.root
	}
	if right {
		edge = a.w
	} else if !a.onSplit(x) {
		if root != nil {
			if b := a.problemsPanel(); b.h > 0 && abs(y-b.y) <= splitGrab && root.area.y+root.area.h == b.y {
				if n := root.edgeDivider(false, true, x); n != nil {
					return splitCorner{bottom: true, dx: x - n.axis(), dy: y - b.y, groups: [3]*groupNode{n}}
				}
			}
			if _, n := a.groups.at(x, y); n != nil {
				return n.cornerAt(x, y)
			}
		}
		return splitCorner{}
	}
	c := splitCorner{side: true, right: right, dx: x - edge}
	if b := a.problemsPanel(); b.h > 0 && abs(y-b.y) <= 2*splitGrab {
		c.bottom, c.dy = true, y-b.y
	}
	// At a four-way junction both horizontal edges follow the pointer.
	// Otherwise choose the nearer edge when the grab areas overlap.
	if !right {
		if g := a.graphBar(); g.h > 0 && abs(y-g.y) <= 2*splitGrab && (!c.bottom || abs(y-g.y) < abs(c.dy) || y-g.y == c.dy) {
			c.bottom = c.bottom && y-g.y == c.dy
			c.graph, c.dy = true, y-g.y
		}
	}
	if root != nil {
		if n := root.edgeDivider(true, right, y); n != nil {
			dy := y - n.axis()
			if !c.active() || abs(dy) < abs(c.dy) || dy == c.dy {
				c.graph = c.graph && dy == c.dy
				c.groups[0], c.dy = n, dy
			}
		}
	}
	return c
}

func (a *app) cornerMouse(e event) bool {
	if a.drag != "corner" {
		if a.drag != "" || e.kind != evMouse && (e.kind != evDown || e.button != 1) {
			return false
		}
		// A docked Find bar leaves the editor dividers available.
		find := a.dialog == "find" && a.grouped() && a.settings == nil && !a.popupOpen()
		if a.popupOrDialog() && !find {
			return false
		}
		a.corner = a.splitCornerAt(e.x, e.y)
		if find && a.corner.groups[0] == nil {
			a.corner = splitCorner{}
		}
		if !a.corner.active() {
			return false
		}
		a.web.leave()
	}
	c := a.corner
	a.paint = true
	a.setPointer(cursorMove)
	switch e.kind {
	case evDown:
		a.stopScroll()
		if e.clicks != 2 {
			a.drag = "corner"
			break
		}
		if c.right {
			a.resizeWebSide(defaultWebSideWidth)
		} else if c.side {
			a.SidebarShare = defaultSidebarShare
			a.fitSidebar()
		}
		if c.graph {
			a.GraphShare = defaultGraphShare
		}
		if c.bottom {
			a.ProblemsShare = defaultProblemsShare
		}
		for _, n := range c.groups {
			if n != nil {
				n.share = .5
			}
		}
		if c.groups[0] != nil {
			a.groupChanged()
		}
		a.resizeWebTab()
		a.corner = splitCorner{}
	case evMouse:
		if a.drag == "corner" {
			x, height := e.x-c.dx, a.contentBottom()-e.y+c.dy
			if c.right {
				a.resizeWebSide(a.windowWidth() - x)
			} else if c.side {
				a.resizeSidebar(x)
			}
			if c.graph {
				a.resizeGraphPanel(height)
			}
			if c.bottom {
				a.resizeProblems(height)
			}
			for _, n := range c.groups {
				if n != nil {
					n.resize(x, e.y-c.dy)
				}
			}
			a.resizeWebTab()
		}
	case evUp:
		if e.button == 1 {
			a.drag, a.corner = "", splitCorner{}
			if c.groups[0] != nil {
				a.groupChanged()
			}
		}
	}
	return true
}

// Outside-click handlers run before the divider that owns the press.
func (a *app) panelResizePress(e event) bool {
	if e.kind != evDown || e.button != 1 || a.drag != "" || a.session == nil {
		return false
	}
	x, y := e.x, e.y
	if a.onSplit(x) || a.webDividerAt(x, y) || a.splitCornerAt(x, y).active() {
		return true
	}
	if x < a.Width {
		return !(a.graphMoved && e.clicks > 1) && (a.graphHandle().has(x, y) ||
			a.graphBar().has(x, y) && !a.graphSearchButton().has(x, y) && !a.syncGear().has(x, y))
	}
	return a.problemsResizeAt(x, y) || a.termVisible() && a.term.dividerAt(x, y, a.contentBottom()) != 0
}
