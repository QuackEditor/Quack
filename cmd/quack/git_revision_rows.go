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
	p.comparedLines = p.draft.root.lines()
	var rows revisionAlignment
	extra := 0
	for i := range p.hunks {
		h := &p.hunks[i]
		row := h.old + extra // keep Git offsets in source coordinates
		if h.added > h.removed {
			n := h.added - h.removed
			rows.leftRows = append(rows.leftRows, lineGap{h.old + h.removed, row + h.removed, n})
			extra += n
		} else if h.removed > h.added {
			rows.rightRows = append(rows.rightRows, lineGap{h.line + h.added, row + h.added, h.removed - h.added})
		}
	}
	if p.revisionAlignment == nil || !slices.Equal(p.leftRows, rows.leftRows) || !slices.Equal(p.rightRows, rows.rightRows) {
		p.revisionAlignment = &rows
	}
	if first {
		line := p.leftRows.source(p.rightRows.view(p.caret))
		p.old.set(point(p.old.root.start(line)))
	}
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
		height = max(height, h.added)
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
	}
	target := h.old
	if p.right {
		target = h.line
	}
	d.set(point(d.root.start(target)))
	a.focus = "code"
	a.revealRow(a.editorList(), a.visualRow(p.changeRow(h)), 2)
	a.paint = true
}

func (a *app) plainSourceLine(row int) int {
	if p := a.revision; p != nil {
		return p.gaps(p.right).source(row)
	}
	return a.changes.open.sourceLine(row)
}
func (a *app) plainViewRow(line int) int {
	if p := a.revision; p != nil {
		return p.gaps(p.right).view(line)
	}
	return a.changes.open.viewRow(line)
}
