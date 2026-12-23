package main

import "strconv"

const (
	historyGraphX      = 43
	historyStride      = 11
	historyTrackHeight = 19
)

// Grow the graph's share of the row a pixel at a time. Rounding the label
// position to whole lanes would shrink the badge each time a new lane fits.
func (a *app) historyGraphWidth() int {
	return clamp((a.Width-150)*historyStride/26, historyStride, max(1, a.history.columns)*historyStride)
}

func (a *app) historyColumns() int { return a.historyGraphWidth() / historyStride }

func (a *app) historyScroll() scrollList {
	h := a.history
	return scrollList{pos: &h.col, stride: historyStride, count: h.columns,
		height: a.historyColumns() * historyStride, motion: &a.horizontal}
}

// Give the thumb most of the sidebar width even when only a few lanes
// fit. This makes it possible to drag across hundreds of branches.
func (a *app) historyTrack(rows, columns scrollList) (track, thumb box) {
	// Reserve three lane numbers plus their separators at the UI font size.
	label := 24 + 24*len(strconv.Itoa(columns.count))
	track = box{8, rows.top() + rows.height, max(a.Width/3, a.Width-label-16), historyTrackHeight}
	width := max(minThumbH, track.w*columns.height/(columns.count*columns.stride))
	x := (track.w - width) * min(columns.offset(), columns.limit()) / columns.limit()
	return track, box{track.x + x, track.y, width, track.h}
}

func (a *app) pressHistoryTrack(rows scrollList, x, y int) {
	columns := a.historyScroll()
	if columns.limit() == 0 {
		return
	}
	track, thumb := a.historyTrack(rows, columns)
	if !track.has(x, y) {
		return
	}
	a.focus, a.drag, a.grab = "tree", "historyScroll", x-thumb.x
	if !thumb.has(x, y) {
		a.grab = thumb.w / 2
		a.dragHistoryTrack(x)
	}
}

func (a *app) dragHistoryTrack(x int) {
	if a.history == nil {
		return
	}
	s := a.historyScroll()
	if s.limit() == 0 {
		return
	}
	track, thumb := a.historyTrack(a.sidebarList(), s)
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
	last := (s.offset() + s.height + s.stride - 1) / s.stride
	label := strconv.Itoa(first+1) + "–" + strconv.Itoa(last) + " / " + strconv.Itoa(s.count)
	if a.history.next != nil {
		label += "+" // Further pages can introduce more lanes.
	}
	a.clip = box{track.x + track.w + 4, track.y, a.Width - track.x - track.w - 9, track.h}
	a.note(a.Width-8-a.width(&a.small, label), mid+4, label, a.dim)
	a.full()
}
