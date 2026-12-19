package main

import "bytes"

// A scrolling frame usually changes only the baseline of visible glyphs.
// Cache the exact lexer input and output, without pinning a document, its
// history or a source page. Selections, carets and guides stay live.
type rowKey struct {
	state             syntax
	palette           *palette
	x, x0, right, tab int
	shift             scrollShift
	scale             scale
	start, ligatures  bool
}

type glyphRow struct {
	key                   rowKey
	text                  []byte
	next                  syntax
	list                  []quad
	baseline, top, bottom int
}

func (a *app) drawCodeRow(line int, b []byte, x, x0, baseline, size int, state syntax, start bool) syntax {
	if len(b) == 0 || len(b) > syntaxLineLimit {
		return a.codeText(b, x, x0, baseline, size, state, start)
	}
	if a.rows == nil {
		a.rows = make([]glyphRow, 128)
	}
	row := &a.rows[line%len(a.rows)]
	key := rowKey{state, a.palette, x, x0, a.clip.x + a.clip.w, size, a.shiftX, a.scale, start, a.prefs.FontLigatures}
	y := a.drawY(baseline)
	if row.key == key && bytes.Equal(row.text, b) {
		clip := a.pixelClip()
		dy := y - row.baseline
		if row.top+dy >= clip.y && row.bottom+dy <= clip.y+clip.h {
			i := len(a.list)
			a.list = append(a.list, row.list...)
			if dy != 0 {
				for ; i < len(a.list); i++ {
					a.list[i].y = uint16(int(a.list[i].y) + dy)
				}
			}
			return row.next
		}
	}
	// A glyph at a viewport edge may have been cropped. Never reuse
	// those partial glyphs, or a batch that was flushed mid-row.
	i := len(a.list)
	a.clippedY = false
	next := a.codeText(b, x, x0, baseline, size, state, start)
	if !a.clippedY && !a.splitFrame {
		row.key, row.next, row.baseline = key, next, y
		row.text = append(row.text[:0], b...)
		row.list = append(row.list[:0], a.list[i:]...)
		row.top, row.bottom = y, y
		for _, q := range row.list {
			row.top = min(row.top, int(q.y))
			row.bottom = max(row.bottom, int(q.y)+int(q.h))
		}
	}
	return next
}
