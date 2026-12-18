package main

import "sort"

// Keep room for editing when the window or the split gets narrow.
func (a *app) mapWidth() int {
	if !a.prefs.Minimap {
		return 0
	}
	w := min(a.prefs.MinimapWidth, a.w-scrollW-a.codeX()-280)
	if w < minMapWidth {
		return 0
	}
	return w
}

type mapLayout struct {
	panel, view         box
	top, height, travel int
}

// Use at most two logical pixels per line and fit the whole file, including
// the optional extra scroll range. A minimum handle stays usable on huge files.
func (a *app) mapLayout(s scrollList) mapLayout {
	w := a.mapWidth()
	panel := box{a.w - scrollW - w, bar, w, s.height}
	top := bar + 4
	limit := s.limit()
	track := max(1, min(s.height-8, 2*(s.height+limit)/s.stride))
	handle := min(track, max(14, track*s.height/(s.height+limit)))
	travel := track - handle
	y := top
	if limit > 0 {
		y += travel * clamp(s.offset(), 0, limit) / limit
	}
	height := min(track, 2*s.count)
	if limit > 0 && s.scrollPastEnd {
		height = min(height, travel+2)
	}
	return mapLayout{panel, box{panel.x + 1, y, w - 1, handle}, top, height, travel}
}

func (a *app) startMapDrag(y int) {
	s := a.editorList()
	l := a.mapLayout(s)
	if l.travel == 0 {
		return
	}
	a.drag = "minimap"
	a.grab = y - l.view.y
	if a.grab < 0 || a.grab >= l.view.h {
		a.grab = l.view.h / 2
		a.dragMap(y)
	}
}

func (a *app) dragMap(y int) {
	if a.doc() == nil {
		return
	}
	s := a.editorList()
	l := a.mapLayout(s)
	if l.travel == 0 || y-a.grab == l.view.y {
		return
	}
	at := clamp(y-a.grab-l.top, 0, l.travel)
	s.moveTo((at*s.limit() + l.travel - 1) / l.travel)
}

type mapMark struct {
	start, end int
	kind       byte
}

type mapMarks struct {
	first, open *gitHunk
	count       int
	runs        []mapMark
}

// Collapse nearby changes once per Git result. The draw path never walks
// the full patch, even for files with hundreds of thousands of hunks.
func (m *mapMarks) update(g *diffTracker, count int) {
	if len(g.hunks) == 0 {
		*m = mapMarks{}
		return
	}
	if m.first == &g.hunks[0] && m.open == g.open && m.count == count {
		return
	}
	m.first, m.open, m.count = &g.hunks[0], g.open, count
	var marks [mapRows]byte
	n := min(count, mapRows)
	for i := 0; i < len(g.hunks); {
		h := &g.hunks[i]
		start := g.open.viewRow(h.line)
		if h == g.open {
			start = h.line
		}
		end := g.open.viewRow(h.line + h.added)
		lo := min(n-1, start*n/count)
		hi := min(n, max(lo+1, (end*n+count-1)/count))
		kind := byte(1)
		if h.added == 0 {
			kind = 3
		} else if h.removed > 0 {
			kind = 2
		}
		for j := lo; j < hi; j++ {
			marks[j] = kind
		}
		i++
		if len(g.hunks) > mapRows {
			i += sort.Search(len(g.hunks)-i, func(j int) bool { return g.open.viewRow(g.hunks[i+j].line)*n/count > lo })
		}
	}
	m.runs = m.runs[:0]
	for i := 0; i < n; {
		j := i + 1
		for j < n && marks[j] == marks[i] {
			j++
		}
		if marks[i] != 0 {
			m.runs = append(m.runs, mapMark{i, j, marks[i]})
		}
		i = j
	}
}

func (a *app) drawMinimap(s scrollList) {
	if a.mapWidth() == 0 || s.height < 10 {
		return
	}
	m := &a.minimap
	l := a.mapLayout(s)
	p := l.panel
	a.fill(p.x, p.y, p.w, p.h, a.pane)
	a.fill(p.x, p.y, 1, p.h, a.border)
	if m.doc == a.doc() && m.have.palette != nil {
		b := a.rect(box{p.x + 6, l.top, p.w - 12, l.height})
		// The map instance uses the tint field for its physical cell grid.
		// Shrink the number of samples rather than merging rows into a slab.
		samples := min(m.have.count, mapRows)
		cols := clamp(b.w, 1, mapCols)
		rows := clamp(b.h/max(2, a.px(2)), 1, samples)
		a.list = append(a.list, quad{float32(b.x), float32(b.y), float32(b.w), float32(b.h), -2, float32(samples), ink(cols<<16 | rows)})
	}
	v := l.view
	alpha := uint8(26)
	if a.drag == "minimap" {
		alpha = 52
	} else if p.has(a.mx, a.my) {
		alpha = 38
	}
	a.fill(v.x, v.y, v.w, v.h, a.blue.opacity(alpha))
	a.fill(v.x, v.y, 2, v.h, a.blue.opacity(165))
	m.marks.update(&a.changes, s.count)
	n := min(s.count, mapRows)
	for _, mark := range m.marks.runs {
		color := a.gitNew
		if mark.kind == 3 {
			color = a.red
		} else if mark.kind == 2 {
			color = a.gitChanged
		}
		y := l.top + mark.start*l.height/n
		a.fill(p.x+p.w-4, y, 3, max(2, l.top+mark.end*l.height/n-y), color)
	}
}
