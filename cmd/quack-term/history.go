package main

import (
	"sort"

	te "github.com/ricochet1k/termemu"
)

// The scroll thumb needs a total row count, but asking termemu to rewrap
// every styled line allocates all of history on every resize. Cache cell
// lengths instead. Only wide text can break before the final column.
type logicalLine struct {
	id                        te.ScrollID
	cells, stored, start, end int
	wide                      bool
	breaks                    []int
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
	if len(l.breaks) > 0 {
		h.cell = l.breaks[i]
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
	if len(l.breaks) > 0 {
		part = max(0, sort.SearchInts(l.breaks, h.cell+1)-1)
	}
	return h.lines[len(h.lines)-1].end - l.start - min(part, l.end-l.start-1)
}
func (l *logicalLine) layout(s te.LockedScrollback, width, start int) {
	l.start = start
	l.end = start + max(1, (l.cells+width-1)/width)
	l.breaks = l.breaks[:0]
	if l.wide && l.cells > width {
		cell := 0
		for _, r := range s.LogicalLine(l.id) {
			l.breaks = append(l.breaks, cell)
			cell += r.Width
		}
		l.end = start + max(1, len(l.breaks))
	}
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
		start := 0
		for i := range h.lines {
			l := &h.lines[i]
			l.layout(s, width, start)
			start = l.end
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
					prev.layout(s, width, prev.start)
				}
				start = prev.end
			}
			h.lines = append(h.lines, logicalLine{id: h.next, start: start})
		}
		l := &h.lines[len(h.lines)-1]
		used := 0
		last := 0
		for _, sp := range r.Spans {
			used += sp.Width
			if sp.Text != "" {
				last = used
			}
			if len(sp.Text) > sp.Width {
				l.wide = true
			}
		}
		l.cells = l.stored + last
		l.stored += r.Width
		pending = true
	}
	if pending {
		l := &h.lines[len(h.lines)-1]
		l.layout(s, width, l.start)
	}
}
func (h *historyIndex) spans(s te.LockedScrollback, row int) []te.Span {
	l, i := h.locate(row)
	if l.stored <= h.width {
		r, _ := s.Row(l.id)
		// A widened viewport can fit several stored fragments in one row.
		if r.Width == l.stored {
			return r.Spans
		}
	}
	group := s.LogicalLine(l.id)
	if i >= len(group) {
		return nil
	}
	return group[i].Spans
}
