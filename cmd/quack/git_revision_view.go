package main

import "strconv"

const revisionBar = 28

func (a *app) revisionDivider() int { return (a.Width + a.editorRight()) / 2 }
func (a *app) revisionToggle() box  { return box{a.w - 136, a.barHeight() + 2, 102, revisionBar - 4} }
func (a *app) revisionClose() box   { return box{a.w - 32, a.barHeight(), 30, revisionBar} }

func (a *app) drawRevisionBar(p *revisionPreview) {
	y := a.barHeight()
	mid := y + revisionBar/2
	a.fill(a.Width+1, y, a.w-a.Width-1, revisionBar, a.top)
	a.fill(a.Width+1, y+revisionBar-1, a.w-a.Width-1, 1, a.border)
	b := a.revisionToggle()
	label := "Side by side"
	end := b.x - 8
	if p.split {
		label = "Gutter view"
		if space := end - a.revisionDivider() - 12; space > 50 {
			a.note(a.revisionDivider()+10, mid+4, a.fitName(&a.small, p.rightTitle, space), a.fg)
		}
		end = min(end, a.revisionDivider()-6)
	}
	title := a.fitName(&a.small, p.leftTitle, max(0, end-a.Width-18))
	x := a.note(a.Width+12, mid+4, title, a.blue) + 14
	message := strconv.Itoa(len(p.hunks)) + " changes"
	switch {
	case p.busy():
		message = ""
		if p.due.IsZero() && p.labelAt.IsZero() {
			message = "Comparing…"
		}
	case p.problem != "":
		message = p.problem
	case len(p.hunks) == 0:
		message = "Identical"
	case len(p.hunks) == 1:
		message = "1 change"
	}
	if x+a.width(&a.small, message) <= end {
		a.note(x, mid+4, message, a.dim)
	}
	if b.has(a.mx, a.my) {
		a.rounded(b, 5, a.hover)
	}
	a.note(b.x+(b.w-a.width(&a.small, label))/2, mid+4, label, a.blue)
	c := a.revisionClose()
	if c.has(a.mx, a.my) {
		a.rounded(c.inset(2), 5, a.hover)
	}
	a.icon(iconClose, c.x+c.w/2, mid, a.dim)
}

func (a *app) drawRevisionMark(p *revisionPreview, h *gitHunk, right bool, y int, pane box, x0 int) ink {
	tint := a.red
	if right || h.removed == 0 {
		tint = a.gitNew
	}
	x := x0 - 8
	if !right && !p.split && h.removed == 0 {
		a.fill(x-4, y-2, 9, 4, tint)
		return a.muted
	}
	a.fill(pane.x, y, pane.w, a.lh, tint.opacity(28))
	w := 3
	if abs(a.mx-x) <= 7 && a.my >= y && a.my < y+a.lh {
		w = 6
	}
	a.fill(x-w/2, y, w, a.lh, tint)
	return tint
}

func (a *app) drawRevisionGap(p *revisionPreview, row, y, baseline int, pane box, x0 int, horizontal scrollShift) {
	if p.split || p.open == nil {
		a.fill(pane.x, y, pane.w, a.lh, a.pane)
		return
	}
	h := p.open
	i := row - h.old - h.removed
	if i == 0 {
		a.fill(pane.x, y, pane.w, a.lh, a.top)
		a.note(pane.x+10, y+a.lh/2+4, a.fitName(&a.small, p.rightTitle, pane.w-44), a.dim)
		if !p.draft.readOnly {
			a.note(pane.x+pane.w-164, y+a.lh/2+4, "Restore This Change", a.blue)
		}
		a.icon(iconClose, pane.x+pane.w-14, y+a.lh/2, a.dim)
		return
	}
	if i < 1 || i > h.added {
		return
	}
	a.fill(pane.x, y, pane.w, a.lh, a.gitNew.opacity(30))
	a.icon(iconPlus, x0-8, y+a.lh/2, a.gitNew)
	line := h.line + i - 1
	if a.prefs.LineNumbers {
		a.lineNumberAt(x0, line, baseline, a.gitNew, false)
	}
	t := p.draft.root
	size := p.draft.indent.size()
	left := t.start(line)
	from, b := t.visibleText(line, left, t.end(line), max(0, horizontal.logical/a.cw), a.columns()+2, size)
	x := x0 + (t.prefix(from).cells(size)-t.prefix(left).cells(size))*a.cw - horizontal.logical
	a.clip = box{x0 - 2, pane.y, pane.x + pane.w - x0 + 2, pane.h}
	a.shiftX = horizontal
	kind, _ := p.draft.languageFor(p.rightPath)
	a.codeText(b, x, x0, baseline, size, syntax{kind: kind}, from == left)
	a.shiftX = scrollShift{}
	a.clip = pane
}

