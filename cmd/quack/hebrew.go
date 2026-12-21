package main

import (
	"bytes"
	"unicode"
	"unicode/utf8"
)

// Keep the code grid and the lexer in source order. Only Hebrew phrases
// change direction, including spaces between words. Numbers and code
// punctuation stay in their own columns. Combining marks move with the base.
type hebrewRuns []selectionSpan

// Bound layout work on very long lines. The viewport of a giant line
// must never trigger a read of the entire line.
const maxDirectionalLine = 16 << 10

func hebrewLayout(b []byte, size int) hebrewRuns {
	// Hebrew letters start with D7, presentation forms with EF.
	if len(b) > maxDirectionalLine || bytes.IndexByte(b, 0xd7) < 0 && bytes.IndexByte(b, 0xef) < 0 {
		return nil
	}
	var runs hebrewRuns
	start, col := -1, 0
	for len(b) > 0 {
		r, _ := utf8.DecodeRune(b)
		n, width, _ := displayUnit(b)
		switch {
		case unicode.Is(unicode.Hebrew, r):
			if start < 0 {
				start = col
				runs = append(runs, selectionSpan{left: col})
			}
			runs[len(runs)-1].right = col + width
		case r != ' ':
			start = -1
		}
		if r == '\t' {
			width = size
		}
		col += width
		b = b[n:]
	}
	return runs
}

func (t *tree) lineDirections(line, size int) hebrewRuns {
	if t == nil || !t.widths.mayHaveUnicode {
		return nil
	}
	start, end := t.start(line), t.end(line)
	if end-start > maxDirectionalLine {
		return nil
	}
	return hebrewLayout(t.read(start, end), size)
}

// Reflection is its own inverse. A caret lies on a cell edge, whereas
// a glyph or a word hit occupies the cell immediately to its right.
func (runs hebrewRuns) edge(col int) int {
	for _, r := range runs {
		if col < r.left {
			break
		}
		if col <= r.right {
			return r.left + r.right - col
		}
	}
	return col
}

func (runs hebrewRuns) cell(col int) int {
	for _, r := range runs {
		if col < r.left {
			break
		}
		if col < r.right {
			return r.left + r.right - 1 - col
		}
	}
	return col
}

// A contiguous selection or match can have separate painted parts when
// only one endpoint falls inside a right-to-left phrase.
func (runs hebrewRuns) spans(s selectionSpan, draw func(selectionSpan)) {
	for _, r := range runs {
		if r.left >= s.right {
			break
		}
		if r.right <= s.left || s.left <= r.left && r.right <= s.right {
			continue
		}
		if s.left < r.left {
			draw(selectionSpan{s.left, r.left})
		}
		draw(selectionSpan{r.left + r.right - min(s.right, r.right), r.left + r.right - max(s.left, r.left)})
		s.left = r.right
	}
	if s.left < s.right {
		draw(s)
	}
}
