package main

import (
	tb "github.com/QuackEditor/Quack/internal/termbridge"
	"slices"
	"time"
	"unicode/utf8"
)

func (a *app) termScroll(p *termPane) scrollList {
	h := max(1, p.rows) * a.lh
	return scrollList{pos: &p.row, header: p.area.y + max(0, (p.area.h-h)/2), height: h, stride: a.lh, count: p.history + p.rows, motion: &a.sideMotion}
}
func (a *app) terminalBar() box {
	b := a.problemsHeader()
	b.y += b.h
	return b
}
func (a *app) termTool(i int) box {
	b := a.terminalBar()
	return box{b.x + b.w - (i+1)*b.h, b.y, b.h, b.h}
}
func (a *app) drawTerminals(b box, pad int) {
	a.shiftY = scrollShift{}
	a.full()
	bar := a.terminalBar()
	a.clip = b
	a.fillBox(bar, a.top)
	t := a.term
	x := bar.x
	const closeWidth = 22
	space := max(0, bar.w-3*bar.h)
	visible := min(len(t.tabs), max(1, space/80))
	current := slices.Index(t.tabs, t.current)
	t.first = clamp(t.first, max(0, current-visible+1), min(current, len(t.tabs)-visible))
	maxWidth := min(172, space/visible)
	for i, tab := range t.tabs {
		if i < t.first || i >= t.first+visible {
			tab.header, tab.close = box{}, box{}
			continue
		}
		label := tab.active.label
		if title := tab.active.frame.Title; title != "" {
			label += " · " + title
		}
		label = a.fitName(&a.small, label, maxWidth-2*pad-closeWidth)
		w := min(maxWidth, a.width(&a.small, label)+2*pad+closeWidth)
		tab.header = box{x, bar.y, w, bar.h}
		a.clip = tab.header
		body := tab.header
		body.w = max(0, w-closeWidth)
		a.toolTab(body, -1, label, tab == t.current)
		tab.close = box{x + body.w - max(0, pad-4), bar.y + (bar.h-closeWidth)/2, closeWidth, closeWidth}
		a.inlineIcon(tab.close, iconTabClose, a.overTool(tab.close), false)
		x += w
	}
	a.clip = b
	for i, id := range []symbol{iconTrash, iconPanelRight, iconPlus} {
		r := a.termTool(i)
		a.toolIcon(r, id, a.overTool(r), false)
	}
	a.topLine(b.x, bar.y+bar.h, b.w, a.border)
	panes := t.current.panes
	top := bar.y + bar.h + 1
	for i, p := range panes {
		x := b.x + i*b.w/len(panes)
		r := box{x, top, b.x + (i+1)*b.w/len(panes) - x, b.y + b.h - top}
		if r.h <= 0 {
			continue
		}
		a.termLayout(p, r)
		a.clip = r
		a.fillBox(r, a.bg)
		if i > 0 {
			a.fill(x, top, 1, r.h, a.border)
		}
		if len(panes) > 1 && p == t.current.active {
			a.topLine(x, top, r.w, a.blue)
		}
		a.drawTerminalPane(p)
	}
	a.full()
}
func (a *app) drawTerminalPane(p *termPane) {
	b, f := p.area, p.frame
	if p.failure != "" {
		a.note(b.x+8, b.y+18, p.failure+" · use + for a new terminal", a.dim)
		return
	}
	s := a.termScroll(p)
	if f.Serial == p.serial {
		s.bound()
	}
	// Keep the cached viewport visible while a distant scroll is in flight.
	if base := f.History - f.Offset; int(p.row) < base-tb.Overscan || int(p.row) > base+tb.Overscan {
		display := position(base)
		s.pos = &display
	}
	a.clip = box{b.x, max(b.y, s.top()), b.w - scrollW, min(b.h, s.height)}
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	x0 := b.x + 7
	focused := a.terminalInput() == p && a.caretFocused()
	t := a.term
	if focused && f.Blink && !f.Hidden && f.Offset == 0 && t.blink.IsZero() {
		t.blink = time.Now().Add(550 * time.Millisecond)
	}
	base := f.History - f.Offset
	lo, hi := p.selection()
	for i, line := range p.lines {
		row := base + i - tb.Overscan
		y := origin + row*a.lh
		if y+a.lh <= s.top() || y >= s.top()+s.height {
			continue
		}
		left, right := 0, 0
		if row >= lo.y && row <= hi.y && lo != hi {
			right = p.cols
			if row == lo.y {
				left = lo.x
			}
			if row == hi.y {
				right = hi.x
			}
		}
		for _, r := range line {
			fg, bg := a.fg, a.bg
			if r.FG != 0 {
				fg = a.termColor(r.FG)
			}
			if r.BG != 0 {
				bg = a.termColor(r.BG)
			}
			if r.Attr&tb.Reverse != 0 {
				fg, bg = bg, fg
			}
			x, w := x0+r.X*a.cw, r.Width*a.cw
			if bg != a.bg {
				a.fill(x, y, w, a.lh, bg)
			}
			if l, h := max(left, r.X), min(right, r.X+r.Width); h > l {
				a.fill(x0+l*a.cw, y, (h-l)*a.cw, a.lh, a.selection)
			}
			if r.Attr&tb.Conceal != 0 {
				continue
			}
			if r.Attr&tb.Faint != 0 {
				fg = fg.opacity(150)
			}
			if r.Attr&(tb.Blink|tb.RapidBlink) != 0 {
				if t.blink.IsZero() {
					t.blink = time.Now().Add(550 * time.Millisecond)
				}
				if t.dark {
					continue
				}
			}
			baseline := y + a.codeBaseline(a.Font)
			if r.Link != "" || r.Underline {
				a.fill(x, baseline+2, w, 1, fg)
			}
			if r.Attr&tb.Strike != 0 {
				a.fill(x, y+a.lh/2, w, 1, fg)
			}
			font := &a.code
			if r.Attr&tb.Italic != 0 {
				if a.outputItalic.Face == nil {
					a.outputItalic = face{a.code.Face, make(map[rune]glyph)}
				}
				font = &a.outputItalic
			}
			if len(r.Text) > 0 && (len(r.Text) != r.Width || r.Text[0] >= utf8.RuneSelf) {
				if !a.drawShaped([]byte(r.Text), shapeCluster, r.Width, x, baseline, fg) {
					a.label(font, x, baseline, r.Text, fg)
				}
				continue
			}
			for j, ch := range r.Text {
				if ch == ' ' {
					continue
				}
				a.char(font, ch, x+j*a.cw, baseline, fg)
				if r.Attr&tb.Bold != 0 {
					a.char(font, ch, x+j*a.cw+1, baseline, fg.opacity(145))
				}
			}
		}
	}
	if !f.Hidden && f.Rows > 0 && (!focused || !f.Blink || !t.dark) {
		x, y := x0+f.X*a.cw, origin+(f.History+f.Y)*a.lh
		switch {
		case !focused:
			a.fill(x, y+a.lh-2, a.cw, 1, a.dim)
		case f.Shape == 1:
			a.fill(x, y+a.lh-2, a.cw, 2, a.fg)
		case f.Shape == 2:
			a.fill(x, y, 2, a.lh, a.fg)
		default:
			a.fill(x, y, a.cw, a.lh, a.fg.opacity(115))
		}
	}
	a.shiftY = scrollShift{}
	a.clip = b
	if s.limit() > 0 {
		a.drawScrollbar(s, b.x+b.w, a.drag == "problemScroll" || b.has(a.mx, a.my) && a.mx >= b.x+b.w-scrollW)
	}
}

func (a *app) termColor(c uint32) ink {
	if c >= tb.Palette {
		i := int(c - tb.Palette)
		if i >= 16 {
			return a.outputColor(i + 1)
		}
		// Resolve ANSI colors at paint time so a theme preview also updates history.
		base := [8]ink{a.bg, a.red, a.green, a.gold, a.blue, a.purple, a.teal, a.fg}[i%8]
		if i == 8 {
			return a.dim
		}
		if i >= 9 {
			return base.mix(a.fg, 64)
		}
		return base
	}
	return ink(c - 1)
}
