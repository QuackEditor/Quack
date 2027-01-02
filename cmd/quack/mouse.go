package main

import "time"

const splitGrab = 3

func (a *app) setPointer(icon int) {
	if a.win != nil {
		a.win.pointer(icon)
	}
}

func (w *window) linkPointer(active bool) {
	if active {
		w.pointer(cursorHand)
	} else {
		w.pointer(cursorArrow)
	}
}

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

type selectionUnit uint8

const (
	dragChars selectionUnit = iota
	dragWords
	dragLines
)

// Keep both edges of the original token or line. Crossing it switches
// the fixed edge without dropping any of the initial selection.
func (start cursor) through(target cursor) cursor {
	if target.Anchor < start.Anchor {
		return cursor{start.Head, target.Anchor}
	}
	return cursor{start.Anchor, max(start.Head, target.Head)}
}

// Menu IDs start at one. Zero is the space between items.
type menuPress int

func (p *menuPress) clicked(e event, id int) bool {
	if e.button == 1 {
		switch e.kind {
		case evDown:
			*p = menuPress(id)
		case evUp:
			down := *p
			*p = 0
			return id != 0 && int(down) == id
		}
	}
	return false
}

func (a *app) sidebarTrack(s scrollList) box {
	if a.sidebarScrollbar(s).limit() == 0 {
		return box{}
	}
	return box{a.Width - scrollW, s.top(), scrollW - splitGrab, s.height}
}

// Anything that opens, toggles or navigates acts on press, like the file tree.
// These wait for release so moving off cancels them: they close, restore or
// leave the window. Retain the actual tab or hunk so a layout or document
// change in between cannot accidentally activate a different target.
type editorLink struct {
	restore     commandID
	close, open *tab
	discard     bool
	hunk        *gitHunk
	start       editorRegion // the duck, the path or an action below them
}

func (a *app) releaseLink(x, y int) {
	link := a.link
	a.link = editorLink{}
	a.paint = true
	switch {
	case link.start != outsideEditor:
		if a.editorRegion(x, y) != link.start {
			if link.start == editorTip && a.tipMotion != nil && a.tipMotion.previous == nil {
				a.tipMotion = nil
			}
			return
		}
		if link.start >= editorFolderPath {
			a.copyRoot(link.start)
			return
		}
		switch link.start {
		case editorDuck:
			a.runCommand(command{id: switchProject})
		case editorRootPath:
			a.copyRoot(link.start)
		case editorOpenFile:
			a.shortcutAction(event{key: "P", ctrl: true})
		case editorSearchProject:
			a.shortcutAction(event{key: "F", ctrl: true, shift: true})
		case editorCommands:
			a.openCommands()
		case editorTip:
			a.nextTip(time.Now())
		}
	case link.close != nil:
		if b, ok := a.tabAt(x, y); ok && a.tabClose(b.box).has(x, y) && b.idx < len(a.Tabs) && a.Tabs[b.idx] == link.close {
			if link.close.Pinned {
				a.pinTab(link.close)
			} else {
				a.removeTab(b.idx, link.discard)
			}
		}
	case link.open != nil:
		if a.current() == link.open && a.editorRegion(x, y) == editorHexOpen {
			a.openExternal(a.doc().path)
		}
	case link.hunk != nil:
		if h, _ := a.gutterHit(x, y); h == link.hunk && link.restore == a.restoreButton(x, y) {
			a.restoreChange(link.restore == restoreIndex)
		}
	}
}

type editorRegion int

// Whether a click does something while no file is open.
func (r editorRegion) starts() bool {
	return r >= editorDuck && r <= editorTip || r >= editorFolderPath
}

const (
	outsideEditor editorRegion = iota
	editorEmpty
	editorDuck
	editorRootPath
	editorOpenFile
	editorSearchProject
	editorCommands
	editorTip
	editorText
	editorMinimap
	editorScrollbar
	editorHexHeader
	editorHexOpen
	editorWorkspaceTitle
	editorFolderPath // plus the workspace folder index
)

// Resize handles extend into the adjoining panes. They own the entire
// grab area, including when a dragged divider stops at its size limit.
func (a *app) editorSeparatorAt(x, y int) bool {
	if a.zen {
		return false
	}
	if a.drag != "" {
		return a.drag == "split" || a.drag == "corner" || a.drag == "problemSplit" || a.drag == "webResize"
	}
	if a.onSplit(x) || a.webDividerAt(x, y) || a.problemsHandle().has(x, y) {
		return true
	}
	if a.grouped() && !a.groups.single {
		_, divider := a.groups.at(x, y)
		return divider != nil || a.groups.resize != nil
	}
	return false
}

func (a *app) editorRegion(x, y int) editorRegion {
	topBar := a.editorTop()
	switch {
	case x < a.editorLeft() || x >= a.editorEdge() || y < topBar || y >= a.editorFloor():
		return outsideEditor
	case a.editorSeparatorAt(x, y):
		return outsideEditor
	case a.scopeAt(x, y) != nil:
		return outsideEditor
	case (a.revision != nil || a.workBar()) && y < topBar+revisionBar:
		return outsideEditor
	case a.doc() == nil:
		if a.current() == nil && !a.gitPreviewOpen() && !a.popupOpen() && a.dialog == "" {
			l := a.startLayout()
			if l.duck.has(x, y) {
				return editorDuck
			}
			if l.title.has(x, y) {
				if a.workspace != nil {
					return editorWorkspaceTitle
				}
				return editorRootPath
			}
			if s := l.folders; y >= s.header && y < s.header+s.height {
				if i := s.index(y); i < s.count {
					if b, _ := a.startFolderRow(s, i); b.has(x, y) {
						return editorFolderPath + editorRegion(i)
					}
				}
			}
			if l.tip.has(x, y) {
				return editorTip
			}
			for i, v := range startActions {
				if l.actions[i].has(x, y) {
					return v.region
				}
			}
		}
		return editorEmpty
	case x >= a.editorEdge()-a.mapWidth():
		return editorMinimap
	case !a.zen && x >= a.editorEdge()-scrollW:
		return editorScrollbar
	case y < topBar+a.hexHeaderHeight() && a.doc().binary():
		if a.hexOpenBox().has(x, y) {
			return editorHexOpen
		}
		return editorHexHeader
	default:
		return editorText
	}
}

