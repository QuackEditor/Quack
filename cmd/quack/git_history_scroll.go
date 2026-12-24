package main

import (
	"math/bits"
	"strconv"
)

const (
	historyGraphX      = 43
	historyStride      = 11
	historyTrackHeight = 19
)

// Grow the graph's share of the row a pixel at a time. Rounding the label
// position to whole lanes would shrink the badge each time a new lane fits.
func (a *app) historyGraphWidth() int {
	return clamp((a.Width-a.graphPx(150))*historyStride/26, historyStride, max(1, a.commits().columns)*historyStride)
}

func (a *app) historyColumns() int { return a.historyGraphWidth() / historyStride }

func (a *app) historyScroll() scrollList {
	h := a.commits()
	return scrollList{pos: &h.col, stride: historyStride, count: h.columns,
		height: a.historyColumns() * historyStride, motion: &a.horizontal}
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

// Give the thumb most of the sidebar width even when only a few lanes
// fit. This makes it possible to drag across hundreds of branches.
func (a *app) historyTrack(rows, columns scrollList) (track, thumb box) {
	// Reserve three lane numbers plus their separators at the UI font size.
	label := a.graphPx(24 + 24*len(strconv.Itoa(columns.count)))
	if a.Width >= 260 {
		label += a.graphPx(96)
	}
	track = box{8, rows.top() + rows.height, max(a.Width/3, a.Width-label-16), a.graphPx(historyTrackHeight)}
	width := max(minThumbH, track.w*columns.height/(columns.count*columns.stride))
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

func (a *app) drawHistoryTrack(rows, s scrollList) {
	track, thumb := a.historyTrack(rows, s)
	mid := track.y + track.h/2
	a.fill(0, track.y, a.Width-1, track.h, a.top)
	a.rounded(box{track.x, mid - 2, track.w, 4}, 2, a.border)
	color := a.pane.mix(a.fg, 86)
	if a.drag == "historyScroll" || a.sidebarHover() && track.has(a.mx, a.my) {
		color = a.muted
	}
	a.rounded(box{thumb.x, mid - 3, thumb.w, 6}, 3, color)
	first := s.offset() / s.stride
	end := (s.offset() + s.height + s.stride - 1) / s.stride
	shown := strconv.Itoa(first+1) + "–" + strconv.Itoa(end)
	label := shown + " of " + strconv.Itoa(s.count)
	if a.Width >= 260 {
		label = "Graph lanes " + label
	}
	if a.commits().next != nil {
		label += "+" // Further pages can introduce more lanes.
	}
	a.clip = box{track.x + track.w + 4, track.y, a.Width - track.x - track.w - 9, track.h}
	if a.width(a.graphFont(), label) > a.clip.w-3 {
		label = shown
	}
	a.graphNote(a.Width-8-a.width(a.graphFont(), label), mid+a.graphPx(4), label, a.dim)
	a.full()
}
