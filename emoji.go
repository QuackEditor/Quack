package main

import (
	"bytes"
	"sort"
	"unicode/utf8"
)

// One entry per rune in an emoji. Store the running count of emoji starts.
// The other entries are continuations that don't count as characters.
type emojiRune struct{ at, starts uint16 }
type emojiColumns []emojiRune

func (e emojiColumns) before(n int) textWidth {
	if len(e) == 0 {
		return textWidth{}
	}
	i := sort.Search(len(e), func(i int) bool { return int(e[i].at) >= n })
	if i == 0 {
		return textWidth{}
	}
	starts := int(e[i-1].starts)
	return textWidth{chars: starts - i, wide: starts}
}

func mayHaveEmoji(b []byte) bool {
	return bytes.IndexByte(b, 0xf0) >= 0 || bytes.IndexByte(b, 0xe2) >= 0 || bytes.IndexByte(b, 0xef) >= 0
}

// b includes a short lookahead. carry covers the rest of a cluster from
// the previous page, even if the page split is inside a UTF-8 rune.
func indexEmoji(b []byte, limit, carry int) (emojiColumns, int) {
	if carry == 0 && !mayHaveEmoji(b) {
		return nil, 0
	}
	var cols emojiColumns
	var starts uint16
	for i := 0; i < limit; i++ {
		if !utf8.RuneStart(b[i]) {
			continue
		}
		if i >= carry {
			n := emojiLen(b[i:])
			if n == 0 {
				continue
			}
			starts++
			carry = i + n
		}
		cols = append(cols, emojiRune{uint16(i), starts})
	}
	return cols, max(0, carry-limit)
}

// A variation selector, modifier or joined character adds no cell after
// the first rune. Use the same boundaries for mouse and keyboard editing.
func (t *tree) insideCharacter(i int) bool {
	c := t.at(i)
	return c >= utf8.RuneSelf && (!utf8.RuneStart(c) || t.prefix(i+1).chars == t.prefix(i).chars)
}

// An IME can send a sequence in several events. Reindex just the adjacent
// characters when an edit joins or splits an emoji across piece boundaries.
func (t *tree) emojiEdit(a, b int, add string) (int, int, string) {
	left, right := t.at(a-1), t.at(b)
	first, last := right, left
	if len(add) > 0 {
		first, last = add[0], add[len(add)-1]
	}
	if t.insideCharacter(a) || first >= 128 && (left >= 128 || left == '#' || left == '*' || digit(left)) {
		start := t.prev(a)
		add = string(t.read(start, a)) + add
		a = start
	}
	if t.insideCharacter(b) || right >= 128 && (last >= 128 || last == '#' || last == '*' || digit(last)) {
		end := t.next(b)
		add += string(t.read(b, end))
		b = end
	}
	return a, b, add
}