func (a *app) inGutter(x int) bool {
	if a.zen {
		return false
	}
	if a.doc().binary() {
		return x < a.hexGrid().hex
	}
	return x < a.codeX()
}

func (a *app) plainAt(x, y int) int {
	d := a.doc()
	if d.binary() {
		grid := a.hexGrid()
		row := a.plainEditorList().index(y)
		return min(d.root.len()-1, row*grid.cols+grid.column(x))
	}
	line := min(a.plainSourceLine(a.plainEditorList().index(y)), d.root.lines()-1)
	col := max(0, x-a.codeX()+a.horizontal.pixels(a.columnPos(d), a.cw)+a.cw/2) / a.cw
	size := d.indent.size()
	return d.root.offset(line, d.root.lineDirections(line, size).edge(col), size)
}

// Unlike at, hit tests must ignore space below the file and virtual diff rows.
func (a *app) plainTextLineAt(x, y int) (line, top int, ok bool) {
	d := a.doc()
	if d == nil || d.binary() || x < a.codeX() || x >= a.codeRight() || a.editorRegion(x, y) != editorText {
		return 0, 0, false
	}
	s := a.plainEditorList()
	row := s.index(y)
	line = a.plainSourceLine(row)
	if y < s.origin() || line >= d.root.lines() || a.plainViewRow(line) != row {
		return 0, 0, false
	}
	return line, s.origin() + row*a.lh, true
}

// In the gutter the whole row targets the selection beside it. In the
// text pane only the painted columns and drag endpoints are hits.
func (a *app) plainSelectionAt(x, y int) cursor {
	if x <= a.editorLeft()+splitGrab {
		return cursor{}
	}
	left := a.codeX()
	line, _, ok := a.plainTextLineAt(max(x, left), y)
	if !ok {
		return cursor{}
	}
	d := a.doc()
	start, end := d.root.start(line), d.root.end(line)
	col := d.root.lineDirections(line, d.indent.size()).edge(a.columnAt(x))
	for _, c := range d.visibleCursors(start, end) {
		span := d.root.selectedCells(c, start, end, d.indent.size())
		if span.left < span.right && (x < left || col >= span.left && col <= span.right) {
			return c
		}
	}
	return cursor{}
}

func (a *app) startSpanDrag(unit selectionUnit, x, y int) {
	a.drag, a.dragUnit = "select", unit
	a.dragStart = a.dragSpan(a.editorList(), x, y)
	a.doc().set(a.dragStart)
}

func (a *app) plainDragSpan(s scrollList, x, y int) cursor {
	d := a.doc()
	t := d.root
	row := s.index(y)
	if d.binary() {
		start := min(row, s.count-1) * d.hexCols
		return cursor{start, min(start+d.hexCols, t.len())}
	}
	line := min(a.sourceLine(row), t.lines()-1)
	start := t.start(line)
	if a.dragUnit == dragLines {
		return cursor{start, t.start(line + 1)}
	}
	end := t.end(line)
	if start == end {
		return point(start)
	}
	// Target the painted character, even on the right half of a glyph
	// or inside a tab. A whitespace run stops at the line boundary.
	col := t.lineDirections(line, d.indent.size()).cell(a.columnAt(x - a.cw/2))
	at := t.prev(t.offset(line, col+1, d.indent.size()))
	return cursor{runStart(t, at, start), runEnd(t, at, end)}
}

// Outside the pane, keep the endpoint on the visible edge at the
// pointer's actual column. Distance beyond the edge sets scroll speed.
func (a *app) extendSelection(s scrollList) {
	d := a.doc()
	y := clamp(a.my, s.top(), s.top()+s.height-1)
	if a.dragUnit != dragChars {
		d.cursorView = cursorIndex{}
		d.carets[len(d.carets)-1] = a.dragStart.through(a.dragSpan(s, a.mx, y))
	} else if d.binary() {
		d.selectBytes(a.grab, a.at(a.mx, y))
	} else if a.block.active {
		a.rectangle(min(d.root.lines()-1, a.sourceLine(s.index(y))), a.sourceColumnAt(a.mx, y))
	} else {
		d.cursorView = cursorIndex{}
		d.carets[len(d.carets)-1].Head = a.at(a.mx, y)
	}
}

func (a *app) inputHit(f *input, x int) cursor {
	pos := 0
	x = (x + f.scroll.pixels(1)) * 64
	face := &a.files
	if f == &a.startName {
		face = &a.heading
	}
	for pos < len(f.text) {
		n, w := a.labelUnit(face, f.text[pos:])
		if x < w/2 || a.dragUnit == dragWords && x < w {
			break
		}
		x -= w
		pos += n
	}
	if a.dragUnit == dragWords {
		if pos == len(f.text) {
			pos = f.prev(pos)
		}
		return cursor{runStart(f, pos, 0), runEnd(f, pos, f.len())}
	}
	return point(pos)
}

