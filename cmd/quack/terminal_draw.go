package main

import (
	"math"
	"slices"
	"time"
	"unicode/utf8"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func (a *app) termScroll(p *termPane) scrollList {
	// Position, row count and hit testing must use the same acknowledged
	// grid until the helper returns the resized frame.
	rows := p.historyRows
	if rows == 0 {
		rows = p.rows
	}
	h := max(1, rows) * a.lh
	// Show partial rows throughout scrollback. Include the spare pixels
	// in the extent so the scroll limit stays exactly at p.history.
	count := p.history + rows
	spare := p.area.h - h
	return scrollList{pos: &p.row, header: p.area.y, height: p.area.h, stride: a.lh,
		count: count, tall: count - 1, extra: spare, motion: &a.sideMotion}
}

// Anchor to the last acknowledged grid while a resize is in flight.
// The helper includes the preceding history rows in its overscan.
func (p *termPane) gridOrigin(s scrollList) int {
	origin := s.origin()
	if !p.bottomAnchored() {
		return origin
	}
	if p.atHistoryTop(s) {
		return s.top() - min(0, s.visualOffset())
	}
	return origin + s.extra
}

func (p *termPane) atHistoryTop(s scrollList) bool {
	return s.visualOffset() <= max(0, s.extra) && p.bottomAnchored()
}

func (p *termPane) bottomAnchored() bool {
	return p.history > 0 && !p.frame.Alt && !p.frame.Mouse
}

func (a *app) terminalBar() box {
	b := a.problemsHeader()
	b.y += b.h
	return b
}

// Reserve room for a label, close, new and split. If the entire dock
// gets narrower, relax the minimum without overwriting the saved ratios.
const (
	termToolMargin   = 6
	minTerminalWidth = minToolLabelWidth + 3*panelHeaderHeight + termToolMargin
)

func (t *terminalPanel) layoutSections(bar box) {
	n := len(t.sections)
	if n == 0 {
		return
	}
	minimum := min(minTerminalWidth, bar.w/n)
	left := 0
	for i, section := range t.sections {
		right := bar.w
		if i+1 < n {
			right = (i + 1) * bar.w / n
			if edge := t.sections[i+1].start; edge > 0 && edge < 1 {
				right = int(math.Round(edge * float64(bar.w)))
			}
			right = clamp(right, left+minimum, bar.w-(n-i-1)*minimum)
		}
		section.strip = box{bar.x + left, bar.y, right - left, bar.h}
		left = right
	}
}

// Keep the tab close button reachable even in a narrow split.
func termToolCount(b box) int {
	return clamp((b.w-termToolMargin-b.h-16)/max(1, b.h), 0, 2)
}
func termTool(b box, i int) box {
	if i >= termToolCount(b) {
		return box{}
	}
	return box{b.x + b.w - termToolMargin - (i+1)*b.h, b.y, b.h, b.h}
}
func (p *termPane) tabLabel() (symbol, string) {
	icon, fallback := iconMonitor, "Local"
	if len(p.start.SSH) > 0 {
		icon, fallback = iconRemote, "Remote"
	}
	if p.task != "" {
		if p.finished {
			return iconMonitor, p.task + " · " + p.taskStatus
		}
		return iconFilePlay, p.task
	}
	if p.frame.Title != "" {
		return icon, p.frame.Title
	}
	return icon, fallback
}

func termTabSpace(bar box) int {
	if n := termToolCount(bar); n > 0 {
		return bar.w - termToolMargin - n*bar.h
	}
	return bar.w
}

// Shrink long titles together. Keep the icon inset and the close square
// fixed, and scroll only when the minimum tab widths no longer fit.
func (a *app) layoutTerminalTabs(t *termSection, bar box, pad int) {
	space := termTabSpace(bar)
	minimum := min(space, minToolLabelWidth+bar.h)
	if minimum < bar.h {
		for _, tab := range t.tabs {
			tab.header, tab.close = box{}, box{}
		}
		return
	}
	total := 0
	for _, tab := range t.tabs {
		_, label := tab.tabLabel()
		tab.header.w = bar.h + max(minToolLabelWidth, toolIconSpace+a.width(&a.small, label)+2*pad)
		total += tab.header.w
	}
	limit, spare := space, 0
	if total > space {
		limit = max(minimum, space/len(t.tabs))
		for {
			left, long := space, 0
			for _, tab := range t.tabs {
				if tab.header.w <= limit {
					left -= tab.header.w
				} else {
					long++
				}
			}
			if long == 0 || left/long <= limit {
				spare = max(0, left-long*limit)
				break
			}
			limit = left / long
		}
	}
	// Once every tab is at the minimum, clip the strip instead of
	// dropping a tab and redistributing its width to the others.
	overflow := max(0, len(t.tabs)*minimum-space)
	t.offset = clamp(t.offset, 0, overflow)
	if overflow > 0 {
		active := slices.Index(t.tabs, t.active) * minimum
		t.offset = clamp(t.offset, active+minimum-space, active)
	}
	// Share unused space between labels and their close buttons so the
	// last close stays beside the toolbar as tabs disappear.
	extra := max(0, space-total)
	x := bar.x - t.offset
	for i, tab := range t.tabs {
		w := min(tab.header.w, limit)
		if spare > 0 && tab.header.w > limit {
			w++
			spare--
		}
		if extra > 0 {
			share := extra / (len(t.tabs) - i)
			w += share
			extra -= share
		}
		tab.header = box{x, bar.y, w, bar.h}
		tab.close = panelClose(tab.header)
		x += w
	}
}

func (a *app) drawTerminalLabel(body box, tab *termPane, pad int, active, over bool) {
	icon, label := tab.tabLabel()
	color := a.toolInk(over, active)
	a.toolFace(body, over, false)
	if body.w < minToolLabelWidth {
		if body.w >= 16 {
			a.iconIn(body, icon, color)
		}
		return
	}
	x := body.x + pad
	width := body.w - 2*pad - toolIconSpace
	fitted := a.fitName(&a.small, label, width)
	a.icon(icon, x+7, body.y+body.h/2, color)
	a.note(x+toolIconSpace, body.y+body.h/2+4, fitted, color)
	if fitted == label {
		width = a.width(&a.small, label)
	}
	a.underline(box{x, body.y, toolIconSpace + width, body.h}, active)
}

func (a *app) drawTerminals(b box, pad int) {
	// Keep the panel header's device-pixel anchor through both tab rows
	// and every pane. Only the bottom edge stays fixed during a drag.
	bar := a.terminalBar()
	t := a.term
	a.clip = b
	a.topLine(b.x, bar.y+bar.h, b.w, a.border)
	top := bar.y + bar.h + 1
	bottom := a.px(b.y + b.h)
	if t.current == nil {
		a.clipBand(bar, a.drawY(bar.y), a.drawY(bar.y+bar.h))
		a.fillBox(bar, a.top)
		add := panelClose(bar)
		a.toolIcon(add, iconPlus, a.overTool(add), false)
		a.clip = b
		a.fill(b.x, top, b.w, b.y+b.h-top+1, a.bg)
	}
	t.layoutSections(bar)
	resized := false
	for _, section := range t.sections {
		strip, p := section.strip, section.active
		r := box{strip.x, top, strip.w, b.y + b.h - top}
		if r.h <= 0 || r.w <= 0 {
			p.area = r
			continue
		}
		cols, rows, running := p.cols, p.rows, p.running
		a.termLayout(p, r)
		if running && (p.cols != cols || p.rows != rows) {
			resized = true
		}
	}
	// The first GL batch can wait for the previous swap. Let all panes
	// reflow during that wait and consume ready replies before painting
	// their cells. Never wait for a slow or disconnected helper.
	if resized {
		if a.win != nil && a.win.handle != nil {
			a.splitFrame = true
			a.flush(false)
		}
		a.drainTerminalFrames()
	}
	for i, section := range t.sections {
		strip := section.strip
		a.drawTermTabs(section, strip, pad)
		p := section.active
		r := p.area
		if r.h > 0 && r.w > 0 {
			a.clipBand(r, a.drawY(top), bottom)
			// Cover the independently rounded bottom pixel up to the clip.
			a.fill(r.x, top, r.w, r.h+1, a.bg)
			a.drawTerminalPane(p)
		}
		if i > 0 {
			a.clip = b
			a.emit(a.drawX(strip.x), a.drawY(bar.y), 1, bottom-a.drawY(bar.y), -1, 0, a.border)
		}
	}
	a.shiftY = scrollShift{}
	a.full()
}

func (a *app) drawTermTabs(section *termSection, bar box, pad int) {
	barTop, barBottom := a.drawY(bar.y), a.drawY(bar.y+bar.h)
	a.clipBand(bar, barTop, barBottom)
	a.fillBox(bar, a.top)
	a.layoutTerminalTabs(section, bar, pad)
	viewEnd := bar.x + termTabSpace(bar)
	overStrip := a.mx >= bar.x && a.mx < viewEnd && !a.onSplit(a.mx) && a.term.dividerAt(a.mx, a.my, a.contentBottom()) == 0
	clip := func(b box) {
		end := min(b.x+b.w, viewEnd)
		b.x = max(b.x, bar.x)
		b.w = max(0, end-b.x)
		a.clipBand(b, barTop, barBottom)
	}
	for _, tab := range section.tabs {
		if tab.header.w == 0 || tab.header.x+tab.header.w <= bar.x || tab.header.x >= viewEnd {
			continue
		}
		body := tab.header
		body.w -= tab.close.w
		clip(body)
		a.drawTerminalLabel(body, tab, pad, tab == section.active, overStrip && a.overTool(body))
		clip(tab.close)
		a.toolIcon(tab.close, iconTabClose, overStrip && a.overTool(tab.close), false)
	}
	a.clipBand(bar, barTop, barBottom)
	for i, id := range []symbol{iconPanelRight, iconPlus} {
		r := termTool(bar, i)
		if r.w == 0 {
			break
		}
		a.toolIcon(r, id, a.overTool(r), false)
	}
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
	grid := box{b.x, s.top(), b.w - scrollW, min(b.h, s.height)}
	a.clipBand(grid, a.drawY(grid.y), a.px(b.y+b.h))
	anchor := a.shiftY
	scroll := s.shift(a.scale)
	if p.atHistoryTop(s) {
		// With no preceding row to reveal, move the entire grid with
		// the header. Preserve elastic overscroll at the top.
		if scroll.logical < 0 {
			a.shiftY.logical += scroll.logical
			a.shiftY.physical += scroll.physical
		}
	} else if p.bottomAnchored() {
		// Snap text relative to the fixed bottom, independently of the
		// moving header. Only the clip follows the resize handle.
		bottom := b.y + b.h
		live := p.history * s.stride
		distance := s.motion.distance(s.pos, s.stride) - float64(live)
		a.shiftY = scrollShift{scroll.logical - live - bottom,
			int(math.Round(distance*float64(a.scale))) - a.px(bottom)}
	} else {
		a.shiftY.logical += scroll.logical
		a.shiftY.physical += scroll.physical
	}
	origin := p.gridOrigin(s)
	x0 := b.x + 7
	// Snap columns relative to the first cell as the pane moves.
	horizontal := a.shiftX
	a.shiftX = a.codeShift(x0, scrollShift{})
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
				right = min(hi.x, p.cols)
			}
			// History rows can have fewer cells than the current grid after a resize.
			if right > left {
				a.fill(x0+left*a.cw, y, (right-left)*a.cw, a.lh, a.selection)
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
			l, h := max(left, r.X), min(right, r.X+r.Width)
			if bg != a.bg {
				if h <= l {
					a.fill(x, y, w, a.lh, bg)
				} else {
					a.fill(x, y, (l-r.X)*a.cw, a.lh, bg)
					a.fill(x0+h*a.cw, y, (r.X+r.Width-h)*a.cw, a.lh, bg)
				}
			}
			if r.Attr&tb.Conceal != 0 {
				continue
			}
			if r.Attr&(tb.Blink|tb.RapidBlink) != 0 {
				if t.blink.IsZero() {
					t.blink = time.Now().Add(550 * time.Millisecond)
				}
				if t.dark {
					continue
				}
			}
			normal := t.foreground(fg, bg, r.Attr)
			selected := normal
			if h > l {
				selected = t.foreground(fg, a.selection, r.Attr)
			}
			baseline := y + a.codeBaseline(a.Font)
			if r.Link != "" || r.Underline {
				a.fill(x, baseline+2, w, 1, normal)
				if selected != normal {
					a.fill(x0+l*a.cw, baseline+2, (h-l)*a.cw, 1, selected)
				}
			}
			if r.Attr&tb.Strike != 0 {
				a.fill(x, y+a.lh/2, w, 1, normal)
				if selected != normal {
					a.fill(x0+l*a.cw, y+a.lh/2, (h-l)*a.cw, 1, selected)
				}
			}
			font := &a.code
			if r.Attr&tb.Italic != 0 {
				if a.outputItalic.Face == nil {
					a.outputItalic = face{a.code.Face, make(map[rune]glyph)}
				}
				font = &a.outputItalic
			}
			if len(r.Text) > 0 && (len(r.Text) != r.Width || r.Text[0] >= utf8.RuneSelf) {
				// Wide graphemes are painted as a single cluster.
				fg = normal
				if h > l {
					fg = selected
				}
				if !a.drawShaped([]byte(r.Text), shapeCluster, r.Width, x, baseline, fg) {
					a.label(font, x, baseline, r.Text, fg)
				}
				continue
			}
			for j, ch := range r.Text {
				if ch == ' ' {
					continue
				}
				fg = normal
				if r.X+j >= l && r.X+j < h {
					fg = selected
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
	a.shiftX = horizontal
	a.shiftY = anchor
	a.clipBand(b, a.drawY(b.y), a.px(b.y+b.h))
	if s.limit() > 0 {
		a.drawScrollbar(s, b.x+b.w, a.drag == "problemScroll" || p.scrollbarAt(a.mx, a.my))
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

// Cache resolved colors, not palette indexes. Theme previews and reverse
// video can change either color without changing the terminal's runs.
type termContrast struct {
	key    uint64
	result ink
}

func (t *terminalPanel) foreground(fg, bg ink, attr byte) ink {
	if attr&tb.Faint != 0 {
		fg = bg.mix(fg, 150)
	}
	// A fixed-size cache keeps RGB-heavy output from growing editor memory.
	key := uint64(fg+1)<<32 | uint64(bg)
	entry := &t.colors[(key*0x9e3779b97f4a7c15)>>57]
	if entry.key == key {
		return entry.result
	}
	result := fg
	if contrast(fg, bg) < 4.5 {
		// Move only as far toward black or white as needed for legibility.
		target := ink(0xffffff)
		if contrast(bg, 0) > contrast(bg, target) {
			target = 0
		}
		lo, hi := 0, 255
		for lo+1 < hi {
			mid := (lo + hi) / 2
			if contrast(bg, fg.mix(target, uint8(mid))) >= 4.5 {
				hi = mid
			} else {
				lo = mid
			}
		}
		result = fg.mix(target, uint8(hi))
	}
	*entry = termContrast{key, result}
	return result
}
