package main

import "bytes"

// A scrolling frame usually changes only the baseline of visible glyphs.
// Cache the exact lexer input and output, without pinning a document, its
// history or a source page. Selections, carets and guides stay live.
type rowKey struct {
	state                 syntax
	palette               *palette
	x, x0, right          int
	shift                 scrollShift
	scale                 scale
	tab                   uint8 // bounded by maxTabSize, packs with the flags
	start, ligatures, rtl bool
	colors                *semanticLine
}

type glyphRow struct {
	key                   rowKey
	text                  []byte
	next                  syntax
	list                  []quad
	baseline, top, bottom int
}

func (a *app) drawCodeRow(line int, b []byte, x, x0, baseline, size int, state syntax, offset int, colors *semanticLine, rtl hebrewRuns) syntax {
	if len(b) == 0 || len(b) > syntaxLineLimit || colors != nil && offset != 0 {
		return a.styledCodeText(b, x, x0, baseline, size, state, offset == 0, offset, colors, rtl)
	}
	if a.rows == nil {
		a.rows = make([]glyphRow, 128)
	}
	row := &a.rows[line%len(a.rows)]
	key := rowKey{
		state, a.palette, x, x0, a.clip.x + a.clip.w, a.shiftX, a.scale,
		uint8(size), offset == 0, a.prefs.FontLigatures, len(rtl) > 0, colors,
	}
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
	next := a.styledCodeText(b, x, x0, baseline, size, state, offset == 0, offset, colors, rtl)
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
