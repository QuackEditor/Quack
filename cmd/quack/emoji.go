package main

import (
	"sort"
	"unicode"
	"unicode/utf8"
)

// Only wide starts, continuation runes and stray bytes need entries. Each
// wide start adds a cell and each continuation cancels one rune in the page
// counts. Those skip every UTF-8 continuation byte, so one that belongs to
// no character is added back.
type columnChange struct{ at, starts, stray uint16 }
type columnIndex []columnChange

func (e columnIndex) before(n int) textWidth {
	if len(e) == 0 {
		return textWidth{}
	}
	i := sort.Search(len(e), func(i int) bool { return int(e[i].at) >= n })
	if i == 0 {
		return textWidth{}
	}
	starts, stray := int(e[i-1].starts), int(e[i-1].stray)
	return textWidth{chars: starts + 2*stray - i, wide: starts}
}

// b includes a short lookahead. carry covers the rest of a cluster from
// the previous page, even if the page split is inside a UTF-8 rune.
func indexColumns(b []byte, limit, carry int) (columnIndex, int) {
	if carry == 0 && asciiOnly(b) {
		return nil, 0
	}
	return scanColumns(b, limit, carry)
}

func scanColumns(b []byte, limit, carry int) (columnIndex, int) {
	var cols columnIndex
	var starts, stray uint16
	for i := 0; i < limit; i++ {
		if !utf8.RuneStart(b[i]) {
			if i < carry {
				continue
			}
			stray++
			// A mark behind the byte is drawn with it. Skip the lookup
			// before ASCII and other stray bytes, which never extend it.
			if i+1 < len(b) && b[i+1] >= 0xc0 {
				n, width, _ := displayUnit(b[i:])
				carry = i + n
				if width == 2 {
					// One entry cannot add both a character and a cell.
					starts++
					cols = append(cols, columnChange{uint16(i), starts, stray})
				}
			}
		} else if i >= carry {
			if b[i] < 128 && (i+1 >= len(b) || b[i+1] < 128) {
				continue
			}
			n, width, _ := displayUnit(b[i:])
			carry = i + n
			if width == 1 {
				continue
			}
			starts++
		}
		cols = append(cols, columnChange{uint16(i), starts, stray})
	}
	return cols, max(0, carry-limit)
}

// A combining mark, variation selector or joined character adds no cell after
// the first rune. Use the same boundaries for mouse and keyboard editing.
func (t *tree) insideCharacter(i int) bool {
	c := t.at(i)
	if c < utf8.RuneSelf {
		return false
	}
	if !utf8.RuneStart(c) {
		// Decode instead of asking the index, which may not reach here yet.
		at := max(0, i-utf8.UTFMax+1)
		for b := t.read(at, i+utf8.UTFMax); at < i; {
			_, n := utf8.DecodeRune(b)
			at, b = at+n, b[n:]
		}
		if at > i {
			return true
		}
	}
	return t.prefix(i+1).chars == t.prefix(i).chars
}

// Only these characters can extend an ordinary Latin, Greek or Han base.
// Leave complex sequences, including flags and Hangul Jamo, to uniseg.
func extendsBase(r rune) bool {
	if r < 0x300 || r >= 0x370 && r < 0x483 {
		return false
	}
	if r >= 0x1f000 && r <= 0x1faff {
		return r >= 0x1f3fb && r <= 0x1f3ff
	}
	return unicode.IsMark(r) || unicode.Is(unicode.Other_Grapheme_Extend, r) || r == 0x200d || r == 0xe33 || r == 0xeb3
}

// A known ASCII subtree needs no byte lookups at either edit boundary.
// Include b itself because the following rune can extend the new text.
func (t *tree) asciiRange(a, b int) bool {
	for t != nil && t.widths.mayHaveUnicode {
		start := t.left.len()
		end := start + t.p.hi - t.p.lo
		switch {
		case b < start:
			t = t.left
		case a >= end:
			a, b, t = a-end, b-end, t.right
		default:
			return a >= start && b < end && !t.p.widths.mayHaveUnicode
		}
	}
	return true
}

// An IME can send a sequence in several events. Reindex just the adjacent
// characters when an edit joins or splits a cluster across piece boundaries.
func (t *tree) clusterEdit(a, b int, add []byte) (int, int, []byte) {
	if (len(add) == 0 || add[0] < utf8.RuneSelf) && t.asciiRange(a, b) {
		return a, b, add
	}
	right := t.at(b)
	first := right
	if len(add) > 0 {
		first = add[0]
	}
	// Avoid looking up neighboring pieces on the common ASCII path.
	if first < 128 && right < 128 && !t.insideCharacter(a) {
		return a, b, add
	}
	left := t.at(a - 1)
	last := left
	if len(add) > 0 {
		last = add[len(add)-1]
	}
	joins := func(prev byte, added []byte) bool {
		if prev >= 128 {
			return true
		}
		if prev < 32 {
			return false
		}
		var r rune
		if len(added) > 0 {
			r, _ = utf8.DecodeRune(added)
		} else {
			r, _ = utf8.DecodeRune(t.read(b, b+utf8.UTFMax))
		}
		return extendsBase(r)
	}
	if t.insideCharacter(a) || first >= 128 && joins(left, add) {
		start := t.prev(a)
		// Stray bytes on both sides can be the parts of one character.
		for i := 2; i > 0 && !utf8.RuneStart(t.at(start)); i-- {
			start = t.prev(start)
		}
		buf := make([]byte, 0, a-start+len(add))
		add = append(append(buf, t.read(start, a)...), add...)
		a = start
	}
	if t.insideCharacter(b) || right >= 128 && joins(last, nil) {
		end := t.next(b)
		for i := 2; i > 0 && !utf8.RuneStart(t.at(end)); i-- {
			end = t.next(end)
		}
		add = append(add, t.read(b, end)...)
		b = end
	}
	return a, b, add
}