// The left pane and right pane share a vertical scroll position, while
// selections, horizontal offsets, Find and keyboard focus are independent.
func (a *app) revisionHit(x, y int) (*gitHunk, bool) {
	p := a.revision
	s := a.editorList()
	if p.busy() || p.working && !a.liveComparison(p) || p.snapshot != p.draft.root || y < s.top() || y >= s.top()+s.height || x < a.Width+splitGrab || x >= a.editorRight() {
		return nil, false
	}
	row := a.baseRow(s.index(y))
	if h := p.open; h != nil && row >= h.old+h.removed && row <= h.old+h.removed+h.added {
		return h, true
	}
	edge, d := a.Width, p.old
	if p.split && x >= a.revisionDivider() {
		edge, d = a.revisionDivider(), p.draft
	}
	if abs(x-edge-a.documentGutter(d)+8) <= 8 {
		if !p.split {
			if h := p.hunkAt(a.baseRow(s.index(y + a.lh/2))); h != nil && h.removed == 0 {
				return h, false
			}
		}
		if p.split {
			gaps := p.gaps(d == p.draft)
			if gaps.view(gaps.source(row)) != row {
				return nil, false
			}
		}
		return p.hunkAt(row), false
	}
	return nil, false
}

func (a *app) revisionHover(x, y int) bool {
	p := a.revision
	if p == nil || p.old == nil {
		return false
	}
	if a.revisionToggle().has(x, y) || a.revisionClose().has(x, y) {
		return true
	}
	h, _ := a.revisionHit(x, y)
	return h != nil
}

func (a *app) setGitGutter(gutter bool) {
	a.prefs.GitGutter = gutter
	if err := a.prefs.save(); err != nil {
		a.message("Could not save diff view · " + err.Error())
	}
	if a.review != nil {
		focused := a.focus == "tree"
		a.openReview(a.review.item)
		if !focused {
			a.focus = "review"
		}
	} else if p := a.revision; p != nil && p.working {
		a.closeRevision()
	} else if p := a.revision; p != nil && p.split == gutter {
		p.toggleSplit()
	}
	a.paint = true
}

func (a *app) revisionPress(e event) bool {
	p := a.revision
	if a.findOpen() && (e.y < a.barHeight()+revisionBar || p.split && p.right != (e.x >= a.revisionDivider())) {
		a.dialogAction(dismissPanel)
	}
	if e.y < a.barHeight()+revisionBar {
		if e.button == 1 {
			if a.revisionClose().has(e.x, e.y) {
				a.exitHistory()
			}
			if a.revisionToggle().has(e.x, e.y) {
				a.setGitGutter(p.split)
				if a.focus != "tree" && a.review == nil {
					a.focus = "code"
				}
			}
		}
		return true
	}
	p.right = p.split && e.x >= a.revisionDivider()
	a.focus = "code"
	if (p.working || a.review != nil) && a.pickGitLine(e, p) {
		return true
	}
	h, inline := a.revisionHit(e.x, e.y)
	if h == nil {
		row := a.editorList().index(e.y)
		if a.handlers == &wrappedEditor {
			return !a.wrapGrid().segment(row, a.wrapSide()).valid
		}
		return a.viewRow(a.sourceLine(row)) != row
	}
	if e.button == 3 || p.split && e.button == 1 {
		if a.review != nil || p.working {
			a.changeMenu(e, p, h)
			return true
		}
		if p.draft.readOnly {
			if e.button == 3 && a.inspection() != nil {
				a.showRevisionMenu(e, a.copyID(a.inspection().id))
			}
			return true
		}
		a.showRevisionMenu(e, revisionAction{"Restore This Change", func() { a.restoreRevisionChange(p, h) }})
		return true
	}
	if e.button != 1 {
		return true
	}
	if inline {
		if a.baseRow(a.editorList().index(e.y)) == h.old+h.removed {
			if !p.draft.readOnly && e.x >= a.codeRight()-174 && e.x < a.codeRight()-30 {
				a.restoreRevisionChange(p, h)
			} else {
				p.open = nil
			}
		}
		return true
	}
	if p.open == h {
		p.open = nil
	} else {
		p.open = h
		s := a.editorList()
		a.revealRow(s, min(h.old+h.removed+h.added, h.old+s.pageRows()-2), 1)
	}
	return true
}
