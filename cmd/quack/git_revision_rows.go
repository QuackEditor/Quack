package main

import (
	"slices"
	"sort"
)

// Store only padding between aligned blocks, not one entry per file line.
// A gap belongs immediately before line. Its first screen row is row.
type lineGap struct{ line, row, size int }
type lineGaps []lineGap

// Each alignment is immutable so a minimap worker can finish sampling
// the previous comparison while the editor installs a new one.
type revisionAlignment struct {
	leftRows, rightRows lineGaps
	stacked             bool // removed lines above added lines in one pane
}

// Whether the row holds a line instead of padding for the other version.
func (g lineGaps) has(row int) bool { return g.view(g.source(row)) == row }

// Measure without the minimap so showing it can't switch the layout back.
func (a *app) fitRevision() {
	p := a.revision
	if p == nil || p.old == nil || a.cw == 0 {
		return
	}
	if stacked := p.split && a.wantsUnified(p); stacked != p.stacked {
		pos := p.draftPosition()
		p.align(stacked)
		p.showDraft(pos)
	}
}

// The gutter each version needs on its own, whichever layout is showing.
func (a *app) revisionGutter(p *revisionPreview) int {
	return max(a.gutterWidth(p.old), a.gutterWidth(p.draft))
}

// The horizontal space for one version. Stacked versions share it.
func (a *app) revisionPane(right bool) (int, int) {
	p := a.revision
	switch {
	case !p.split || p.stacked:
		return a.Width, a.editorRight()
	case right:
		return a.revisionDivider(), a.editorRight()
	}
	return a.Width, a.revisionDivider()
}

// Which version a click lands on. Unchanged stacked lines are the draft's.
func (a *app) revisionSide(x, y int) bool {
	p := a.revision
	if !p.split {
		return false
	}
	if p.stacked {
		return p.rightRows.has(a.baseRow(a.editorList().index(y)))
	}
	return x >= a.revisionDivider()
}

// In a stacked comparison the focused version draws all of its lines so
// a selection never disappears. The other adds only what it alone has.
func (p *revisionPreview) hides(right bool, row int) bool {
	return p.split && p.stacked && right != p.right && p.gaps(!right).has(row)
}

func (g lineGaps) view(line int) int {
	i := sort.Search(len(g), func(i int) bool { return g[i].line > line })
	if i == 0 {
		return line
	}
	v := g[i-1]
	return v.row + v.size + (line - v.line)
}

func (g lineGaps) source(row int) int {
	i := sort.Search(len(g), func(i int) bool { return g[i].row > row })
	if i == 0 {
		return row
	}
	v := g[i-1]
	return v.line + max(0, row-v.row-v.size)
}

func (p *revisionPreview) gaps(right bool) lineGaps {
	if right {
		return p.rightRows
	}
	if p.split {
		return p.leftRows
	}
	if h := p.open; h != nil {
		end := h.old + h.removed
		return lineGaps{{end, end, 1 + h.added}}
	}
	return nil
}

func (p *revisionPreview) rowCount() int {
	n := p.gaps(false).view(p.old.root.lines())
	if p.split {
		n = max(n, p.rightRows.view(p.draft.root.lines()))
	}
	return n
}

// Translate via the common draft when moving between two different
// revisions. Inside a missing block, fall back to the next matching line.
func (p *revisionPreview) draftPosition() position {
	if p.old == nil || p.row == 0 {
		return p.row
	}
	row := int(p.row)
	if !p.split {
		row = p.leftRows.view(p.gaps(false).source(row))
	}
	return position(p.rightRows.source(row)) + (p.row - position(int(p.row)))
}

func (p *revisionPreview) install(r revisionResult) {
	p.picked = nil
	first := p.old == nil
	pos := p.draftPosition()
	p.old, p.hunks, p.open = r.old, r.hunks, nil
	p.old.languageOverride = p.draft.languageOverride
	p.comparedLines = p.draft.root.lines()
	p.align(p.revisionAlignment != nil && p.stacked)
	if first {
		line := p.leftRows.source(p.rightRows.view(p.caret))
		p.old.set(point(p.old.root.start(line)))
	}
	p.showDraft(pos)
}

