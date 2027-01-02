package main

import "time"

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