func (a *app) dragInput(f *input, x int) {
	c := a.inputHit(f, x-a.grab)
	if a.dragUnit == dragWords {
		c = a.dragStart.through(c)
		f.anchor = c.Anchor
	}
	f.at = c.Head
}

func (a *app) blurSearch() {
	if a.searchFocused() {
		a.focus = "code"
		if a.findFocused() {
			// A sidebar filter takes the focus without closing Find.
			a.focus = "dialog"
		}
		a.paint = true
	}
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

func (a *app) mouse(e event) {
	if a.focus == startNameFocus && e.kind == evDown && a.editorRegion(e.x, e.y) != editorWorkspaceTitle {
		a.endStartName(true)
	}
	if a.drag != "corner" && a.corner.active() {
		a.corner, a.paint = splitCorner{}, true
	}
	if a.web.resizeHover {
		a.web.resizeHover, a.paint = false, true
	}
	a.extensions.input = time.Now()
	a.bindEditor()
	a.syncFind()
	a.setSymbolModifier(e)
	resizing := a.panelResizePress(e)
	if !resizing && e.kind == evDown && a.focus == "commit" && a.gitView != nil && a.dialog == "" && a.settings == nil && !a.popupOpen() {
		l := a.commitLayout()
		if !l.frame.has(e.x, e.y) || l.button.has(e.x, e.y) || l.amend.has(e.x, e.y) {
			a.focus, a.paint = "tree", true
		}
	}
	if a.session != nil && a.groupCapture(e) {
		return
	}
	if a.titleBarMouse(e) {
		return
	}
	if a.checkout != nil && a.gitJob != nil {
		return
	}
	if a.drag == "logo" || a.drag == "window" {
		a.logoMouse(e)
		return
	}
	a.arrow.input(e)
	if a.messageMouse(e) {
		return
	}
	if a.drag == "historyScroll" {
		switch e.kind {
		case evMouse:
			a.mx, a.my = e.x, e.y
			a.dragHistoryTrack(e.x)
			return
		case evUp:
			if e.button != a.dragButton {
				return
			}
			a.drag = ""
			a.paint = true
			e.kind = evMouse
		default:
			return
		}
	}
	// A scrollbar owns motion until its button is released. Skip hover
	// hit tests even when crossing a dialog, the split or a window edge.
	if a.drag != "" {
		if list := a.scrollTarget(a.drag); list.pos != nil {
			switch e.kind {
			case evMouse:
				a.mx, a.my = e.x, e.y
				a.dragList(list, e.y)
				a.paint = true
				return
			case evDown:
				return
			case evUp:
				if e.button != a.dragButton {
					return
				}
				a.drag = ""
				a.paint = true
				// Refresh the hover and cursor at the release position now.
				e.kind = evMouse
			}
		}
	}
	if a.assist != nil && a.assistanceMouse(e) {
		return
	}
	if a.treeMenu == nil && a.commitHint != nil && a.commitHintMouse(e) {
		return
	}
	if a.treeMenu == nil && a.lsp != nil && a.hoverMouse(e) {
		return
	}
	if e.kind == evDown {
		a.macros.replay = nil
	}
	if e.kind == evDown {
		a.keys.stroke = ""
	}
	if e.kind == evDown && a.prefs.customKeys() {
		a.keys.cancelPending()
		defer a.syncKeyboard()
	}
	if e.kind == evDown && a.scanning != nil && !(a.scanning.sidebar && a.clearBox().has(e.x, e.y)) {
		a.cancelScan()
	}
	topBar := a.barHeight()
	searchRow := a.searchRow()
	treeTop := searchRow.y + searchRow.h
	if e.kind == evDown && e.button == 1 && e.x < a.Width-splitGrab && !a.popupOpen() && !a.confirming() {
		if a.globButton().has(e.x, e.y) {
			if a.projectFilter.open {
				a.closeFilter()
			} else {
				a.editGlobs()
			}
			return
		}
		if b := a.searchSteps(); b.has(e.x, e.y) {
			a.stepResult(e.x < b.x+b.w/2)
			return
		}
		if a.pressReplaceRow(e) || a.pressFilterRow(e) {
			return
		}
		if a.searchFilters().has(e.x, e.y) {
			for _, f := range a.searchFilterButtons() {
				if f.has(e.x, e.y) {
					a.toggleSearch(f.id)
				}
			}
			if a.finder.selection {
				a.dialogAction(dismissPanel)
			}
			a.focus = "search"
			return
		}
		if e.y >= a.contentBottom()-a.searchFooterHeight() && e.y < a.contentBottom() {
			if a.sidebarResults() == &a.resultList {
				a.jump(a.resultSelect)
			}
			return
		}
	}
	if !resizing && e.kind == evDown && (!searchRow.has(e.x, e.y) || e.x >= a.Width-splitGrab) {
		// Dismissing a popup can restore the previously focused search field.
		defer a.blurSearch()
	}
	// Keep selecting in the field that owns the press, even over menu rows.
	if a.drag == "input" {
		switch e.kind {
		case evMouse:
			if f := a.form(); f != nil {
				a.mx, a.my = e.x, e.y
				a.dragInput(f, e.x)
				a.setPointer(cursorText)
				a.paint = true
				return
			}
		case evUp:
			if e.button != 1 {
				return
			}
			a.paint = true
			// A release over a palette command must not change its selection.
			if a.picker != nil {
				a.drag = ""
				if a.win != nil && !a.commandLayout().field.has(e.x, e.y) {
					a.win.pointer(cursorArrow)
				}
				return
			}
			e.kind = evMouse
		case evWheel:
			return
		}
		a.drag = ""
	}
	if a.treeMenu != nil {
		a.treeMenuMouse(e)
		// An outside press can dismiss the menu and close Timeline in one click.
		if a.treeMenu == nil && e.kind == evDown && e.button == 1 && a.timelineCloseButton().has(e.x, e.y) {
			a.exitHistoryList()
		}
		return
	}
	if a.naming != nil {
		a.namingMouse(e)
		return
	}
	if a.drag == "select" {
		switch e.kind {
		case evWheel:
			// Wheel coordinates can be stale during pointer capture.
			a.scroll(e)
			return
		case evDown, evUp:
			if e.button != a.dragButton {
				return
			}
		}
	}
	x, y := e.x, e.y
	wasX, wasY := a.mx, a.my
	a.mx, a.my, a.myOffsetPx = x, y, e.yOffsetPx
	if e.kind == evMouse && !a.linkedSymbol.empty() && a.editorSeparatorAt(x, y) {
		a.refreshSymbolLink()
	}
	if e.kind == evDown && a.tabRow.drag != nil {
		a.endTabDrag(false)
	}
	if a.tabRow.drag != nil {
		switch {
		case e.kind == evMouse:
			a.moveTabDrag(time.Now())
			a.paint = true
		case e.kind == evUp && e.button == 1:
			if drop := a.groupDrop(); drop.split {
				a.endTabDrag(false)
				a.beginGroups()
				drop.to = a.groups.focus
				a.dropGroupTab(&groupDrag{from: drop.to, tab: a.current()}, drop)
			} else {
				a.endTabDrag(true)
			}
		}
		return
	}
	if a.picker != nil {
		a.paletteMouse(e)
		return
	}
	if e.button == 1 && a.link != (editorLink{}) {
		if e.kind == evUp {
			a.releaseLink(x, y)
			return
		}
		if e.kind == evDown {
			a.link = editorLink{}
		}
	}
	if e.kind == evDown && a.settings == nil && a.gotoOpen() && !a.dialogLayout().panel.has(x, y) {
		a.dialogAction(dismissPanel)
		return
	}
	if !a.zen && a.termVisible() && a.terminalMouse(e) {
		// The terminal handles motion over its text without repainting.
		// Clear the previous tab, toolbar or divider hover on the way in.
		if e.kind == evMouse && (a.terminalBar().has(wasX, wasY) || a.term.dividerAt(wasX, wasY, a.contentBottom()) != 0 ||
			a.terminalScrollbarAt(wasX, wasY) != a.terminalScrollbarAt(e.x, e.y)) {
			a.paint = true
		}
		return
	}
	if e.kind == evDown && e.button == 1 && a.timelineCloseButton().has(x, y) {
		a.exitHistoryList()
		return
	}
	if e.kind == evDown && a.timelineFilterButton().has(x, y) {
		a.timelineMenu(e)
		return
	}
	if a.cornerMouse(e) || (a.web.client != nil || a.web.width > 0) && a.webMouse(e) {
		a.status.copied = false
		return
	}
	if a.settings == nil && a.statusMouse(e, wasY) {
		return
	}
	doubleClick := e.button == 1 && e.clicks == 2
	commit := ""
	if e.kind == evDown {
		a.hexHigh = 0
		a.dragButton = e.button
		a.dragUnit = dragChars
		quick := a.quickClick
		a.quickClick = ""
		commit, a.quickCommit = a.quickCommit, ""
		if a.logoArea().has(x, y) && !a.popupOpen() && !a.confirming() {
			if e.button == 1 {
				a.pressTitleBar(e)
			} else {
				a.pressLogo(e)
			}
			return
		}
		if a.settings == nil && x < a.Width-splitGrab && y < searchRow.y {
			return
		}
		// Quick Open hides its results on the first click. Don't send
		// the second click to the tree row that just appeared under it.
		if doubleClick && quick != "" && quick == a.activeName() && x < a.Width && y >= treeTop {
			a.keepPreview()
			return
		}
	}
	// The bottom divider overlaps the last few pixels of docked Find.
	resizeFind := a.findOpen() && (resizing || a.drag == "problemSplit" || a.drag == "split" || a.drag == "graphSplit")
	if a.settings == nil && !resizeFind && (a.confirming() || a.gotoOpen() || a.findOpen()) && a.dialogMouse(e, wasX, wasY, a.dialogAction) {
		return
	}
	if e.kind == evDown && a.settings == nil {
		a.finder.diff.repeat = false
		if !resizing && a.findFocused() && (a.overview() != nil || a.compactReview()) {
			a.blurFind()
		}
	}
	if a.settings == nil && a.groupMouse(e) {
		return
	}
	if a.settings == nil && a.scopeMouse(e, wasX, wasY) {
		return
	}
	if a.settings == nil && a.dialog == "" && (a.pageMouse(e) || a.overviewMouse(e)) {
		return
	}
	if a.settings == nil && a.dialog == "" && a.gitView != nil && (a.commitMouse(e) || a.reviewMouse(e) || a.diffMouse(e)) {
		return
	}
	if e.kind == evWheel {
		if a.settings == nil && a.scrollRebase(e) {
			return
		}
		a.scroll(e)
		return
	}
	if a.settings != nil {
		a.settingsMouse(e)
		return
	}
	if a.drag == "outputSelect" && (e.kind == evUp || e.kind == evMouse) {
		a.selectOutput(e)
		return
	}
	if e.kind == evUp {
		// The edge can stop short of the pointer. Clear its highlight.
		a.paint = a.paint || a.drag == "split" || a.drag == "problemSplit" || a.drag == "mergeSplit"
		a.drag = ""
		if e.button == 1 && a.pressed != noButton {
			a.releaseButton(x, y)
		}
		return
	}
	d := a.doc()
	if e.kind == evMouse {
		a.mouseMotion(e, wasX, wasY, topBar, searchRow, d)
		return
	}
	if e.kind != evDown {
		return
	}
	// Hit-test against the frame under the pointer before clearing bounce.
	// Start any new track motion only after cancelling the old one.
	var afterHit func()
	delegated := false
	defer func() {
		if !delegated {
			a.finishPress(&afterHit)
		}
	}()
	a.paint = true
	button := a.strip.hit(x, y)
	if button >= leftPanelButton {
		if e.button == 1 && button == settingsButton {
			afterHit = a.toggleSettings
		} else if e.button == 1 && button == newTabButton {
			afterHit = a.newUntitled
		} else if e.button == 1 {
			a.pressed = button
		}
		return
	}
	if a.dialog != "" && !(resizing && a.findFocused()) {
		if a.confirming() || a.dialog == "conflict" {
			return
		}
		if a.findFocused() {
			a.blurFind()
		} else {
			a.dialogAction(dismissPanel)
		}
	}
	if a.onSplit(x) {
		if doubleClick {
			full := a.maxSidebarWidth()
			if a.Width >= full {
				a.SidebarShare = defaultSidebarShare
				a.fitSidebar()
			} else {
				a.resizeSidebar(full)
			}
			a.resizeWebTab()
		} else {
			a.drag = "split"
		}
		return
	}
	if after, ok := a.problemsPress(e, doubleClick); ok {
		afterHit = after
		return
	}
	if x < a.Width {
		delegated = true
		a.sidebarPress(e, searchRow, doubleClick, commit)
		return
	}
	if y < topBar {
		if a.tabRow.profile.contains(a.guest, x, y) {
			a.guestPress(e)
			return
		}
		if _, ok := a.tabAt(x, y); !ok && a.overOverviewTab(x, y) {
			a.overviewPress(e)
			return
		}
		if e.button == 3 && button == noButton {
			a.openTabMenu(x, y)
			return
		}
		if area, ok := a.tabAt(x, y); ok && area.idx < len(a.Tabs) {
			if e.button == 2 {
				a.removeTab(area.idx, true)
			} else if e.button == 1 && a.tabClose(area.box).has(x, y) {
				a.link.close = a.Tabs[area.idx]
				a.link.discard = e.ctrl
			} else {
				a.switchTab(area.idx)
				if doubleClick {
					a.keepPreview()
				}
				if e.button == 1 && (len(a.Tabs) > 1 || a.doc() != nil) {
					a.tabRow.drag = &tabDrag{press: x, grab: x - area.x, grabY: y - area.y}
				}
			}
			return
		}
		if e.button == 1 {
			a.pressed = button
		}
		return
	}
	delegated = true
	a.editorPress(e, topBar, doubleClick, d)
}

// Keep the action local to each hit test so click closures stay on the stack.
func (a *app) finishPress(afterHit *func()) {
	a.stopScroll()
	if action := *afterHit; action != nil {
		action()
	}
}

func (a *app) mouseMotion(e event, wasX, wasY, topBar int, searchRow box, d *document) {
	x, y := e.x, e.y

	a.refreshSymbolLink()
	if a.drag == "split" {
		// Several motions can arrive before paint. Gutter hit testing
		// would reflow a changed document at every intermediate width.
		a.resizeSidebar(x)
		a.setPointer(cursorWE)
		if !a.resizeWebTab() {
			a.paint = true
		}
		return
	}
	icon := cursorArrow
	replaceField, replaceAll := a.replaceRow()
	filterField, clearFilter := a.filterRow()
	hit, virtual := a.gutterHit(x, y)
	region := a.editorRegion(x, y)
	overBlame := a.blameAt(x, y).id != ""
	mergeIcon, overMerge := a.mergePointer(x, y)
	rebaseIcon, overRebase := a.rebasePointer(x, y)
	if a.prefs.EnableLSP && region == editorText && a.drag == "" && !e.settled {
		a.scheduleHover(x, y)
	}
	switch {
	case a.drag == "select":
		if region != editorText || !a.inGutter(x) {
			icon = cursorText
		}
	case a.drag == "" && e.resizeCursor != 0:
		icon = e.resizeCursor
	case a.onSplit(x):
		icon = cursorWE
	case a.drag == "" && a.overProblemsButton(x, y):
		icon = cursorHand
	case a.drag == "graphSplit" || a.drag == "problemSplit" || a.drag == "" && (a.graphHandle().has(x, y) || a.problemsHandle().has(x, y)):
		icon = cursorNS
	case a.timelineCloseButton().has(x, y), a.timelineFilterButton().has(x, y), a.graphSearchButton().has(x, y), a.syncGear().has(x, y), a.overSyncButton(x, y), a.overInspectorHeading(x, y), a.overFileSteps(x, y), a.overFilesLabel(x, y):
		icon = cursorHand
	case a.session != nil && a.logs.visible && a.logs.current != nil && a.problemsPanel().has(x, y) && !a.problemsHeader().has(x, y):
		s := a.problemsList()
		if a.problemsTrack(s).has(x, y) {
			break
		}
		icon = cursorText
		if a.outputHit(s, x, y).location(a.logs.current) != nil {
			icon = cursorHand
		}
	case a.problemAt(x, y) >= 0:
		icon = cursorHand
	case a.drag == "" && (a.graphBar().has(x, y) || a.problemsHeader().has(x, y)):
		icon = cursorArrow // only the edge above a bar shows the resize pointer
	case a.overConflicts(x, y), a.overGitHeader(x, y):
		icon = cursorHand
	case a.overView(x, y):
		icon = cursorHand
	case overRebase:
		icon = rebaseIcon
	case overMerge:
		icon = mergeIcon
	case a.strip.drag.has(x, y):
		icon = cursorArrow
	case a.clearBox().has(x, y), clearFilter.has(x, y), a.globButton().has(x, y):
		icon = cursorHand
	case searchRow.has(x, y) || replaceField.has(x, y) || filterField.has(x, y):
		icon = cursorText
	case replaceAll.has(x, y):
		icon = cursorHand
	case region == editorMinimap || region == editorScrollbar || x < a.Width && a.sidebarTrack(a.sidebarAt(y).scrollList).has(x, y):
		icon = cursorArrow
	case a.fieldButtonAt(x, y) != noField:
		icon = cursorHand
	case a.overMessage(x, y), a.overByline(x, y):
		icon = cursorText
	case a.historyAt(x, y) >= 0, a.overFolderBranch(x, y):
		icon = cursorHand
	case region == editorText && a.inGutter(x) && a.foldHit(x, y) >= 0:
		icon = cursorHand
	case region == editorWorkspaceTitle:
		icon = cursorText
	case !a.linkedSymbol.empty() || region.starts() || overBlame || hit != nil || region == editorHexOpen || a.revisionHover(x, y) || a.overHeadingButton(x, y):
		icon = cursorHand
	case virtual:
		icon = cursorArrow
	case region == editorText && !a.inGutter(x):
		icon = cursorText
	case y < topBar && a.strip.hit(x, y) != noButton:
		icon = cursorHand
	case y < topBar:
		tab, ok := a.tabAt(x, y)
		if ok && a.tabClose(tab.box).has(x, y) || a.tabClose(a.guest).has(x, y) || a.tabClose(a.overviewTab).has(x, y) {
			icon = cursorHand
		}
	}
	a.setPointer(icon)
	switch a.drag {
	case "graphSplit":
		a.resizeGraphPanel(a.contentBottom() - y + a.grab)
	case "problemSplit":
		a.resizeProblems(a.contentBottom() - y + a.grab)
		if a.resizeWebTab() {
			return
		}
	case "mergeSplit":
		a.resizeMerge(y - a.grab - topBar)
	case "rebaseRow", "rebaseText":
		a.dragRebase(e)
	case "select":
		if d != nil {
			a.extendSelection(a.editorList())
		}
	case "":
		// A single motion event can cross the entire tree or minimap.
		// Skip repainting only when both endpoints share a region.
		if region != outsideEditor && region == a.editorRegion(wasX, wasY) && a.syncUI.editor == nil {
			a.paint = a.paint || region == editorText && a.foldHoverChanged(x, y, wasX, wasY) || a.onSplit(x) != a.onSplit(wasX) ||
				a.problemsHandle().has(x, y) != a.problemsHandle().has(wasX, wasY)
			if len(a.blame.hits) > 0 && (x != wasX || y != wasY) {
				a.paint = a.paint || overBlame || a.blameAt(wasX, wasY).id != ""
			}
			if a.revision != nil {
				a.paint = a.revisionHover(x, y) || a.revisionHover(wasX, wasY) || a.paint
			}
			if len(a.changes.hunks) > 0 {
				prior, _ := a.gutterHit(wasX, wasY)
				a.paint = a.paint || prior != hit
			}
			return
		}
	}
	a.paint = true
}

func (a *app) sidebarPress(e event, searchRow box, doubleClick bool, commit string) {
	var afterHit func()
	defer a.finishPress(&afterHit)
	x, y := e.x, e.y

	// The first click of a double-click can put the panel under the pointer.
	a.graphMoved = a.graphMoved && e.clicks > 1
	again := e.button == 1 && a.graphMoved
	// The commit can cover the list after the first click.
	if doubleClick && commit != "" && (again || a.commits() == nil) {
		a.keepCommit(commit)
		return
	}
	if e.button == 1 && !again && a.graphHandle().has(x, y) {
		a.pressGraphHandle(y, doubleClick)
		return
	}
	if a.pressRebase(e) || a.pressView(e) || a.pressConflicts(e) {
		return
	}
	if a.syncGear().has(x, y) {
		if e.button == 1 && !again {
			a.pressSyncGear()
		}
		return
	}
	if e.button == 1 && a.syncBar(x, y, true) {
		return
	}
	if searchRow.has(x, y) {
		if e.button != 1 {
			return
		}
		if f := a.historyField(); f != nil {
			a.focus = "historyQuery"
			if a.clearBox().has(x, y) {
				a.clearHistorySearch()
				return
			}
			a.clickInput(f, a.searchBox(), e)
			return
		}
		if a.clearBox().has(x, y) {
			a.clearSearch()
			return
		}
		a.focus = "search"
		a.clickInput(&a.search, a.searchBox(), e)
		return
	}
	if a.graphBar().has(x, y) {
		if e.button == 1 && !again && a.graphSearchButton().has(x, y) {
			a.openHistorySearch()
		} else if e.button == 1 && !again {
			a.pressGraphHandle(y, doubleClick)
		}
		return
	}
	p := a.sidebarAt(y)
	s := p.scrollList
	if h := a.commits(); h != nil && s.pos == &h.row && e.button == 1 && y >= s.top()+s.height {
		afterHit = func() { a.pressHistoryTrack(s, x, y) }
		return
	}
	if p.first > 0 && y >= s.header && y < s.top() {
		if e.button == 1 && !a.wantsResults() {
			if a.gitFoldButton(p).has(x, y) {
				a.openEntry(p.first - 1)
			} else {
				a.treeSelect = p.first - 1
				a.openReview(a.entries[a.treeSelect])
				if doubleClick && a.showingKept() && a.current().diff.changes != nil {
					a.keepPreview()
				}
				a.focus = "tree"
			}
		}
		return
	}
	if a.sidebarTrack(s).has(x, y) {
		if s.limit() > 0 {
			a.searchBar.hold = false
		}
		afterHit = func() { a.startDrag(s, y, p.scrollMode()) }
		return
	}
	if v := a.inspection(); v != nil && p.first != graphRows && !a.wantsResults() && y >= s.header && y < s.top()+s.height {
		a.inspectorPress(e, s, v)
		return
	}
	if y >= s.top()+s.height || y < s.top()-s.visualOffset() {
		return
	}
	i := s.index(y)
	if a.wantsResults() {
		if i >= len(a.results) {
			return
		}
		if e.button == 1 && x < 31 && a.replacingProject() {
			a.toggleReplacement(i)
			return
		}
		afterHit = func() {
			path, quick := a.results[i].path, a.quick
			a.jump(i)
			if a.activeName() == path {
				if doubleClick {
					a.keepPreview()
				} else if quick && e.button == 1 {
					a.quickClick = path
				}
			}
		}
		return
	}
	if a.history != nil || p.first == graphRows {
		if again && p.first == graphRows {
			return
		}
		i := a.historyAt(x, y)
		if i < 0 {
			return
		}
		if e.button == 1 {
			hit := a.historyTarget(i, x)
			afterHit = func() {
				h := a.commits()
				if h == nil || i >= len(h.rows) {
					return
				}
				id := h.rows[i].id
				if doubleClick && id == commit {
					a.keepCommit(id)
					return
				}
				a.chooseHistory(i, hit.ref, hit.hash)
				a.quickCommit = id
			}
		} else if e.button == 3 {
			a.historyMenu(e, i, a.historyTarget(i, x))
		}
		return
	}
	if p.first < 0 || p.first > 0 && (y < s.origin() || i >= s.count) {
		return
	}
	i, level, pinned := a.treeHit(p, y)
	if e.button == 3 {
		m := &treeMenu{x: x, y: y, selected: -1, fileTree: a.gitView == nil, remote: a.remote != nil}
		if y >= s.origin() && i < len(a.entries) {
			m.item = a.entries[i]

			if a.gitView != nil {
				if r := a.changesRepo(); r != nil {
					if !m.item.dir {
						a.openFolderChange(*r, m.item, &e)
					}
					return
				}
				if m.item.name == "" || m.item.staged && m.item.dir {
					return
				}
				if !m.item.dir {
					a.gitMenu(e, m.item, nil, "")
					return
				}
			}
		}
		if m.fileTree && m.item.name != "" {
			a.showFileMenu(e, m.item)
			return
		}
		a.treeMenu = m
		return
	}
	if e.button == 1 && a.gitView == nil && (y < s.origin() || i >= len(a.entries)) {
		// Tree focus keeps the active tab from highlighting its file.
		a.treeSelect, a.focus = -1, "tree"
		return
	}
	if i >= len(a.entries) {
		return
	}
	item := a.entries[i]
	if e.button == 1 && a.folderBranchHit(item, x, y) {
		a.selectFolderGraph(item.name)
		return
	}
	if e.button == 1 && a.canStageRow(item) && a.stageBox(s, i-p.first).has(x, y) {
		// The row moves away at once. Don't stage whatever replaces it.
		if !doubleClick {
			a.startStage(&stageRequest{status: a.git.gitStatus, item: item})
		}
		return
	}
	if pinned {
		// When its children disappear, leave the folder where it was clicked.
		s.moveTo(s.pad + (i-p.first-level)*s.stride)
	}
	a.openEntry(i)
	if doubleClick && !item.dir && !item.staged && a.review == nil && a.activeName() == item.name {
		a.keepPreview()
	} else if a.gitView != nil {
		a.focus = "tree"
	}
	return
}

func (a *app) editorPress(e event, topBar int, doubleClick bool, d *document) {
	var afterHit func()
	defer a.finishPress(&afterHit)
	x, y := e.x, e.y
	region := a.editorRegion(x, y)
	if region == editorDuck && e.button != 1 {
		a.pressLogo(e)
		return
	}
	if e.button == 1 && region == editorWorkspaceTitle {
		if a.focus == startNameFocus {
			b := a.startLayout().title
			b.x += 3
			a.clickInput(&a.startName, b, e)
		} else {
			a.focus = startNameFocus
			a.startName.set(a.title())
			a.startName.selectAll()
		}
		a.paint = true
		return
	}
	if e.button == 1 && region.starts() {
		a.link.start = region
		if region == editorTip {
			a.pressTip(time.Now())
		}
		return
	}
	if e.button == 1 && region == editorText {
		if hit := a.blameAt(x, y); hit.id != "" {
			afterHit = func() { a.openAttribution(hit) }
			return
		}
	}
	if a.workBar() && y < topBar+revisionBar && x >= a.Width {
		if view, ok := a.diffViewAt(x, y); ok && view != gutterView && e.button == 1 {
			a.closeHunk()
			a.setDiffView(view)
		}
		if e.button == 1 && a.revisionClose().has(x, y) {
			a.closeGitView()
		}
		return
	}
	if p := a.revision; p != nil && p.old != nil && (region == editorText || y < topBar+revisionBar && x >= a.Width) {
		if steps := a.revisionSteps(p); e.button == 1 && steps.has(x, y) {
			afterHit = func() { a.stepRevision(x < steps.x+steps.w/2) }
			return
		}
		if a.revisionPress(e) {
			return
		}
		d = a.doc()
	}
	if d == nil {
		return
	}
	// In history, revisionPress owns pane focus. Scrolling the shared
	// minimap must also leave keyboard navigation in the sidebar intact.
	if a.revision == nil {
		a.focus = "code"
	}
	switch region {
	case editorHexOpen:
		if e.button == 1 && e.clicks <= 1 {
			a.link.open = a.current()
		}
		return
	case editorScrollbar:
		afterHit = func() { a.startDrag(a.editorList(), y, "scroll") }
		return
	case editorMinimap:
		if e.button == 1 {
			afterHit = func() { a.startDrag(a.editorList(), y, "minimap") }
		}
		return
	case outsideEditor, editorHexHeader:
		return
	}
	if (e.button == 1 || e.button == 3) && a.inGutter(x) {
		if line := a.foldHit(x, y); line >= 0 {
			id := foldBlock
			if _, ok := d.folds.at(line); ok {
				id = unfoldBlock
			}
			if e.button == 3 {
				a.openFoldMenu(e, line, id)
			} else {
				afterHit = func() { a.foldCommand(id, line) }
			}
			return
		}
	}
	if h, handled := a.gutterPress(e); handled {
		if e.button == 1 && h != nil {
			if id := a.restoreButton(x, y); id != 0 {
				a.link.hunk, a.link.restore = h, id
			} else if a.comparison != nil && a.changes.open == h && x >= a.codeRight()-30 {
				afterHit = a.endComparison
			} else {
				afterHit = func() { a.toggleHunk(h) }
			}
		}
		return
	}
	a.target, d.pending = nil, -1
	if doubleClick && !d.readOnly {
		a.keepPreview()
	}
	if d.binary() {
		if e.button != 1 {
			return
		}
		pos := a.at(x, y)
		grid := a.hexGrid()
		d.asciiColumn = x >= grid.ascii-a.cw
		if x < grid.hex-a.cw || e.clicks >= 3 {
			a.startSpanDrag(dragLines, x, y)
			return
		}
		a.grab = pos
		if e.shift {
			a.grab = d.hexAnchor()
			d.selectBytes(a.grab, pos)
		} else {
			d.set(point(pos))
		}
		a.drag = "select"
		return
	}
	if e.button == 3 {
		a.openEditorMenu(x, y)
		return
	}
	if e.button == 1 && a.symbolHeld {
		if token := a.symbolLinkAt(x, y); !token.empty() {
			d.rememberSelection()
			d.set(point(token.lo()))
			a.block = boxSelection{}
			// A cached local match can start scrolling immediately.
			afterHit = func() { a.followSymbol(token) }
			return
		}
	}
	x = a.previewSourceX(x, y)
	pos := a.at(x, y)
	a.completion = nil
	a.cancelHints()
	d.rememberSelection()
	d.cursorView = cursorIndex{}
	a.block = boxSelection{}
	if e.alt && e.shift && e.button == 1 {
		row, col := d.root.prefix(pos).lines, a.sourceColumnAt(x, y)
		a.block = boxSelection{true, row, col, -1, -1}
		a.rectangle(row, col)
		a.drag = "select"
		return
	}
	if e.clicks >= 3 || !a.zen && x < a.codeX()-8 {
		a.startSpanDrag(dragLines, x, y)
		return
	}
	if e.clicks == 2 {
		a.startSpanDrag(dragWords, x, y)
		return
	}
	if e.alt {
		for i, c := range d.carets {
			if c.Head == pos {
				if len(d.carets) > 1 {
					d.carets = append(d.carets[:i], d.carets[i+1:]...)
				}
				return
			}
		}
		d.carets = append(d.carets, point(pos))
	} else if e.shift {
		d.carets[len(d.carets)-1].Head = pos
	} else {
		d.set(point(pos))
	}
	if e.clicks == 1 {
		a.drag = "select"
	}
}

func (a *app) dialogMouse(e event, oldX, oldY int, action func(dialogPart)) bool {
	l := a.dialogLayout()
	inside := l.panel.has(e.x, e.y)
	modal := a.confirming() || a.dialog == "ssh"
	id := l.hit(e.x, e.y)
	if a.disabledPart(id) {
		id = noPart
	}
	switch e.kind {
	case evWheel:
		return modal || inside
	case evMouse:
		if l.panel.has(oldX, oldY) || inside || a.dialogPressed != noPart {
			a.paint = true
		}
		if inside || a.gotoOpen() || modal && e.y >= a.barHeight() {
			icon := cursorArrow
			if id == queryField || id == replaceField {
				icon = cursorText
			} else if id != noPart {
				icon = cursorHand
			}
			a.setPointer(icon)
			return true
		}
	case evDown:
		if !inside {
			return modal && a.strip.hit(e.x, e.y) < minimizeButton
		}
		if e.button != 1 {
			return true
		}
		a.stopScroll()
		a.paint = true
		if id == queryField || id == replaceField {
			if a.dialog == "" {
				a.dialog = a.findMode()
			}
			if id == replaceField {
				a.focus = "replacement"
				a.uncoverMatch()
			} else {
				a.focus = "dialog"
			}
			a.clickInput(a.form(), l.textBox(id), e)
		} else {
			a.dialogPressed = id
		}
		return true
	case evUp:
		if e.button == 1 && a.dialogPressed != noPart {
			pressed := a.dialogPressed
			a.dialogPressed = noPart
			a.paint = true
			if id == pressed {
				action(id)
			}
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