func (p *revisionPreview) align(stacked bool) {
	rows := revisionAlignment{stacked: stacked}
	extra := 0
	for i := range p.hunks {
		h := &p.hunks[i]
		row := h.old + extra // keep Git offsets in source coordinates
		left, right, at := h.added-h.removed, h.removed-h.added, h.added
		if stacked {
			left, right, at = h.added, h.removed, 0
		}
		if left > 0 {
			rows.leftRows = append(rows.leftRows, lineGap{h.old + h.removed, row + h.removed, left})
			extra += left
		}
		if right > 0 {
			rows.rightRows = append(rows.rightRows, lineGap{h.line + at, row + at, right})
		}
	}
	if p.revisionAlignment == nil || p.stacked != stacked || !slices.Equal(p.leftRows, rows.leftRows) || !slices.Equal(p.rightRows, rows.rightRows) {
		p.revisionAlignment = &rows
	}
}

// Scroll to a line of the draft, keeping the fraction of a row.
func (p *revisionPreview) showDraft(pos position) {
	if pos == 0 {
		p.row = 0
		return
	}
	row := p.rightRows.view(int(pos))
	if !p.split {
		row = p.leftRows.source(row)
	}
	p.row = position(row) + (pos - position(int(pos)))
}

func (p *revisionPreview) toggleSplit() {
	row := int(p.row)
	if p.split {
		row = p.leftRows.source(row)
	} else {
		row = p.leftRows.view(p.gaps(false).source(row))
	}
	if p.row != 0 {
		p.row = position(row)
	}
	p.open = nil
	p.split = !p.split
	p.right = false
}

func (p *revisionPreview) changeRow(h *gitHunk) int {
	if p.split {
		if h.removed == 0 {
			return p.rightRows.view(h.line)
		}
		return p.leftRows.view(h.old)
	}
	if h == p.open {
		return h.old
	}
	return p.gaps(false).view(h.old)
}

func (p *revisionPreview) changeHeight(h *gitHunk) int {
	if p.stacked {
		return h.removed + h.added
	}
	return max(h.removed, h.added)
}

func (p *revisionPreview) hunkAt(row int) *gitHunk {
	// Keep marks steady while typing until the line layout changes.
	if p.comparedLines != p.draft.root.lines() {
		return nil
	}
	if h := p.open; h != nil && row >= h.old && row <= h.old+h.removed+h.added {
		return h
	}
	i := sort.Search(len(p.hunks), func(i int) bool { return p.changeRow(&p.hunks[i]) > row }) - 1
	if i < 0 {
		return nil
	}
	h := &p.hunks[i]
	height := max(1, h.removed)
	if p.split {
		height = p.changeHeight(h)
	}
	if row < p.changeRow(h)+height {
		return h
	}
	return nil
}

func (a *app) stepRevision(reverse bool) {
	p := a.revision
	if p.busy() || len(p.hunks) == 0 || p.draft.root != p.snapshot {
		a.message("No differences available")
		return
	}
	d := a.doc()
	line := d.root.prefix(d.main().Head).lines
	if p.open != nil {
		line = p.open.old
	}
	at := sort.Search(len(p.hunks), func(i int) bool {
		start := p.hunks[i].old
		if p.right {
			start = p.hunks[i].line
		}
		return start > line || reverse && start == line
	})
	if reverse {
		at--
	}
	h := &p.hunks[(at+len(p.hunks))%len(p.hunks)]
	if !p.split {
		p.open = h
	} else if p.stacked {
		p.right = h.added > 0 || !p.draft.readOnly
		d = a.doc()
	} else if p.draft.readOnly && (h.removed == 0 || h.added == 0) {
		p.right = h.removed == 0
		d = a.doc()
	}
	target := h.old
	if p.right {
		target = h.line
	}
	d.set(point(d.root.start(target)))
	a.focus = "code"
	s := a.editorList()
	row := a.visualRow(p.changeRow(h))
	if p.split && a.handlers == &wrappedEditor {
		// The first source line may fill the rest of the viewport.
		a.scrollTo(s, float64((row-2)*s.stride))
	} else {
		a.revealRow(s, row, 2)
	}
	a.paint = true
}

func (a *app) plainSourceLine(row int) int {
	if p := a.revision; p != nil {
		return p.gaps(p.right).source(row)
	}
	if a.changes.open == nil {
		if d := a.doc(); d != nil && d.folds != nil {
			return d.folds.source(row)
		}
	}
	return a.changes.open.sourceLine(row)
}
func (a *app) plainViewRow(line int) int {
	if p := a.revision; p != nil {
		return p.gaps(p.right).view(line)
	}
	if a.changes.open == nil {
		if d := a.doc(); d != nil && d.folds != nil {
			return d.folds.view(line)
		}
	}
	return a.changes.open.viewRow(line)
}
