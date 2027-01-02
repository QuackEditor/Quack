package main

import (
	"math/bits"
	"strconv"
	"strings"
)

const (
	historyGraphX      = 46
	historyStride      = 11
	historyTrackHeight = 19
	minHistoryThumb    = 14
)

// The most room the graph can take. Grow its share of the row a pixel at a time. Rounding the label
// position to whole lanes would shrink the badge each time a new lane fits.
func (a *app) historyGraphWidth() int {
	lane := a.graphPx(historyStride)
	return clamp((a.Width-a.graphPx(150))*lane/a.graphPx(26), lane, max(1, a.commits().columns)*lane)
}

// Where the commit text starts, measured from the graph. It follows the widest
// row in view, so every row stays aligned. Rows just outside the view count more
// the closer they are, so the text glides while scrolling and a path never
// arrives before there is room for it. Panning sideways moves only the graph.
func (a *app) historyTextOffset() int {
	h, full := a.commits(), a.historyGraphWidth()
	if h.graph != nil {
		return full // Search results have no graph to follow.
	}
	s := a.commitPane().scrollList
	top, bottom := s.top(), s.top()+s.height
	if a.historyLanes(s) {
		bottom += a.graphPx(historyTrackHeight) // Showing the track can't move the text.
	}
	lane := a.graphPx(historyStride)
	width := lane
	last := min(len(h.rows)-1, s.index(bottom+s.stride))
	for i := s.index(top - s.stride); i <= last && width < full; i++ {
		y := s.origin() + i*s.stride
		away := max(0, top-y-s.stride, y-bottom)
		near := max(0, s.stride-away)
		width = max(width, h.rows[i].lanes()*lane*near/s.stride)
	}
	return min(width, full)
}

func (a *app) historyColumns() int { return a.historyGraphWidth() / a.graphPx(historyStride) }

func (a *app) historyScroll() scrollList {
	h := a.commits()
	lane := a.graphPx(historyStride)
	return scrollList{pos: &h.col, stride: lane, count: h.columns,
		height: a.historyColumns() * lane, motion: &a.horizontal}
}

// Show the lane scrollbar once the graph is scrolled sideways or a row in
// view has a path past its edge. Test the full height, including what the
// bar covers, so showing the bar can't hide its own reason.
func (a *app) historyLanes(s scrollList) bool {
	h, columns := a.commits(), a.historyScroll()
	if columns.limit() == 0 {
		return false
	}
	// s.height may already exclude the track during drawing and hit testing.
	bottom := a.contentBottom() - a.searchFooterHeight()
	if bottom-s.top() < s.stride+a.graphPx(historyTrackHeight) {
		return false // A commit needs the room more.
	}
	if h.col > 0 || a.drag == "historyScroll" {
		return true
	}
	edge := a.historyColumns()
	last := min(len(h.rows)-1, s.index(bottom-1))
	for i := s.index(s.top()); i <= last; i++ {
		if h.rows[i].lanes() > edge {
			return true
		}
	}
	return false
}

// How many lanes this row draws in.
func (c *historyCommit) lanes() int {
	n := c.lane + 1
	for _, lane := range c.parents {
		n = max(n, lane+1)
	}
	for word := 0; word <= len(c.extra); word++ {
		p := c.paths(word)
		n = max(n, word*32+bits.Len32(p.through|p.joins))
	}
	return n
}

// The track is a minimap of all lanes, at most as far apart as in the graph. The
// thumb covers the lanes in view. With hundreds of lanes it stops shrinking, so
// that it stays easy to grab.
func (a *app) historyTrack(rows, columns scrollList) (track, thumb box) {
	digits := strings.Repeat("0", 3*len(strconv.Itoa(columns.count)))
	label := a.width(a.graphFont(), digits+"-/+")
	size := columns.count * columns.stride
	track = box{8, rows.top() + rows.height, min(size, max(a.Width/3, a.Width-label-28)), a.graphPx(historyTrackHeight)}
	width := max(minHistoryThumb, track.w*columns.height/size)
	x := (track.w - width) * min(columns.offset(), columns.limit()) / columns.limit()
	return track, box{track.x + x, track.y, width, track.h}
}

