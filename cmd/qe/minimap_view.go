package main

import "sort"

// Keep room for editing when the window or the split gets narrow.
func (a *app) mapWidth() int {
	if d := a.doc(); a.revision != nil || !a.prefs.Minimap || d == nil || d.binary() {
		return 0
	}
	w := min(a.prefs.MinimapWidth, a.w-a.codeX()-280)
	if w < minMapWidth {
		return 0
	}
	return w
}

func (a *app) mapPanel(s scrollList) box {
	w := a.mapWidth()
	return box{a.w - w, a.barHeight(), w, s.height}
}

// Fade into the code pane in physical pixels so the shadow stays smooth
// at fractional scales. Light backgrounds need less darkening.
func (p *painter) mapShadow(panel box) {
	b := p.rect(panel)
	w, strength := p.px(12), 108
	if p.bg > 0x808080 {
		strength = 40
	}
	for i := 1; i <= w; i++ {
		alpha := uint8((strength*i*i + w*w/2) / (w * w))
		p.emit(b.x-w+i-1, b.y, 1, b.h, -1, 0, ink(0).opacity(alpha))
	}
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

func (a *app) drawMinimap(s scrollList, top, thumb int) {
	p := a.mapPanel(s)
	if p.w == 0 || p.h < 10 {
		return
	}
	m := &a.minimap
	a.mapShadow(p)
	a.fill(p.x, p.y, p.w, p.h, a.bg)
	// Draw the handle behind the code so visible lines keep their full color.
	if thumb > 0 {
		active := p.has(a.mx, a.my) || a.drag == "minimap"
		alpha := uint8(224)
		if a.drag == "minimap" {
			alpha = 120
		} else if active {
			alpha = 88
		}
		a.fill(p.x, top, p.w, thumb, a.editorThumbColor(active).opacity(alpha))
	}
	// With scroll-past-end the last line reaches the top of the thumb.
	// Use its actual travel, including the minimum thumb size on huge files.
	span := p.h
	past := s.scrollPastEnd && s.count > 1 && thumb > 0
	if past {
		span -= thumb
	}
	if m.doc == a.doc() && m.have.palette != nil {
		b := a.rect(box{p.x + 6, p.y, p.w - 12, span})
		// Pack the maximum stroke height and cell grid into the tint.
		// Short files keep thin strokes even with widely spaced rows.
		samples := min(m.have.count, mapRows)
		cols := clamp(b.w, 1, mapCols)
		stroke := max(2, a.px(2))
		rows := clamp(b.h/stroke, 1, samples)
		height := b.h
		if past && samples > 1 {
			// The span covers the intervals between line starts. Add one
			// cell so the final stroke begins exactly at the end of travel.
			rows = min(rows+1, samples)
			total := a.px(p.y+p.h) - b.y
			if height <= (total-height)*(rows-1) {
				samples = -samples // shader adds the fractional cell
			} else {
				height = total
			}
		}
		grid := ink(stroke<<24 | cols<<16 | rows)
		a.list = append(a.list, quad{uint16(b.x), uint16(b.y), uint16(b.w), uint16(height), -2, int16(samples), grid})
	}
	// Fade only offscreen lines. Git markers stay distinct above the tint.
	if thumb > 0 {
		fade := a.bg.opacity(128)
		bottom := top + thumb
		a.fill(p.x, p.y, p.w, top-p.y, fade)
		a.fill(p.x, bottom, p.w, p.y+p.h-bottom, fade)
	}
	m.marks.update(&a.changes, s.count)
	n := min(s.count, mapRows)
	if past {
		n--
	}
	for _, mark := range m.marks.runs {
		color := a.gitNew
		if mark.kind == 3 {
			color = a.red
		} else if mark.kind == 2 {
			color = a.gitChanged
		}
		y := min(p.h-2, mark.start*span/n)
		end := min(p.h, mark.end*span/n)
		a.fill(p.x+p.w-4, p.y+y, 3, max(2, end-y), color)
	}
}
