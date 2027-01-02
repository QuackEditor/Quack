package main

import (
	"math"
	"time"
)

// File navigation uses one ordered slice. Each Git tree scrolls just its
// own rows, with the collapsible header at entries[first-1] pinned above.
type sidebarPane struct {
	scrollList
	first int
}

const gitHeaderHeight = panelHeaderHeight

func (a *app) sidebarStride() int {
	size := int(math.Ceil(a.prefs.InterfaceSize))
	return max(20, size+size/4+7, a.fieldLine()+4)
}

func (a *app) sidebarPanes() (sidebarPane, sidebarPane) {
	row := a.searchRow()
	topBar := row.y + row.h + a.changesHeader() + a.searchFilters().h
	entryH := a.sidebarStride()
	s := scrollList{header: topBar, pos: &a.TreeRow, stride: entryH, pad: treePad, height: a.contentBottom() - topBar - a.searchFooterHeight(), count: len(a.entries), motion: &a.sideMotion}
	if view := a.sidebarResults(); view != nil {
		s.pos = &view.resultRow
		s.count = len(view.results)
		s.tall, s.extra = view.resultSelect, a.searchExtra(view)
		if view.searchInfo != "" || a.searchBusy() && a.searchBar.footer {
			s.height -= max(32, entryH)
		}
	} else if v := a.inspection(); v != nil {
		s.height -= a.graphPanelHeight() + a.conflictHeight()
		s = a.inspectorList(v, s)
	} else if h := a.history; h != nil {
		s.height -= a.conflictHeight()
		s = a.commitRows(h, s)
	} else if v := a.gitView; v != nil {
		height := max(0, s.height-a.commitLayout().height)
		s.inset = min(gitHeaderHeight, height/2)
		staged := s
		staged.pos, staged.count = &v.stagedRow, len(a.entries)-v.split-1
		s.pos, s.count = &v.row, v.split-1
		// Reserve a label row for an expanded empty section without
		// adding a selectable file or a scroll target.
		rowsHeight := func(list *scrollList, staged bool) int {
			if list.count != 0 {
				return list.count*entryH + 2*list.pad
			}
			list.pad = 0
			if v.collapsed[entry{dir: true, staged: staged}] {
				return 0
			}
			return entryH + 2*treePad
		}
		// Keep short lists together. When both overflow, reserve half the
		// available rows for each and let either use the other's spare room.
		room := height - 2*s.inset
		stagedRows := rowsHeight(&staged, true)
		s.height = min(rowsHeight(&s, false), room-min(room/2, stagedRows))
		staged.header = s.top() + s.height
		staged.height = min(stagedRows, room-s.height)
		return sidebarPane{s, 1}, sidebarPane{staged, v.split + 1}
	} else {
		s.height -= a.graphPanelHeight() + a.conflictHeight()
		if a.naming != nil && a.dialog != "rename" {
			s.count++ // temporary row for the new name
		}
	}
	return sidebarPane{scrollList: s}, sidebarPane{}
}

func (a *app) commitStride() int {
	// Subjects use the interface face. Keep room for the avatar and
	// unusually tall fonts even at the tightest line height.
	row := max(avatarSize+2, a.prefs.linePixels(a.prefs.InterfaceSize))
	if a.painter != nil {
		row = max(row, a.fileLine)
	}
	return row
}

func (a *app) commitRows(h *gitHistory, s scrollList) scrollList {
	s.pos, s.count = &h.row, len(h.rows)
	if h.file != "" {
		if now := time.Now(); !now.Before(h.nextDay) {
			h.layoutTimeline(now)
		}
		s.count = len(h.display)
	}
	s.stride, s.inset = a.commitStride(), gitHeaderHeight+a.syncHeight()
	s.height -= s.inset
	if a.historyLanes(s) {
		s.height -= a.graphPx(historyTrackHeight)
	}
	return s
}

func (a *app) sidebarList() scrollList {
	p, _ := a.sidebarPanes()
	return p.scrollList
}

func (a *app) sidebarAt(y int) sidebarPane {
	if a.rebaseShown() {
		return a.rebasePane()
	}
	if b := a.conflictsPanel(); b.h > 0 && y >= b.y && y < b.y+b.h {
		return a.conflictPane()
	}
	if g := a.graphPane(); g.pos != nil && y >= g.header {
		return g
	}
	if a.viewShown() {
		return a.viewPane()
	}
	p, staged := a.sidebarPanes()
	if staged.pos != nil && y >= staged.header {
		return staged
	}
	return p
}

// The graph and extension tree scroll their padding with the first row.
// Conflict and rebase lists reserve the strip under the heading even when scrolled.
func (a *app) sidebarRow(p sidebarPane, x, y int) int {
	s := p.scrollList
	if s.pos == nil || x < 0 || x >= a.Width-splitGrab || y < s.top() || y >= s.top()+s.height {
		return -1
	}
	top := s.top() + s.pad
	if p.first != conflictRows && p.first != rebaseRows {
		top = s.origin()
	}
	if y < top || a.sidebarTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

// These panels have uniform rows below a pinned heading. Reuse the same
// layout for hover, clipping and drawing, including during smooth scrolling.
func (a *app) drawSidebarRows(p sidebarPane, hover bool, draw func(i, y, h int, over bool)) {
	s, area := p.scrollList, a.clip
	s.bound()
	if s.count == 0 {
		return
	}
	track := a.sidebarTrack(s)
	a.clip = box{0, s.top(), area.w, s.height}
	if track.w > 0 {
		a.clip.w = track.x
	}
	a.shiftY = s.shift(a.scale)
	over := -1
	if hover {
		over = a.sidebarRow(p, a.mx, a.my)
	}
	origin, bottom := s.origin(), s.top()+s.height
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := origin + i*s.stride
		if y > bottom {
			break
		}
		draw(i, y, s.stride, i == over)
	}
	a.shiftY = scrollShift{}
	a.clip = area
	a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == p.scrollMode() || hover && track.has(a.mx, a.my))
}

func (p sidebarPane) scrollMode() string {
	switch p.first {
	case graphRows:
		return "graphScroll"
	case conflictRows:
		return "conflictScroll"
	case rebaseRows:
		return "rebaseScroll"
	case viewRows:
		return "viewScroll"
	}
	if p.first > 1 {
		return "stagedScroll"
	}
	return "sideScroll"
}
