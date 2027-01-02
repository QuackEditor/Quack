package main

import "math"

type scrollList struct {
	hint                       *hintPreview
	pos                        *position
	stride, pad, height, count int
	header                     int // top of the list in window coordinates
	inset                      int // fixed heading above the scrolling rows
	motion                     *wheelMotion
	tall, extra                int // one row with this much added height
	scrollPastEnd              bool
	minimap                    bool
	marked                     bool // narrow split diff with change markers
}

func (s scrollList) limit() int {
	// Scroll the last row to the top without adding virtual lines to the document.
	if s.scrollPastEnd && s.count > 1 {
		return s.pad + (s.count-1)*s.stride + s.extra
	}
	return max(0, s.count*s.stride+s.extra+2*s.pad-s.height)
}
func (s scrollList) offset() int       { return s.pos.pixels(s.stride) }
func (s scrollList) visualOffset() int { return s.motion.pixels(s.pos, s.stride) }
func (s scrollList) top() int          { return s.header + s.inset }
func (s scrollList) origin() int       { return s.top() + s.pad - s.visualOffset() }
func (s scrollList) moveTo(px int)     { *s.pos = position(clamp(px, 0, s.limit())) / position(s.stride) }
func (s scrollList) pageRows() int     { return max(1, (s.height-s.pad)/s.stride) }
func (s scrollList) pageStep() int     { return max(1, s.pageRows()-1) }

func (s scrollList) index(y int) int {
	y = max(0, y-s.origin())
	if s.extra > 0 && y >= (s.tall+1)*s.stride {
		y = max(s.tall*s.stride, y-s.extra)
	}
	return y / s.stride
}

// The distance from the first row to this one.
func (s scrollList) rowTop(i int) int {
	top := i * s.stride
	if i > s.tall {
		top += s.extra
	}
	return top
}

func (s scrollList) rowHeight(i int) int { return s.rowTop(i+1) - s.rowTop(i) }

// Input can arrive faster than the animation advances. Use the pending
// destination for page repeats and the rendered offset for hit testing.
func (s scrollList) destination() float64 {
	if m := s.motion; m.pos == s.pos && m.stride == s.stride {
		return m.target
	}
	return float64(*s.pos) * float64(s.stride)
}

// Clamp a list index to the fully visible rows at the scroll destination.
func (s scrollList) visibleRow(row int) int {
	top := int(math.Round(s.destination())) - s.pad
	first := (top + s.stride - 1) / s.stride
	last := (top+s.height)/s.stride - 1
	return clamp(row, first, max(first, last))
}

func (a *app) scrollPage(s scrollList, rows int) {
	a.scrollTo(s, s.destination()+float64(rows*s.stride))
}

// Scroll a read-only page. Reserve rows covered by a sticky header.
func (a *app) scrollPageKey(e event, s scrollList, pinned int) bool {
	switch {
	case e.key == "Home":
		a.scrollTo(s, 0)
	case e.key == "End":
		a.scrollTo(s, float64(s.limit()))
	case e.ctrl:
		return false
	case e.key == "Up":
		a.scrollPage(s, -1)
	case e.key == "Down":
		a.scrollPage(s, 1)
	case e.key == "PageUp", e.key == "PageDown":
		a.scrollPage(s, e.pageDirection()*max(1, s.pageStep()-pinned))
	default:
		return false
	}
	return true
}

func (s scrollList) bound() {
	limit := s.limit()
	*s.pos = max(0, min(*s.pos, position(limit)/position(s.stride)))
	// A resize or a refreshed result list can move the edge mid-gesture.
	if m := s.motion; m.pos == s.pos && m.limit != float64(limit) {
		m.limit = float64(limit)
		m.target = min(m.target, m.limit)
		if m.pull > 0 {
			m.pull = 0
		}
	}
}

// Test against the destination, not an intermediate animation frame.
// Retarget only when the item would be clipped at that destination.
func (a *app) revealRow(s scrollList, index, margin int) {
	start := s.rowTop(index) + s.pad
	a.revealRange(s, start, start+s.rowHeight(index), margin*s.stride+s.pad)
}

