package main

import (
	"sort"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Each side of a comparison fits at least this much code. VS Code also
// switches to one column when two would be cramped.
const splitMinColumns = 48

// A comparison keeps its overview until each side is this narrow. It stays
// below splitMinColumns so the automatic split always has room for both.
const splitMapColumns = 32

// Below this many columns, long lines need the overview's space more.
const mapMinColumns = 60

// Keep room for editing when the window or the split gets narrow.
func (a *app) mapWidth() int {
	if a.zen {
		return 0
	}
	if d := a.doc(); !a.prefs.Minimap || d == nil || d.binary() {
		return 0
	}
	// Reserve the same editing space on both sides, independent of focus.
	var need int
	p := a.revision
	// Stacked versions share one pane, so they need the space only once.
	panes := p != nil && p.split && !p.stacked
	if panes {
		need = 2 * (max(280, splitMapColumns*a.cw) + max(a.documentGutter(p.old), a.documentGutter(p.draft)))
	} else {
		need = 280
		if a.paneGroup() != nil {
			need = max(need, splitMapColumns*a.cw)
		} else if a.handlers != &wrappedEditor { // wrapped lines never run off the edge
			need = max(need, mapMinColumns*a.cw)
		}
		need += a.gutter()
	}
	// Collapse toward the minimum before squeezing a narrow code pane.
	available := a.editorEdge() - a.editorLeft()
	if panes {
		available /= 2
	}
	w := min(a.prefs.MinimapWidth, a.editorEdge()-a.editorLeft()-need, max(minMapWidth, available-496))
	if w < minMapWidth {
		return 0
	}
	return w
}

func (a *app) mapPanel(s scrollList) box {
	w := a.mapWidth()
	return box{a.editorEdge() - w, s.top(), w, s.height}
}

type mapMark struct {
	start, end int
	kind       byte
}

type mapMarks struct {
	folds       *foldSet
	first, open *gitHunk
	split       bool
	alignment   *revisionAlignment
	count       int
	wrap        wrapState
	runs        []mapMark
	tints       [2][]mapMark // line backgrounds per column of a comparison
}

// Until the whole file is counted, rows below a wrapped line move as more
// lines are measured. The first band tells one layout from the next.
type wrapState struct {
	rows    *visualRows
	first   *wrapBand
	version int
}

func (w *wrapIndex) state() wrapState {
	if w.rows != nil {
		return wrapState{rows: w.rows}
	}
	if len(w.wrapBands) == 0 {
		return wrapState{}
	}
	return wrapState{first: &w.wrapBands[0], version: w.version}
}

// Collapse nearby changes once per Git result. The draw path never walks
// the full patch, even for files with hundreds of thousands of hunks.
func (m *mapMarks) update(g *diffTracker, p *revisionPreview, count int, rows wrapIndex) {
	hunks, open := g.hunks, g.open
	split := p != nil && p.split
	var alignment *revisionAlignment
	if p != nil {
		alignment = p.revisionAlignment
		hunks, open = p.hunks, p.open
		if p.comparedLines != p.draft.root.lines() {
			hunks = nil
		}
	}
	// Ending-only changes share source rows even in Unified view.
	endings := len(g.endingMarks) > 0 && (p == nil || p.working && p.snapshot == g.snapshot)
	if endings {
		hunks = g.endingMarks
	}
	if len(hunks) == 0 {
		*m = mapMarks{}
		return
	}
	wrap := rows.state()
	if m.first == &hunks[0] && m.open == open && m.count == count && m.split == split && m.alignment == alignment && m.wrap == wrap {
		return
	}
	m.wrap = wrap
	m.first, m.open, m.count, m.split, m.alignment = &hunks[0], open, count, split, alignment
	startRow := func(h *gitHunk) int {
		if endings {
			return h.line
		}
		if p != nil {
			return p.changeRow(h)
		}
		if h == open {
			return h.line
		}
		return open.viewRow(h.line)
	}
	// The narrow scrollbar has no sampled texture. Keep the actual row
	// boundaries, even when the file is taller than the minimap texture.
	scrollbar := p != nil && m == &p.scrollMarks
	m.runs = m.runs[:0]
	var marks [mapRows]byte
	var tints [2][mapRows]byte
	n := min(count, mapRows)
	fill := func(row []byte, start, height int, kind byte) (int, int) {
		start, end := rows.view(m.folds.view(start)), rows.view(m.folds.view(start+height))
		lo, hi := mapSampleRange(start, end, count, n)
		for j := lo; j < hi; j++ {
			row[j] = kind
		}
		return lo, hi
	}
	for i := 0; i < len(hunks); {
		h := &hunks[i]
		start := startRow(h)
		height := h.added
		switch {
		case endings:
			height = max(1, h.added)
		case h == open:
			height = h.removed + 1 + h.added
		case split:
			height = p.changeHeight(h)
		case p != nil:
			height = h.removed
		}
		kind := byte(1)
		if endings {
			kind = 2
		} else if h.added == 0 {
			kind = 3
		} else if h.removed > 0 {
			kind = 2
		}
		var lo int
		if scrollbar {
			first, end := rows.view(start), rows.view(start+height)
			m.runs = append(m.runs, mapMark{first, end, kind})
			lo, _ = mapSampleRange(first, end, count, n)
		} else {
			lo, _ = fill(marks[:], start, height, kind)
			if split && endings {
				fill(tints[0][:], start, height, 2)
				if !p.stacked {
					fill(tints[1][:], start, height, 2)
				}
			} else if split {
				added, side := start, 1
				if p.stacked {
					added, side = start+h.removed, 0
				}
				if h.removed > 0 {
					fill(tints[0][:], start, h.removed, 3)
				}
				if h.added > 0 {
					fill(tints[side][:], added, h.added, 1)
				}
			}
		}
		i++
		if len(hunks) > mapRows {
			i += sort.Search(len(hunks)-i, func(j int) bool {
				lo2, _ := mapSampleRange(rows.view(m.folds.view(startRow(&hunks[i+j]))), 0, count, n)
				return lo2 > lo
			})
		}
	}
	if scrollbar {
		return
	}
	m.runs = markRuns(m.runs, marks[:n])
	for side := range tints {
		m.tints[side] = markRuns(m.tints[side][:0], tints[side][:n])
	}
}

// Problem reports and Git changes arrive independently. Cache the projected
// ranges until either the file's report or its display geometry changes.
type mapProblems struct {
	folds        *foldSet
	first        *lspbridge.Diagnostic
	open         *gitHunk
	split        *revisionAlignment
	rows         *visualRows
	count, lines int
	runs         []mapMark
}

func (a *app) updateMapProblems(count int, rows *visualRows) {
	m := &a.paneMap().problems
	d := a.mapDocument()
	if d == nil || d.readOnly || count < 1 {
		*m = mapProblems{}
		return
	}
	a.muteProblems()
	items := a.session.problems.shown[a.paneName(d)]
	if len(items) == 0 {
		*m = mapProblems{}
		return
	}
	open := a.changes.open
	var split *revisionAlignment
	if p := a.revision; p != nil && p.split {
		open, split = nil, p.revisionAlignment
	}
	lines := d.root.lines()
	if m.first == &items[0] && m.open == open && m.split == split && m.rows == rows && m.count == count && m.lines == lines {
		return
	}
	m.first, m.open, m.split, m.rows, m.count, m.lines = &items[0], open, split, rows, count, lines
	view := func(line int) int {
		if split != nil {
			return rows.view(split.rightRows.view(line))
		}
		return rows.view(m.folds.view(open.viewRow(line)))
	}
	n := min(count, mapRows)
	var marks [mapRows]byte
	// Problems are sorted errors first. Paint them last in shared samples.
	for i := len(items) - 1; i >= 0; i-- {
		r := items[i].Range
		first, last := r.Start.Line, r.End.Line
		if last > first && r.End.Character == 0 {
			last--
		}
		if first < 0 || last < first || last >= lines {
			continue
		}
		lo, hi := mapSampleRange(view(first), view(last+1), count, n)
		for j := lo; j < hi; j++ {
			marks[j] = byte(items[i].Severity)
		}
	}
	m.runs = markRuns(m.runs[:0], marks[:n])
}

// Invert mapKey.sample, which rounds down to the source line.
// If no sample shows the affected lines, keep the closest marker.
func mapSampleRange(start, end, count, samples int) (int, int) {
	if count <= 1 || samples <= 1 {
		return 0, 1
	}
	first := func(line int) int {
		return (line*(samples-1) + count - 2) / (count - 1)
	}
	lo, hi := first(start), first(end)
	if lo >= hi {
		lo = min(samples-1, (start*(samples-1)+(count-1)/2)/(count-1))
		hi = lo + 1
	}
	return lo, min(samples, hi)
}

func markRuns(runs []mapMark, marks []byte) []mapMark {
	for i := 0; i < len(marks); {
		j := i + 1
		for j < len(marks) && marks[j] == marks[i] {
			j++
		}
		if marks[i] != 0 {
			runs = append(runs, mapMark{i, j, marks[i]})
		}
		i = j
	}
	return runs
}

// The editor may have only a few measured rows after undo or reflow.
// Until the replacement texture arrives, paint and hit-test the existing
// one in its original coordinates. Never install old breaks in the editor.
func (a *app) displayedTrack(s scrollList, offset int) (scrollList, int, *wrapIndex) {
	m := a.paneMap()
	if !s.minimap || a.handlers != &wrappedEditor || m.rows == nil || m.doc != a.mapDocument() ||
		(m.have.split != nil) != (a.revision != nil && a.revision.split) {
		return s, offset, nil
	}
	live := &a.wrapGrid().index
	if live.rows == m.rows {
		return s, offset, nil
	}
	s.count = m.rows.view(m.have.count)
	return s, live.mapOffset(offset, s.stride, wrapIndex{rows: m.rows}), live
}

// Preserve the source line, continuation and partial row in either direction.
func (w wrapIndex) mapOffset(px, stride int, dst wrapIndex) int {
	base, sub := w.source(px / stride)
	first := dst.view(base)
	return min(first+sub, dst.view(base+1)-1)*stride + px%stride
}

func (a *app) resizingEditor() bool {
	if a.session != nil && a.groups != nil && a.groups.resize != nil {
		return true
	}
	switch a.drag {
	case "split", "webResize", "corner":
		return true
	}
	return a.painter != nil && a.win != nil && !a.win.resizeUntil.IsZero()
}

func (a *app) drawMinimap(s scrollList) {
	s, offset, pending := a.displayedTrack(s, s.offset())
	top, thumb := s.thumbAt(offset)
	p := a.mapPanel(s)
	if p.w == 0 || p.h < 10 {
		return
	}
	m := a.paneMap()
	a.editorShadow(p, -1, 1)
	a.fill(p.x, p.y, p.w, p.h, a.bg)
	// Draw the handle behind the code so visible lines keep their full color.
	if thumb > 0 {
		drag := a.passive == nil && a.drag == "minimap"
		active := drag || p.has(a.mx, a.my) && !a.editorSeparatorAt(a.mx, a.my)
		alpha := uint8(224)
		if drag {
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
	split := a.revision != nil && a.revision.split
	// Stacked versions are drawn as one column, like the editor.
	panes := split && !a.revision.stacked
	wrapped := a.handlers == &wrappedEditor
	ready := a.mapReady()
	// Keep the last marks with their texture during a layout change.
	marked := !wrapped || ready
	if marked && pending == nil {
		var rows wrapIndex
		if wrapped {
			rows.rows = m.rows
		}
		var folds *foldSet
		if a.revision == nil && a.changes.open == nil {
			folds = a.doc().folds
		}
		if m.marks.folds != folds {
			m.marks = mapMarks{folds: folds}
		}
		if m.problems.folds != folds {
			m.problems = mapProblems{folds: folds}
		}
		m.marks.update(&a.changes, a.revision, s.count, rows)
		a.updateMapProblems(s.count, rows.rows)
	}
	n := min(s.count, mapRows)
	if past {
		n--
	}
	if split && marked {
		// Tint changed lines behind their text, like the editor.
		if panes {
			half := p.w / 2
			a.drawMapTints(box{p.x, p.y, half, p.h}, m.marks.tints[0], n, span)
			a.drawMapTints(box{p.x + half, p.y, p.w - half, p.h}, m.marks.tints[1], n, span)
		} else {
			a.drawMapTints(p, m.marks.tints[0], n, span)
		}
	}
	grid := a.markerGrid(p, n, span)
	if ready {
		b := a.rect(box{p.x + 6, p.y, p.w - 12, span})
		// Always fit the complete texture. The panel height changes the
		// spacing between samples, never which lines are displayed.
		samples := min(m.have.count, mapRows)
		if wrapped {
			samples = m.samples
		}
		cols := clamp(b.w, 1, mapCols)
		if panes {
			// Scale the entire pair, even at the narrowest minimap width.
			cols = mapCols
			a.leftLine(p.x+p.w/2, p.y, p.h, a.border)
		}
		if past && samples > 1 {
			// The final stroke starts at the end of the thumb's travel.
			samples = -samples
		}
		// Pack stroke height, texture offset and column count for vertexShader.
		tint := ink(a.px(1)<<24 | m.slot*mapCols<<8 | cols)
		a.list = append(a.list, quad{uint16(b.x), uint16(b.y), uint16(b.w), uint16(b.h), -2, int16(samples), tint})
	}
	// Keep 60% of the text contrast outside the viewport. Markers draw on top.
	if thumb > 0 {
		fade := a.bg.opacity(102)
		bottom := top + thumb
		a.fill(p.x, p.y, p.w, top-p.y, fade)
		a.fill(p.x, bottom, p.w, p.y+p.h-bottom, fade)
	}
	if marked {
		// Two-pixel strokes can overlap even when their samples differ.
		for _, severity := range []int{lspbridge.Warning, lspbridge.Error} {
			for _, mark := range m.problems.runs {
				if int(mark.kind) == severity {
					a.drawMapMark(p, p.x+p.w-4, mark, grid, a.diagnosticColor(severity))
				}
			}
		}
		a.drawChangeMarks(p, m.marks.runs, grid)
	}
}

// Keep change locations beside the narrow scrollbar when the overview
// collapses. Never project markers from partial viewport measurements.
func (a *app) drawSplitMarks(s scrollList, p *revisionPreview) {
	var rows wrapIndex
	if a.handlers == &wrappedEditor {
		rows.rows = a.wrapGrid().index.rows
		if rows.rows == nil {
			return
		}
		s.count = rows.view(p.rowCount())
	}
	_, thumb := s.thumb()
	if thumb == 0 || s.count < 2 {
		return
	}
	track := a.scrollTrack(s)
	bottom := track.top + track.height
	if s.scrollPastEnd && s.minimumThumb() {
		// A minimum-size thumb stops short of the proportional endpoint.
		track.height = a.px(s.top()+s.height-s.arrowHeight()-thumb) - track.top
		track.extent = s.limit()
	}
	p.scrollMarks.update(&a.changes, p, s.count, rows)
	x := a.editorEdge() - scrollW + 1
	stroke := max(2, a.px(2))
	for _, mark := range p.scrollMarks.runs {
		y := min(bottom-stroke, track.at(s.pad+mark.start*s.stride))
		end := min(bottom, max(y+stroke, track.at(s.pad+mark.end*s.stride)))
		a.emit(a.px(x), y, a.px(x+3)-a.px(x), end-y, -1, 0, a.changeMarkColor(mark))
	}
}

func (a *app) drawMapTints(p box, tints []mapMark, n, span int) {
	for _, tint := range tints {
		color := a.gitNew
		if tint.kind == 2 {
			color = a.gitChanged
		} else if tint.kind == 3 {
			color = a.red
		}
		y := min(p.h-1, tint.start*span/n)
		end := min(p.h, tint.end*span/n)
		a.fill(p.x, p.y+y, p.w, max(1, end-y), color.opacity(80))
	}
}

func (a *app) changeMarkColor(mark mapMark) ink {
	switch mark.kind {
	case 3:
		return a.red
	case 2:
		return a.gitChanged
	}
	return a.gitNew
}

func (a *app) drawChangeMarks(p box, marks []mapMark, grid mapMarkerGrid) {
	for _, mark := range marks {
		a.drawMapMark(p, p.x+1, mark, grid, a.changeMarkColor(mark))
	}
}

// Snap markers to sample starts in device pixels. They keep their full
// stroke height even when several rows of text share a pixel.
type mapMarkerGrid struct {
	intervals, height int
}

func (a *app) markerGrid(p box, intervals, span int) mapMarkerGrid {
	return mapMarkerGrid{intervals, a.px(p.y+span) - a.px(p.y)}
}

func (g mapMarkerGrid) stroke(row int) int {
	return (row*g.height + g.intervals/2) / max(1, g.intervals)
}

func (a *app) drawMapMark(p box, x int, mark mapMark, grid mapMarkerGrid, color ink) {
	b := a.rect(p)
	stroke := max(2, a.px(2))
	y := min(b.h-stroke, grid.stroke(mark.start))
	end := min(b.h, grid.stroke(mark.end-1)+stroke)
	a.emit(a.px(x), b.y+y, a.px(x+3)-a.px(x), end-y, -1, 0, color)
}
