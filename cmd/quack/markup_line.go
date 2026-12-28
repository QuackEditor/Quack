package main

import "bytes"

// SVG paths can occupy thousands of columns in one quoted attribute.
// Remember the state for the whole interval between its quotes, and the
// state at the next newline independently of where the viewport cuts it.
type markupLine struct {
	line        int
	start, next syntax
	lo, hi      int
	value       syntax
}

func (c *syntaxCache) markupAt(line, left, end, from int, start syntax) *markupLine {
	if c.markup == nil {
		c.markup = new([syntaxRows]*markupLine)
	}
	slot := &c.markup[line%syntaxRows]
	if *slot == nil {
		*slot = new(markupLine)
	}
	m := *slot
	if m.line != line || m.start != start {
		*m = markupLine{line: line, start: start, next: start, lo: left, hi: left, value: start}
		m.next.skipMarkup(c.root, left, end)
	}
	if from < m.lo || from > m.hi {
		m.lo, m.hi, m.value = from, from, start
		m.value.skipMarkup(c.root, left, from)
		if quote := m.value.quote; quote != 0 {
			m.lo, m.hi = max(left, from-syntaxLookback), min(end, from+syntaxLookback)
			m.lo += bytes.LastIndexByte(c.root.read(m.lo, from), quote) + 1
			if i := bytes.IndexByte(c.root.read(from, m.hi), quote); i >= 0 {
				m.hi = from + i
			}
		}
	}
	return m
}

// Bound the work on minified lines. Keep both ends of a long attribute.
func (s *syntax) skipMarkup(t *tree, from, to int) {
	if to-from > syntaxLookback {
		s.advance(t.read(from, from+syntaxLookback/2), false)
		from = to - syntaxLookback/2
	}
	s.advance(t.read(from, to), false)
}
