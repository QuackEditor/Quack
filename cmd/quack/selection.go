package main

// Half-open display columns. A selected line break occupies one cell,
// including on empty lines and for CRLF.
type selectionSpan struct{ left, right int }

func (s selectionSpan) shifted(cells int) selectionSpan {
	if s.left == s.right {
		return selectionSpan{}
	}
	return selectionSpan{s.left + cells, s.right + cells}
}

func (t *tree) selectedCells(c cursor, start, end, size int) selectionSpan {
	if c.hi() <= start || c.lo() > end || c.empty() {
		return selectionSpan{}
	}
	base := t.prefix(start).cells(size)
	left := 0
	if c.lo() > start {
		left = t.prefix(c.lo()).cells(size) - base
	}
	right := t.prefix(min(c.hi(), end)).cells(size) - base
	if c.hi() > end {
		right++
	}
	return selectionSpan{left, right}
}

// Keep one row of lookahead while painting a multiline selection. Even
// when scrolling into its middle we only need the two neighboring rows.
type selectionRun struct {
	c             cursor
	line          int
	current, next selectionSpan
}

func (r *selectionRun) spans(t *tree, h *gitHunk, c cursor, line, start, end, size int) (above, current, below selectionSpan) {
	if r.c == c && r.line+1 == line {
		above, current = r.current, r.next
	} else {
		current = t.selectedCells(c, start, end, size)
		if c.lo() < start {
			above = t.selectedCells(c, t.start(line-1), t.end(line-1), size)
		}
	}
	if c.hi() > end && line+1 < t.lines() {
		below = t.selectedCells(c, t.start(line+1), t.end(line+1), size)
	}
	*r = selectionRun{c, line, current, below}
	// The inline diff inserts unselectable rows before h.line.
	if h != nil {
		if line == h.line {
			above = selectionSpan{}
		}
		if line+1 == h.line {
			below = selectionSpan{}
		}
	}
	return
}

func (s wrapSegment) selection(c cursor) selectionSpan {
	if !s.valid || s.virtual {
		return selectionSpan{}
	}
	// Only a real line break contributes an extra selected cell.
	if s.to < s.end {
		c.Anchor = min(c.Anchor, s.to)
		c.Head = min(c.Head, s.to)
	}
	return s.t.selectedCells(c, s.from, s.to, s.size).shifted(s.indent)
}

// Cache spans in pane columns, since each visual row can have a different
// indent. Return them relative to the current segment's text origin.
func (r *selectionRun) wrappedSpans(w *wrapLayout, side, row int, s wrapSegment, c cursor) (above, current, below selectionSpan) {
	if r.c == c && r.line+1 == row {
		above, current = r.current, r.next
	} else {
		current = s.selection(c)
		if c.lo() < s.from {
			above = w.segment(row-1, side).selection(c)
		}
	}
	if c.hi() > s.to {
		below = w.segment(row+1, side).selection(c)
	}
	*r = selectionRun{c, row, current, below}
	return above.shifted(-s.indent), current.shifted(-s.indent), below.shifted(-s.indent)
}

func (p *painter) selectionRadius() int {
	// Two opposite curves must fit in a one-cell step, even at fractional DPI.
	return int(float64(p.scale) * min(float64(p.cw)/2, float64(p.lh)*0.18))
}

func (p *painter) drawSelection(x, y int, above, span, below selectionSpan) {
	if span.right <= span.left {
		return
	}
	b := p.drawRect(box{x + span.left*p.cw, y, (span.right - span.left) * p.cw, p.lh})
	r := p.selectionRadius()
	if r < 1 || above == span && below == span {
		p.emit(b.x, b.y, b.w, b.h, -1, 0, p.selection)
		return
	}
	if p.selectionMask.w != 4*r {
		p.selectionMask = p.cacheMask(diskMask(r, true))
	}
	m := p.selectionMask
	p.emit(b.x, b.y+r, b.w, b.h-2*r, -1, 0, p.selection)
	for i, neighbor := range [2]selectionSpan{above, below} {
		top := b.y + i*(b.h-r)
		v := m.y + i*r
		left, right := b.x, b.x+b.w
		joined := neighbor.right > span.left && neighbor.left < span.right
		// Exposed corners use the disk. On the shorter row extend the
		// edge with the opposite quadrant of its inverse.
		if !joined || neighbor.left > span.left {
			p.emit(left, top, r, r, m.x, v, p.selection)
			left += r
		} else if neighbor.left < span.left {
			p.emit(left-r, top, r, r, m.x+3*r, v, p.selection)
		}
		if !joined || neighbor.right < span.right {
			right -= r
			p.emit(right, top, r, r, m.x+r, v, p.selection)
		} else if neighbor.right > span.right {
			p.emit(right, top, r, r, m.x+2*r, v, p.selection)
		}
		p.emit(left, top, right-left, r, -1, 0, p.selection)
	}
}