func (a *app) revealRange(s scrollList, start, end, margin int) {
	offset := int(math.Round(s.destination()))
	space := min(margin, max(0, s.height-(end-start)))
	if start < offset {
		a.scrollTo(s, float64(start-space))
	} else if end > offset+s.height {
		a.scrollTo(s, float64(end+space-s.height))
	}
}

const (
	scrollArrowH      = 11
	scrollArrowOutset = 3
	scrollCenterInset = scrollW/2 + 1
	minThumbH         = 20
	minOverviewH      = 3
)

// Extend the track to align the arrow tips with the rows without changing
// the visible page or the scroll distance.
func (s scrollList) withTrack(track box) scrollList {
	if track.w > 0 {
		s.pad += s.header - track.y
		s.header, s.height = track.y, track.h
	}
	return s
}

func (s scrollList) arrowHeight() int {
	if s.minimap || s.height <= 2*scrollArrowH+minThumbH {
		return 0
	}
	return scrollArrowH
}

func (s scrollList) thumb() (int, int) {
	return s.thumbAt(s.offset())
}

func (s scrollList) thumbAt(offset int) (int, int) {
	limit := s.limit()
	if limit == 0 || s.height <= 0 {
		return s.top(), 0
	}
	arrow := s.arrowHeight()
	track := s.height - 2*arrow
	h := track * s.height / (s.height + limit)
	if s.minimap || s.marked {
		// The handle highlights visible code. A scrollbar's minimum would
		// highlight hundreds of offscreen lines in a dense overview.
		h = max(minOverviewH, (track*s.height+(s.height+limit)/2)/(s.height+limit))
	} else {
		h = max(minThumbH, h)
	}
	h = min(track, h)
	return s.top() + arrow + (track-h)*min(limit, offset)/limit, h
}

// Project both viewport edges and change boundaries from content pixels
// directly to device pixels. Rounding the position and height separately
// can lose almost two logical pixels at the bottom of the viewport.
type scrollTrack struct {
	top, height, extent int
}

func (p *painter) scrollTrack(s scrollList) scrollTrack {
	y := s.top() + s.arrowHeight()
	top := p.drawY(y)
	return scrollTrack{top, p.drawY(s.top()+s.height-s.arrowHeight()) - top, s.height + s.limit()}
}

func (t scrollTrack) at(offset int) int {
	return t.top + (offset*t.height+t.extent/2)/t.extent
}

func (s scrollList) minimumThumb() bool {
	return (s.height-2*s.arrowHeight())*s.height < minOverviewH*(s.height+s.limit())
}

func (s scale) thumbWidth() int { return int(math.Ceil(5 * float64(s))) }

func (p *painter) drawScrollbar(s scrollList, right int, active bool) {
	inset := s.arrowHeight() / 2
	p.drawScrollbarAt(s, right, active, p.drawY(s.top()+inset), p.drawY(s.top()+s.height-inset))
}

func (p *painter) drawScrollbarAt(s scrollList, right int, active bool, upPx, downPx int) {
	y, h := s.thumb()
	if h == 0 {
		return
	}
	color := p.pane.mix(p.fg, 86)
	if active {
		color = p.muted
	}
	// Snap the diameter once so both panes get identical semicircular
	// ends, even at fractional DPI or when the sidebar is resized.
	if p.scrollCap.w == 0 {
		p.scrollCap = p.cacheMask(diskMaskSize(p.thumbWidth(), false))
	}
	d := p.scrollCap
	x := p.px(right - scrollCenterInset)
	left, top, bottom := x-d.w/2, p.drawY(y), p.drawY(y+h)
	// Keep the marker and viewport on the same grid.
	if s.marked && !s.minimumThumb() {
		track := p.scrollTrack(s)
		offset := min(s.limit(), s.offset())
		top, bottom = track.at(offset), track.at(offset+s.height)
	}
	r := min(d.w/2, (bottom-top)/2)
	p.emit(left, top, d.w, r, d.x, d.y, color)
	p.emit(left, top+r, d.w, bottom-top-2*r, -1, 0, color)
	p.emit(left, bottom-r, d.w, r, d.x, d.y+d.h-r, color)
	if s.arrowHeight() > 0 {
		p.iconAt(iconScrollUp, x, upPx, color)
		p.iconAt(iconScrollDown, x, downPx, color)
	}
}