func (a *app) pressHistoryTrack(rows scrollList, x, y int) {
	columns := a.historyScroll()
	if !a.historyLanes(rows) {
		return
	}
	track, thumb := a.historyTrack(rows, columns)
	if !track.has(x, y) {
		return
	}
	a.focus, a.drag, a.grab = a.commitFocus(), "historyScroll", x-thumb.x
	if !thumb.has(x, y) {
		a.grab = thumb.w / 2
		a.dragHistoryTrack(x)
	}
}

func (a *app) dragHistoryTrack(x int) {
	if a.commits() == nil {
		return
	}
	s := a.historyScroll()
	if s.limit() == 0 {
		return
	}
	track, thumb := a.historyTrack(a.commitPane().scrollList, s)
	if x-a.grab != thumb.x {
		travel := track.w - thumb.w
		at := clamp(x-a.grab-track.x, 0, travel)
		s.moveTo((at*s.limit() + travel - 1) / travel)
		a.paint = true
	}
}

// Which lanes have a dot or a path in the rows on screen.
func (h *gitHistory) lanesIn(first, last int) []bool {
	used := make([]bool, h.columns)
	mark := func(lane int) {
		if lane < len(used) {
			used[lane] = true
		}
	}
	for i := max(0, first); i <= min(last, len(h.rows)-1); i++ {
		c := &h.rows[i]
		mark(c.lane)
		for _, lane := range c.parents {
			mark(lane)
		}
		for word := 0; word <= len(c.extra); word++ {
			p := c.paths(word)
			for lanes := p.through | p.joins; lanes != 0; lanes &= lanes - 1 {
				mark(word*32 + bits.TrailingZeros32(lanes))
			}
		}
	}
	return used
}

func (a *app) drawHistoryTrack(rows, s scrollList) {
	h := a.commits()
	track, thumb := a.historyTrack(rows, s)
	mid := track.y + track.h/2
	a.fill(0, track.y, a.Width, track.h, a.top)
	window := box{thumb.x, track.y + 2, thumb.w, track.h - 4}
	face := a.fg.opacity(44)
	if a.drag == "historyScroll" || a.overSidebar(track) {
		face = a.fg.opacity(68)
	}
	a.rounded(window, 3, face)

	// Space the bars in physical pixels, so they stay even at any scale. When
	// there are more lanes than pixels, the ones on screen win.
	used := h.lanesIn(rows.index(rows.top()), rows.index(rows.top()+rows.height-1))
	left, size := a.px(track.x), a.px(track.w)
	y, height := a.px(track.y+5), a.px(track.h-10)
	pen := clamp(size/(2*s.count), 1, a.px(2))
	for _, shown := range []bool{false, true} {
		last := -pen
		for lane, on := range used {
			x := (2*lane+1)*size/(2*s.count) - pen/2
			if on != shown || x < last+pen {
				continue
			}
			last = x
			strength := uint8(90) // no path in these rows
			if on {
				strength = 255
			}
			a.emit(left+x, y, pen, height, -1, 0, a.top.mix(a.laneColor(lane), strength))
		}
	}

	first := s.offset() / s.stride
	end := (s.offset() + s.height + s.stride - 1) / s.stride
	shown := strconv.Itoa(first+1) + "-" + strconv.Itoa(end)
	label := shown + "/" + strconv.Itoa(s.count)
	if h.next != nil {
		label += "+" // Further pages can introduce more lanes.
	}
	a.clip = box{track.x + track.w + 4, track.y, a.Width - track.x - track.w - 9, track.h}
	if a.width(a.graphFont(), label) > a.clip.w-3 {
		label = shown
	}
	a.graphNote(a.Width-8-a.width(a.graphFont(), label), mid+a.graphPx(5), label, a.dim)
	a.full()
}
