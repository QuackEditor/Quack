package main

import "strconv"

// The expanded view inserts a header and the removed lines before the
// changed text. None of those rows belong to the editable document.
func (h *gitHunk) viewRow(line int) int {
	if h != nil && line >= h.line {
		return line + 1 + h.removed
	}
	return line
}

func (h *gitHunk) sourceLine(row int) int {
	if h != nil && row >= h.line {
		return max(h.line, row-1-h.removed)
	}
	return row
}

// Project the viewport back to file coordinates for session checkpoints.
func (g *diffTracker) sourceRow() position {
	if h := g.open; h != nil && g.row > position(h.line) {
		return max(position(h.line), g.row-position(1+h.removed))
	}
	return g.row
}

func (a *app) closeHunk() {
	g := &a.changes
	if g.open == nil {
		return
	}
	a.stopScroll()
	if d := a.doc(); d != nil && g.name == a.activeName() {
		d.row = g.sourceRow()
	}
	g.open = nil
	g.pick = diffPick{anchor: -1, head: -1}
	if a.drag == "diffSelect" {
		a.drag = ""
	}
	a.paint = true
}

func (a *app) toggleHunk(h *gitHunk) {
	g := &a.changes
	was := g.open
	a.closeHunk()
	if was == h {
		return
	}
	g.pick = diffPick{anchor: -1, head: -1}
	if a.doc().folds != nil {
		a.setFolds(nil)
	}
	g.open, g.row = h, a.doc().row
	s := a.editorList()
	// Keep the context still if the whole change already fits. For a
	// long replacement bring the start into view and scroll normally.
	top := a.visualRow(h.line) * a.lh
	height := a.visualRow(h.line+1+h.removed+h.added)*a.lh - top
	if height+2*s.pad > s.height {
		if h.added > 0 && top < s.offset() {
			// Keep the clicked line in view deep inside a large addition.
			s.moveTo(s.offset() + a.visualRow(h.line+1+h.removed)*a.lh - top)
		} else {
			s.moveTo(top)
		}
	} else if s.offset() > top {
		s.moveTo(top - a.lh)
	} else if end := top + height + 2*s.pad; end > s.offset()+s.height {
		s.moveTo(end - s.height)
	}
	a.paint = true
}

func (a *app) markerX() int {
	if a.prefs.LineNumbers && a.changes.open == nil {
		return a.codeX() - 5
	}
	return a.codeX() - 8
}

// A selected source row takes precedence over a marker on right-click.
// Virtual diff rows and unselected markers keep their own actions.
func (a *app) gutterPress(e event) (*gitHunk, bool) {
	h, hit := a.gutterHit(e.x, e.y)
	if hit && e.button == 3 && !a.selectionAt(e.x, e.y).empty() {
		return nil, false
	}
	return h, hit
}

// A click on a deletion can land on either side of the line boundary.
// Leave the number itself available for the usual full-line selection.
func (a *app) gutterHit(x, y int) (*gitHunk, bool) {
	if a.zen || a.editorSeparatorAt(x, y) {
		return nil, false
	}
	g := &a.changes
	if a.revision != nil || len(g.hunks) == 0 || x < a.editorLeft()+4 || x >= a.codeRight() || y < a.editorTop() || y >= a.editorFloor() {
		return nil, false
	}
	if d := a.doc(); d == nil || g.name != a.activeName() || g.snapshot != d.root {
		return nil, false
	}
	s := a.editorList()
	row := a.baseRow(s.index(y))
	h := g.open
	gutter := abs(x-a.markerX()) <= 6 && (h != nil || !a.prefs.LineNumbers || x > a.codeX()-foldGutterEnd)
	if h != nil && row >= h.line && row < h.viewRow(h.line) && y >= s.origin() {
		if row == h.line || gutter {
			return h, true
		}
		return nil, true
	}
	if !gutter {
		return nil, false
	}
	gap := s.index(y + a.lh/2)
	if hit := g.at(a.sourceLine(gap)); hit != nil && hit != h && hit.added == 0 && a.visualRow(a.baseRow(gap)) == gap && abs(y-s.origin()-gap*a.lh) <= 6 {
		return hit, true
	}
	if hit := g.at(a.plainSourceLine(row)); hit != nil && hit.added > 0 && y >= s.origin() && row < s.count {
		return hit, true
	}
	return nil, false
}

