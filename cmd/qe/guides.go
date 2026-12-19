package main

import "bytes"

const (
	guidePrefix = 128
	guideLevels = 32
	guideGap    = 8
	guideReach  = 512
)

// Count full indentation units on the same fixed grid as codeText.
// Ignore partial alignment spaces and bound work on long whitespace runs.
func indentDepth(b []byte, size int) int {
	cols := 0
	for _, c := range b[:min(len(b), guidePrefix)] {
		switch c {
		case ' ':
			cols++
		case '\t':
			cols += size
		default:
			return cols / size
		}
		if cols >= guideLevels*size {
			return guideLevels
		}
	}
	return cols / size
}

// One pass over the rows already being painted. Only the first empty row
// in a gap needs a lookup. Keep this local to a frame so edits and changes
// to tab width take effect immediately.
type guideRun struct {
	depth     int
	seen, gap bool
}

func (t *tree) lineIndent(left, from, size int, b []byte) int {
	if len(b) == 0 {
		return 0 // entirely offscreen
	}
	if from != left {
		// Horizontal scrolling can put the start outside the text slice.
		b = t.read(left, min(from+len(b), left+guidePrefix))
	}
	return indentDepth(b, size)
}

func (g *guideRun) levels(t *tree, left, from, size int, b []byte) int {
	if len(b) != 0 || from != left {
		g.depth = t.lineIndent(left, from, size, b)
		g.seen, g.gap = true, false
	} else if !g.gap {
		g.depth = g.bridge(t, left, size)
		g.gap = true
	}
	return g.depth
}

// Keep only the levels shared by both sides of a short gap. Never request
// the start or end of an offscreen line, which could be megabytes away.
func (g guideRun) bridge(t *tree, left, size int) int {
	remaining := guideGap
	if !g.seen {
		// The viewport starts inside a gap. Stop if the previous line's
		// indentation lies outside the window instead of guessing its depth.
		b := t.read(left-guideReach, left)
		for len(b) > 0 && remaining > 0 {
			b = b[:len(b)-1] // LF
			start := bytes.LastIndexByte(b, '\n') + 1
			if start == 0 && left > guideReach {
				return 0
			}
			if start < len(b) && b[start] != '\r' {
				g.depth = indentDepth(b[start:], size)
				break
			}
			b = b[:start]
			remaining--
		}
	}
	if g.depth == 0 {
		return 0
	}
	// Each empty row consumes at most two bytes, including CRLF.
	b := t.read(left, left+2*remaining+guidePrefix)
	for ; remaining > 0 && len(b) > 0; remaining-- {
		if b[0] == '\r' {
			b = b[1:]
		}
		if len(b) == 0 || b[0] != '\n' {
			break
		}
		b = b[1:]
	}
	return min(g.depth, indentDepth(b, size))
}

func (p *painter) drawGuides(x, y, size, depth int) {
	if depth == 0 {
		return
	}
	// Snap the same way as the glyphs, with one physical pixel of width
	// even on fractional-DPI displays.
	top, bottom := p.drawY(y), p.drawY(y+p.lh)
	step := size * p.cw
	first := max(0, (p.clip.x-x)/step)
	for i := first; i < depth && x+i*step < p.clip.x+p.clip.w; i++ {
		p.emit(p.drawX(x+i*step), top, 1, bottom-top, -1, 0, p.muted.opacity(74))
	}
}
