package main

import (
	"math"
	"path/filepath"
	"slices"
)

// Reviews, extension pages and Zen mode temporarily own the entire surface.
func (a *app) grouped() bool {
	if a.session == nil || a.groups == nil || a.zen || a.gitPreviewOpen() || a.workBar() {
		return false
	}
	t := a.current()
	return t != nil && t.diff == nil && t.page == nil
}

func (a *app) paneGroup() *editorGroup {
	if a.passive != nil {
		return a.passive
	}
	if a.grouped() && a.groups.focus.area.w > 0 {
		return a.groups.focus
	}
	return nil
}

func (a *app) editorLeft() int {
	if g := a.paneGroup(); g != nil {
		return g.area.x
	}
	return a.Width
}
func (a *app) editorEdge() int {
	if g := a.paneGroup(); g != nil {
		return g.area.x + g.area.w
	}
	return a.w
}
func (a *app) editorTop() int {
	if g := a.paneGroup(); g != nil {
		return g.area.y + a.barHeight()
	}
	return a.barHeight()
}
func (a *app) editorFloor() int {
	if g := a.paneGroup(); g != nil {
		return g.area.y + g.area.h
	}
	return a.editorBottom() - a.findBarHeight()
}

func (n *groupNode) minimum(bar int) (int, int) {
	if n.leaf != nil {
		return 155, bar + 50
	}
	x, y := n.first.minimum(bar)
	u, v := n.second.minimum(bar)
	if n.down {
		return max(x, u), y + v + 1
	}
	return x + u + 1, max(y, v)
}

func (n *groupNode) layout(r box, bar int) {
	n.area = r
	if g := n.leaf; g != nil {
		g.area = r
		return
	}
	a, b := r, r
	x, y := n.first.minimum(bar)
	u, v := n.second.minimum(bar)
	if n.down {
		a.h = clamp(int(math.Round(float64(r.h-1)*n.share)), y, r.h-1-v)
		n.divider = box{r.x, r.y + a.h, r.w, 1}
		b.y, b.h = r.y+a.h+1, r.h-a.h-1
	} else {
		a.w = clamp(int(math.Round(float64(r.w-1)*n.share)), x, r.w-1-u)
		n.divider = box{r.x + a.w, r.y, 1, r.h}
		b.x, b.w = r.x+a.w+1, r.w-a.w-1
	}
	n.first.layout(a, bar)
	n.second.layout(b, bar)
}

func (a *app) layoutGroups() {
	gs, bar := a.groups, a.barHeight()
	r := box{a.Width, bar, a.w - a.Width, max(bar, a.editorBottom()-a.findBarHeight()-bar)}
	minW, minH := gs.root.minimum(bar)
	gs.root.each(func(g *editorGroup) { g.area = box{} })
	gs.single = gs.maximized || r.w < minW || r.h < minH
	if gs.single {
		gs.focus.area = r
	} else {
		gs.root.layout(r, bar)
	}
}

// Keep the full width of every group available for tabs, even as the
// title bar gains Save buttons or the window controls change platforms.
func (b *barLayout) groupTitle(start int) int {
	// Keep Join next to the panel controls as Save and Save All appear.
	join := b.buttons[leftPanelButton]
	join.x -= join.w
	b.buttons[joinEditorsButton] = join
	for _, id := range []barButton{saveButton, saveAllButton} {
		if b.buttons[id].w > 0 {
			b.buttons[id].x -= join.w
		}
	}
	b.drag.w = max(0, b.drag.x+b.drag.w-start-join.w)
	b.drag.x = start
	return b.drag.w
}

func (a *app) groupBar(layout barLayout) {
	space := layout.groupTitle(a.tabStart())
	a.layoutGroups()
	gs, bar := a.groups, a.barHeight()
	dir, file := filepath.Split(a.activeName())
	width := max(0, space-28)
	file = a.fitName(&a.small, file, width)
	prefix := a.fitName(&a.small, a.title()+"   /   "+dir, width-a.width(&a.small, file))
	x, baseline := a.tabStart()+14, a.drawY(bar/2+4)
	pen := a.labelFrom(&a.small, x, 0, baseline, prefix, a.dim)
	a.labelFrom(&a.small, x, pen, baseline, file, a.fg)

	a.tabRow = tabStrip{profile: a.prefs.tabProfile(bar - tabTop), follow: true}
	a.tabs = nil
	a.guest, a.overviewTab = box{}, box{}
	gs.root.each(func(g *editorGroup) {
		if g.area.w == 0 {
			return
		}
		b := g.area
		b.h = bar
		a.drawGroupTabs(g, b, layout.buttons[closeButton].w)
	})
	a.strip = layout
	a.setDragArea(layout.drag)
	a.drawButtons()
}

