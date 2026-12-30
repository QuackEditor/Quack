package main

import (
	"sort"

	te "github.com/ricochet1k/termemu"
	"github.com/rivo/uniseg"
)

// The scroll thumb needs a total row count, but asking termemu to rewrap
// every styled line allocates all of history on every resize. Cache cell
// lengths instead. Only wide text can break before the final column.
type logicalLine struct {
	id                        te.ScrollID
	cells, stored, start, end int
	wide                      *wideLine
}
type wideLine struct {
	// One bit per cell that cannot begin a row (the second half of a glyph).
	continuation []uint64
	breaks       []int
}
type historyIndex struct {
	lines  []logicalLine
	width  int
	next   te.ScrollID
	anchor te.ScrollID
	cell   int
}

func (h *historyIndex) len() int {
	if len(h.lines) == 0 {
		return 0
	}
	return h.lines[len(h.lines)-1].end - h.lines[0].start
}
func (h *historyIndex) locate(row int) (*logicalLine, int) {
	row += h.lines[0].start
	i := sort.Search(len(h.lines), func(i int) bool { return h.lines[i].end > row })
	l := &h.lines[i]
	return l, row - l.start
}
func (h *historyIndex) setOffset(offset int) {
	h.anchor, h.cell = 0, 0
	if offset <= 0 || h.len() == 0 {
		return
	}
	l, i := h.locate(max(0, h.len()-offset))
	h.anchor, h.cell = l.id, i*h.width
	if l.wide != nil && len(l.wide.breaks) > 0 {
		h.cell = l.wide.breaks[i]
	}
}
func (h *historyIndex) offset() int {
	if h.anchor == 0 || len(h.lines) == 0 {
		return 0
	}
	i := sort.Search(len(h.lines), func(i int) bool { return h.lines[i].id >= h.anchor })
	if i >= len(h.lines) || h.lines[i].id != h.anchor {
		return h.len()
	}
	l := &h.lines[i]
	part := h.cell / h.width
	if l.wide != nil && len(l.wide.breaks) > 0 {
		part = max(0, sort.SearchInts(l.wide.breaks, h.cell+1)-1)
	}
	return h.lines[len(h.lines)-1].end - l.start - min(part, l.end-l.start-1)
}

// A multibyte prompt symbol may occupy just one cell. Record only
// double-width glyphs, once, as the line enters scrollback.
func (l *logicalLine) indexWide(text string, cell int) {
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		if g.Width() == 2 {
			if l.wide == nil {
				l.wide = new(wideLine)
			}
			at := cell + 1
			bits := l.wide.continuation
			for len(bits) <= at/64 {
				bits = append(bits, 0)
			}
			bits[at/64] |= 1 << uint(at%64)
			l.wide.continuation = bits
		}
		cell += g.Width()
	}
}

func (l *logicalLine) layout(width, start int) {
	l.start = start
	l.end = start + max(1, (l.cells+width-1)/width)
	if l.wide == nil {
		return
	}
	breaks := l.wide.breaks[:0]
	if l.cells > width {
		for cell := 0; cell < l.cells; {
			breaks = append(breaks, cell)
			next := cell + width
			bits := l.wide.continuation
			if next/64 < len(bits) && bits[next/64]&(1<<uint(next%64)) != 0 {
				if width == 1 {
					next++
				} else {
					next--
				}
			}
			cell = next
		}
		l.end = start + max(1, len(breaks))
	}
	l.wide.breaks = breaks
}
func (h *historyIndex) update(s te.LockedScrollback, width int) {
	first, end := s.Range()
	if first >= h.next || first == end {
		h.lines = h.lines[:0]
		h.next = first
	}
	for len(h.lines) > 0 && h.lines[0].id < first {
		h.lines = h.lines[1:]
	}
	if len(h.lines) == 0 {
		h.next = first
	}
	if width != h.width {
		// Avoid a division per scrollback line. Most lines fit in this
		// small table, including ANSI output split over many stored rows.
		var heights [512]int
		heights[0] = 1
		for i := 1; i < len(heights); i++ {
			heights[i] = 1
			if i > width {
				heights[i] += heights[i-width]
			}
		}
		start := 0
		for i := range h.lines {
			l := &h.lines[i]
			if l.wide == nil && uint(l.cells) < uint(len(heights)) {
				l.start = start
				start += heights[l.cells]
				l.end = start
			} else {
				l.layout(width, start)
				start = l.end
			}
		}
		h.width = width
	}
	pending := false
	for ; h.next < end; h.next++ {
		r, _ := s.Row(h.next)
		n := len(h.lines)
		if !r.Wrapped || n == 0 {
			start := 0
			if n > 0 {
				prev := &h.lines[n-1]
				if pending {
					prev.layout(width, prev.start)
				}
				start = prev.end
			}
			h.lines = append(h.lines, logicalLine{id: h.next, start: start})
		}
		l := &h.lines[len(h.lines)-1]
		if r.Wrapped && l.stored > 0 && startsWide(te.Line{Spans: r.Spans}) {
			if prev, ok := s.Row(h.next - 1); ok && len(prev.Spans) > 0 && prev.Spans[len(prev.Spans)-1].Text == "" && prev.Spans[len(prev.Spans)-1].Width == 1 {
				l.stored--
			}
		}
		used := 0
		last := 0
		for _, sp := range r.Spans {
			used += sp.Width
			if sp.Text != "" {
				last = used
			}
			if len(sp.Text) > sp.Width {
				l.indexWide(sp.Text, l.stored+used-sp.Width)
			}
		}
		l.cells = l.stored + last
		l.stored += r.Width
		pending = true
	}
	if pending {
		l := &h.lines[len(h.lines)-1]
		l.layout(width, l.start)
	}
}

// Rows are read in order within one locked view. Reflow a logical
// line once even if it occupies the entire viewport.
type historyReader struct {
	id   te.ScrollID
	rows []te.Row
	wide []te.Line
}

func (h *historyIndex) spans(s te.LockedScrollback, row int, reader *historyReader) []te.Span {
	l, i := h.locate(row)
	if l.stored <= h.width {
		r, _ := s.Row(l.id)
		// A widened viewport can fit several stored fragments in one row.
		if r.Width == l.stored {
			return r.Spans
		}
	}
	// termemu can return an over-wide span when a split falls inside
	// a glyph. Use the same grapheme-aware wrapper as the live grid.
	if l.wide != nil {
		if reader.id != l.id || reader.wide == nil {
			var group []te.Line
			for id := l.id; ; id++ {
				r, ok := s.Row(id)
				if !ok || (id > l.id && !r.Wrapped) {
					break
				}
				group = append(group, te.Line{Spans: r.Spans, Width: r.Width})
			}
			reader.id, reader.wide = l.id, wrapRows(group, h.width, 0)
		}
		if i >= len(reader.wide) {
			return nil
		}
		return reader.wide[i].Spans
	}
	if reader.id != l.id || reader.rows == nil {
		reader.id, reader.rows = l.id, s.LogicalLine(l.id)
	}
	group := reader.rows
	if i >= len(group) {
		return nil
	}
	return group[i].Spans
}
