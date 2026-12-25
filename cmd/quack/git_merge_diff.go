package main

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// mergeTint says where a line of the merge view comes from.
type mergeTint uint8

const (
	mergeSame mergeTint = iota
	mergeCurrent
	mergeIncoming
	mergeEdited // in neither version
	mergeBase
	mergeMarker
)

// The two versions share rows, like a side-by-side comparison. A side
// without a matching line has -1.
type mergeRow [2]int

func textTree(b []byte) *tree { return leaf(region(inserted(b), 0, len(b))) }

func textLines(b string) int { return strings.Count(b, "\n") + 1 }

// Pair the lines of both versions and return the row of each line, with one
// extra entry for the end of the text.
func alignMerge(left, right []byte) (rows []mergeRow, at [2][]int) {
	n, m := textLines(string(left)), textLines(string(right))
	g, err := compareLines(context.Background(), left, textTree(right))
	if err != nil {
		g.hunks = []gitHunk{{old: 0, removed: n, line: 0, added: m}}
	}
	x, y := 0, 0
	same := func(to int) {
		for ; x < to; x, y = x+1, y+1 {
			rows = append(rows, mergeRow{x, y})
		}
	}
	for _, h := range g.hunks {
		same(h.old)
		for i := 0; i < max(h.removed, h.added); i++ {
			row := mergeRow{-1, -1}
			if i < h.removed {
				row[0], x = x, x+1
			}
			if i < h.added {
				row[1], y = y, y+1
			}
			rows = append(rows, row)
		}
	}
	// The hunks don't count the empty line after a final newline.
	for x < n || y < m {
		row := mergeRow{-1, -1}
		if x < n {
			row[0], x = x, x+1
		}
		if y < m {
			row[1], y = y, y+1
		}
		rows = append(rows, row)
	}
	at = [2][]int{make([]int, n+1), make([]int, m+1)}
	for i, row := range rows {
		for side, line := range row {
			if line >= 0 {
				at[side][line] = i
			}
		}
	}
	at[0][n], at[1][m] = len(rows), len(rows)
	return rows, at
}

// lineMap finds the lines of one text in another.
type lineMap []gitHunk

// Return the matching line, or the closest place for one that has no match.
func (m lineMap) find(line int) (int, bool) {
	i := sort.Search(len(m), func(i int) bool { return m[i].old > line }) - 1
	if i < 0 {
		return line, true
	}
	h := m[i]
	if line < h.old+h.removed {
		return h.line + min(line-h.old, h.added), false
	}
	return line - h.old - h.removed + h.line + h.added, true
}

// What one version changed, with the changed words of each line.
type mergeChanges struct {
	lines map[int]bool
	words map[int][]textSpan // byte offsets within the line
	cuts  map[int]bool       // lines removed in front of this one
}

type textSpan struct{ from, to int }

func findMergeChanges(base, side []byte) mergeChanges {
	c := mergeChanges{lines: map[int]bool{}, words: map[int][]textSpan{}, cuts: map[int]bool{}}
	t := textTree(side)
	g, err := compareLines(context.Background(), base, t)
	if err != nil {
		return c
	}
	old := textTree(base)
	block := func(t *tree, line, n int) (int, string) {
		start, end := t.start(line), t.len()
		if line+n < t.lines() {
			end = t.start(line + n)
		}
		return start, string(t.read(start, end))
	}
	for _, h := range g.hunks {
		if h.added == 0 {
			c.cuts[h.line] = true
			continue
		}
		for i := h.line; i < h.line+h.added; i++ {
			c.lines[i] = true
		}
		if h.removed == 0 {
			continue
		}
		_, before := block(old, h.old, h.removed)
		start, after := block(t, h.line, h.added)
		for _, s := range changedWords(before, after) {
			// Split what spans several lines.
			for line := h.line; line < h.line+h.added; line++ {
				lo := t.start(line) - start
				hi := t.end(line) - start
				// New indentation isn't worth marking.
				lo += hi - lo - len(strings.TrimLeft(after[lo:hi], " \t"))
				if from, to := max(s.from, lo), min(s.to, hi); from < to {
					lo = t.start(line) - start
					c.words[line] = append(c.words[line], textSpan{from - lo, to - lo})
				}
			}
		}
	}
	return c
}

func wordTokens(s string) []string {
	var list []string
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if k := wordKind(r); k != 2 && r != '\n' {
			for n < len(s) {
				next, size := utf8.DecodeRuneInString(s[n:])
				if next == '\n' || wordKind(next) != k {
					break
				}
				n += size
			}
		}
		list = append(list, s[:n])
		s = s[n:]
	}
	return list
}

const maxWordTable = 1 << 18

// Find the words of next that old doesn't have. Return nothing for texts
// that have little in common, where the whole line is the change.
func changedWords(old, next string) []textSpan {
	a, b := wordTokens(old), wordTokens(next)
	head := 0
	for head < min(len(a), len(b)) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < min(len(a), len(b))-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	x, y := a[head:len(a)-tail], b[head:len(b)-tail]
	if (len(x)+1)*(len(y)+1) > maxWordTable {
		return nil
	}
	// Longest common subsequence, read back from the front.
	width := len(y) + 1
	table := make([]uint16, (len(x)+1)*width)
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				table[i*width+j] = table[(i+1)*width+j+1] + 1
			} else {
				table[i*width+j] = max(table[(i+1)*width+j], table[i*width+j+1])
			}
		}
	}
	shared, total := 0, 0
	size := func(s string, same bool) {
		if r, _ := utf8.DecodeRuneInString(s); !unicode.IsSpace(r) {
			total += len(s)
			if same {
				shared += len(s)
			}
		}
	}
	at := 0
	for _, s := range b[:head] {
		size(s, true)
		at += len(s)
	}
	var spans []textSpan
	add := func(s string) {
		if n := len(spans); n > 0 && strings.TrimSpace(next[spans[n-1].to:at]) == "" && !strings.Contains(next[spans[n-1].to:at], "\n") {
			spans[n-1].to = at + len(s)
		} else {
			spans = append(spans, textSpan{at, at + len(s)})
		}
	}
	for i, j := 0, 0; j < len(y); {
		same := false
		switch {
		case i < len(x) && x[i] == y[j]:
			same = true
			i++
		case i < len(x) && table[(i+1)*width+j] >= table[i*width+j+1]:
			i++
			continue
		default:
			add(y[j])
		}
		size(y[j], same)
		at += len(y[j])
		j++
	}
	for _, s := range b[len(b)-tail:] {
		size(s, true)
	}
	if shared*4 < total {
		return nil
	}
	return spans
}

// A place in the result next to the same place in the two versions. Between
// two anchors both views advance at their own pace.
type mergeAnchor struct{ line, row int }

func followAnchors(list []mergeAnchor, at float64, back bool) float64 {
	from := func(i int) float64 {
		if back {
			return float64(list[i].row)
		}
		return float64(list[i].line)
	}
	to := func(i int) float64 {
		if back {
			return float64(list[i].line)
		}
		return float64(list[i].row)
	}
	i := sort.Search(len(list), func(i int) bool { return from(i) > at })
	if i == 0 {
		return 0
	}
	if i == len(list) {
		return to(i - 1)
	}
	return to(i-1) + (at-from(i-1))/(from(i)-from(i-1))*(to(i)-to(i-1))
}
