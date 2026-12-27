package main

import (
	"bytes"
	"strings"
)

// Jumps and highlights count the same nested pairs, even when a pair
// spans several file windows or edits. Only the source of the bytes differs.
type bracketScan struct {
	start, end  byte
	step, depth int
}

func newBracketScan(i int) bracketScan {
	return bracketScan{bracketPairs[i], bracketPairs[i^1], 1 - 2*(i%2), 1}
}

// Include at and up to limit-1 more bytes in the scan direction.
func (s bracketScan) window(at, size, limit int) (int, int) {
	if s.step < 0 {
		return max(0, at+1-limit), at + 1
	}
	return at, min(size, at+limit)
}

func (s *bracketScan) next(b []byte) int {
	// Without a possible match only the depth at the far end matters.
	if len(b) >= 256 && bytes.IndexByte(b, s.end) < 0 {
		s.depth += bytes.Count(b, []byte{s.start})
		return -1
	}
	i := 0
	if s.step < 0 {
		i = len(b) - 1
	}
	for ; i >= 0 && i < len(b); i += s.step {
		switch b[i] {
		case s.start:
			s.depth++
		case s.end:
			s.depth--
			if s.depth == 0 {
				return i
			}
		}
	}
	return -1
}

const (
	bracketReach = 4 << 10
	bracketSpans = 64
)

// Cache both hits and misses across repaints. A cold page is different:
// the normal row drawing may have brought it into memory by next frame.
type bracketCache struct {
	root *tree
	head int
	pair cursor // offsets of the two brackets, inclusive
}

func (a *app) highlightBrackets(d *document, active bool) cursor {
	if !active || a.focus != "code" || !a.caretFocused() || !d.main().empty() {
		return cursor{}
	}
	head := d.main().Head
	if c := d.brackets; c.root == d.root && c.head == head {
		return c.pair
	}
	pair, complete := d.root.nearbyBrackets(head)
	if complete {
		d.brackets = bracketCache{d.root, head, pair}
	}
	return pair
}

func (t *tree) nearbyBrackets(head int) (cursor, bool) {
	// Prefer the bracket under the caret, just like Jump to Matching Bracket.
	for _, at := range [2]int{head, head - 1} {
		if at < 0 || at >= t.len() {
			continue
		}
		b, i := t.residentSpan(at)
		if b == nil {
			return cursor{}, false
		}
		pair := strings.IndexByte(bracketPairs, b[i])
		if pair < 0 {
			continue
		}
		scan := newBracketScan(pair)
		pos, left := at+scan.step, bracketReach
		for n := 0; n < bracketSpans && left > 0 && pos >= 0 && pos < t.len(); n++ {
			b, i := t.residentSpan(pos)
			if b == nil {
				return cursor{}, false
			}
			lo, hi := scan.window(i, len(b), left)
			if hit := scan.next(b[lo:hi]); hit >= 0 {
				return cursor{at, pos - i + lo + hit}, true
			}
			left -= hi - lo
			pos += scan.step * (hi - lo)
		}
		break
	}
	return cursor{}, true
}

// Paint underneath the glyphs, outside the row cache. Punctuation keeps
// its logical column even beside a right-to-left run.
func (a *app) drawBrackets(pair cursor, from int, b []byte, x, y, size int) {
	for _, at := range [2]int{pair.lo(), pair.hi()} {
		if i := at - from; i >= 0 && i < len(b) {
			left := x + displayCells(b[:i], size)*a.cw
			a.fill(left, y, a.cw, a.lh, a.blue.opacity(48))
			a.fill(left, y+a.lh-2, a.cw, 2, a.blue)
			a.matchInks = append(a.matchInks, matchInk{a.drawX(left), a.drawX(left + a.cw), a.fg})
			from, b, x = at, b[i:], left
		}
	}
}