func (a *app) drawMarkers(s scrollList) {
	if a.zen {
		return
	}
	g := &a.changes
	if len(g.hunks) == 0 {
		return
	}
	hover, _ := a.gutterHit(a.mx, a.my)
	x := a.markerX()
	for row := s.index(a.editorTop() - 6); row <= min(s.count, s.index(a.editorFloor()+6)); row++ {
		line := a.sourceLine(row)
		h := g.at(line)
		if h == nil || g.open == h {
			continue
		}
		y := s.origin() + s.rowTop(row)
		w := 4
		if h == hover {
			w = 8
		}
		if h.added == 0 {
			if a.visualRow(a.baseRow(row)) != row {
				continue
			}
			a.icon(iconDeletion, x, y, a.red)
			if h == hover {
				a.fill(x-6, y-1, 12, 2, a.red)
			}
			continue
		}
		col := a.gitNew
		if h.removed > 0 {
			col = a.gitChanged
		}
		a.fill(x-w/2, y, w, a.lh, col)
	}
}

func (a *app) hunkRow(row, y, baseline int, horizontal scrollShift) {
	g := &a.changes
	h := g.open
	x, w := a.editorLeft(), a.codeRight()-a.editorLeft()
	if row == h.line {
		mid := y + a.lh/2
		a.fill(x, y, w, a.lh, a.top)
		a.topLine(x, y, w, a.thumb)
		a.icon(iconBranch, x+17, mid, a.dim)
		label := "HEAD → Editor"
		if g.index {
			label = "Staged → Editor"
		}
		if c := a.comparison; c != nil {
			label = a.fitName(&a.small, c.label+" → Editor", max(20, w-155))
		}
		at := a.note(x+34, mid+4, label, a.fg) + 16
		if h.removed > 0 {
			at = a.note(at, mid+4, "−"+strconv.Itoa(h.removed), a.red) + 10
		}
		if h.added > 0 {
			a.note(at, mid+4, "+"+strconv.Itoa(h.added), a.gitNew)
		}
		if a.comparison == nil && a.codeRight()-a.editorLeft() >= 430 {
			over := commandID(0)
			if a.overTool(box{x, y, w, a.lh}) {
				over = a.restoreButton(a.mx, a.my)
			}
			a.toolButton(a.restoreBox(restoreHead, y).toolRow(), "Restore HEAD", false, over == restoreHead)
			a.toolButton(a.restoreBox(restoreIndex, y).toolRow(), "Restore staged", false, over == restoreIndex)
		}
		c := box{x + w - 29, y, 28, a.lh}
		a.closeButton(c, a.overTool(c))
		return
	}
	a.fill(x, y, w, a.lh, a.red.opacity(33))
	if g.pick.selected(row) {
		a.fill(x, y, w, a.lh, a.selection)
	}
	a.icon(iconMinus, a.markerX(), y+a.lh/2, a.red)
	i := row - h.line - 1
	if a.prefs.LineNumbers {
		a.lineNumber(h.old+i, baseline, a.red, false)
	}
	t := g.before
	line := h.offset + i
	size := a.doc().indent.size()
	left := t.start(line)
	leftCol := max(0, horizontal.logical/a.cw)
	from, b := t.visibleText(line, left, t.end(line), leftCol, a.columns()+2, size)
	x0 := a.codeX()
	start := (t.prefix(from).cells(size) - t.prefix(left).cells(size)) * a.cw
	clip := a.clip
	a.clip.x, a.clip.w = x0-2, a.codeRight()-x0+2
	a.shiftX = a.codeShift(x0, horizontal)
	if a.prefs.IndentGuides && leftCol < guideLevels*size {
		// Removed rows from unrelated hunks can be adjacent in the snapshot.
		// Only use each row's own indentation here.
		a.drawGuides(x0-horizontal.logical, y, size, t.lineIndent(left, from, size, b))
	}
	kind, _ := a.doc().languageFor(a.activeName())
	a.codeText(b, x0+start-horizontal.logical, x0, baseline, size, syntax{kind: kind}, from == left)
	a.shiftX = scrollShift{}
	a.clip = clip
}