func (a *app) drawGroupTabs(g *editorGroup, b box, closeWidth int) {
	a.clip = b
	a.fill(b.x, b.y, b.w, b.h, a.top)
	a.bottomLine(b.x, b.y+b.h, b.w, a.border)
	// Match the title bar's rightmost button, including its rounding at odd widths.
	const addWidth = 30
	if closeWidth == 0 {
		closeWidth = addWidth
	}
	g.maximize = box{b.x + b.w - closeWidth, b.y, closeWidth, b.h}
	space := max(0, b.w-addWidth-closeWidth)
	r := &g.row
	if r.view.w != space {
		g.reveal = true
	}
	r.view = box{b.x, b.y, space, b.h}
	a.layoutGroupTitles(g)
	offset := r.offset.pixels(1)
	a.clip = r.view
	a.shiftX = a.wheel.shift(&r.offset, 1, a.scale)
	g.hits = g.hits[:0]
	front := g.selected
	extent := 0
	if r.drag != nil {
		front = a.groups.drag.tab
	}
	var chosen tabArea
	for i, title := range r.titles {
		if title.owner == front && r.drag != nil && r.drag.outside {
			continue
		}
		slot := title.x + int(math.Round(title.shift))
		extent = max(extent, slot+title.w)
		x := b.x + slot - offset
		if x >= b.x+space || x+title.w <= b.x {
			continue
		}
		area := tabArea{box{x, b.y + tabTop, title.w, b.h - tabTop}, i}
		if title.owner == front {
			chosen = area
			continue
		}
		g.hits = append(g.hits, area)
	}
	if chosen.w > 0 {
		g.hits = append(g.hits, chosen)
	}
	canHover := a.groups.drag == nil && !a.popupOpen() && !a.editorSeparatorAt(a.mx, a.my)
	hover := g.hit(a, a.mx, a.my)
	focused := g == a.groups.focus || r.drag != nil
	for _, hit := range g.hits {
		on := r.titles[hit.idx].owner == front
		a.drawFileTab(r, hit, tabLook{
			selected: on && focused,
			inactive: on && !focused,
			hover:    canHover && hit.idx == hover,
		})
	}
	a.shiftX = scrollShift{}
	a.tabFades(r.view, [2]int{offset, extent - space - offset})
	a.clip = b
	g.add = box{b.x + min(extent, space), b.y, addWidth, b.h}
	for _, button := range []box{g.add, g.maximize} {
		id, color := iconPlus, a.dim
		if button == g.maximize {
			id = iconExpandGroup
			if a.groups.maximized {
				id = iconRestoreGroups
			}
		}
		x, y := button.x+button.w/2, button.y+button.h/2
		if canHover && button.has(a.mx, a.my) {
			color = a.fg
			a.roundFace(box{x - 13, y - 13, 26, 26})
		}
		a.icon(id, x, y, color)
	}
	a.full()
}

func (g *editorGroup) hit(a *app, x, y int) int {
	if g.row.view.has(x, y) {
		for i := len(g.hits) - 1; i >= 0; i-- {
			h := g.hits[i]
			if h.idx < len(g.tabs) && h.idx < len(g.row.titles) && g.row.titles[h.idx].owner == g.tabs[h.idx] && a.tabRow.profile.contains(h.box, x, y) {
				return h.idx
			}
		}
	}
	return -1
}

// Borrow an inactive view for painting, minimap updates and hit testing.
// Restore the active document and scroll animations before event dispatch.
func (a *app) withGroup(g *editorGroup, visit func(*document)) {
	wheel, horizontal := a.wheel, a.horizontal
	a.wheel, a.horizontal = wheelMotion{}, wheelMotion{}
	a.withGroupView(g, visit)
	a.wheel, a.horizontal = wheel, horizontal
}

func (a *app) withGroupView(g *editorGroup, visit func(*document)) {
	t := g.selected
	i := slices.Index(a.Tabs, t)
	if i < 0 || t.doc == nil {
		return
	}
	d := t.doc
	if v := t.parked[g]; v != nil {
		d.swapView(v)
		defer d.swapView(v)
	}
	active, handlers, changes := a.Active, a.handlers, a.changes
	hex := a.hexHigh
	a.hexHigh = 0
	if i != active || changes.open != nil {
		a.changes = diffTracker{}
	}
	a.Active, a.passive = i, g
	a.bindEditor()
	visit(d)
	a.Active, a.passive, a.handlers, a.changes = active, nil, handlers, changes
	a.hexHigh = hex
}

func (a *app) drawGroups() {
	gs := a.groups
	gs.root.each(func(g *editorGroup) {
		if g == gs.focus || g.area.w <= 0 {
			return
		}
		if g.selected.doc == nil {
			a.clip = g.area
			a.note(g.area.x+14, g.area.y+a.barHeight()+28, "Select to open", a.dim)
			a.full()
			return
		}
		a.withGroup(g, func(d *document) {
			if d.binary() {
				a.hexView(d)
				return
			}
			s := a.editorList()
			if d.src.ready == nil {
				s.bound()
			}
			a.drawCodePane(s, d, a.editorLeft(), a.codeRight())
			a.finishEditor(s)
		})
	})
	a.codeView()
	if !gs.single {
		a.drawGroupDividers(gs.root)
	}
}

func (a *app) drawGroupDividers(n *groupNode) {
	if n.leaf != nil {
		return
	}
	b := n.divider
	if n.down {
		a.topLine(b.x, b.y, b.w, a.border)
	} else {
		a.leftLine(b.x, b.y, b.h, a.border)
	}
	hover := a.drag == "" && a.groups.resize == nil && a.groups.drag == nil && !a.corner.active() && n.handle().has(a.mx, a.my)
	if n == a.groups.resize || slices.Contains(a.corner.groups[:], n) || hover {
		if n.down {
			a.highlightPanelHandle(b)
		} else {
			a.highlightSidebarHandle(a.drawX(b.x), b.y, b.y+b.h)
		}
	}
	a.drawGroupDividers(n.first)
	a.drawGroupDividers(n.second)
}
