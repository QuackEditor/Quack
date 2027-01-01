package main

import (
	"bytes"
	"context"
	"sort"
	"time"
	"unicode/utf8"
)

const (
	minMapWidth  = 64
	maxMapWidth  = 176
	mapCols      = 100
	mapRows      = 1024
	mapStride    = mapCols * 4
	mapPaneBytes = (mapCols/2 - 2) * 4 // two clear cells next to the divider
	mapPrefix    = 192
)

// A key describes immutable inputs only. Wrapped maps depend on pane
// widths, but never on the viewport or which lines have been visited.
type mapKey struct {
	root, before *tree
	folds        *foldSet
	hunk         gitHunk
	split        *revisionAlignment
	beforeSize   int
	palette      *palette
	kind         syntaxKind
	size, count  int
	rowsOnly     bool        // collapsed overview with wrapped comparison markers
	wrap         *wrapLayout // identity only, the worker gets a private layout
}

// In split view the draft owns edit tracking for the shared overview.
// Changing keyboard focus must not invalidate either half of the texture.
func (a *app) mapDocument() *document {
	if p := a.revision; p != nil && p.split && p.old != nil {
		return p.draft
	}
	return a.doc()
}

func (a *app) mapKey(d *document) mapKey {
	kind, _ := d.languageFor(a.paneName(d))
	k := mapKey{root: d.root, palette: a.palette, kind: kind, size: d.indent.size(), count: d.root.lines()}
	if p := a.revision; p != nil {
		k.count = p.rowCount()
		if p.split {
			k.split, k.before, k.beforeSize = p.revisionAlignment, p.old.root, p.old.indent.size()
		} else if h := p.open; h != nil {
			// Here the inserted rows are the draft underneath the old lines.
			k.hunk = gitHunk{line: h.old + h.removed, removed: h.added, offset: h.line}
			k.before, k.beforeSize = p.draft.root, p.draft.indent.size()
		}
	} else if h := a.changes.open; h != nil {
		k.hunk, k.before = *h, a.changes.before
		k.beforeSize = k.size
		k.count += h.removed + 1
	} else if d.folds != nil {
		k.folds = d.folds
		k.count = d.folds.view(k.count)
	}
	if a.handlers == &wrappedEditor {
		k.wrap = a.wrapGrid()
		k.rowsOnly = k.split != nil && a.mapWidth() == 0
	}
	return k
}

// The common typing path only invalidates a few lines. Changing the line
// count can move every sample, so invalidate the bounded overview instead.
type mapEdits struct {
	base       *tree
	first, end int
}

func (d *document) trackMapEdit(old *tree, ops []change) {
	r := d.mapEdits
	if r == nil {
		return
	}
	if old.lines() != d.root.lines() {
		d.mapEdits = nil
		return
	}
	if r.end == 0 {
		r.base = old
	}
	first := old.prefix(ops[0].a).lines
	end := old.prefix(ops[len(ops)-1].b).lines + 1
	// A sparse lookup rounds down by up to step-1 lines. A sample just
	// after the edit can therefore still be showing the edited line.
	if d.src != nil && d.src.samples != nil {
		end += d.src.samples.step - 1
	}
	if r.end == 0 || first < r.first {
		r.first = first
	}
	r.end = max(r.end, end)
}

func (k mapKey) sample(y int) int {
	return y * (k.count - 1) / max(1, min(k.count, mapRows)-1)
}

func (k mapKey) dirtyRows(previous mapKey, edits *mapEdits) (int, int) {
	// Another view may have finished a newer wrapped map and restarted
	// edit tracking while this one was still rendering the old snapshot.
	if edits != nil && edits.base != previous.root {
		edits = nil
	}
	previous.root = k.root
	full := k != previous || edits == nil || edits.end == 0 || k.hunk != (gitHunk{})
	if k.wrap != nil {
		// If a break shifted the following rows, the worker must finish
		// counting before it knows how many samples to draw.
		if full || k.wrap.index.rows == nil || k.wrap.giant {
			return 0, mapRows
		}
		k.count = k.wrap.index.view(k.count)
	}
	n := min(k.count, mapRows)
	if full {
		return 0, n
	}
	lo, hi := k.folds.view(edits.first), k.folds.view(edits.end)
	if k.split != nil {
		lo, hi = k.split.rightRows.view(lo), k.split.rightRows.view(hi)
	}
	if k.wrap != nil {
		lo, hi = k.wrap.index.view(lo), k.wrap.index.view(hi)
	}
	first := sort.Search(n, func(y int) bool { return k.sample(y) >= lo })
	end := sort.Search(n, func(y int) bool { return k.sample(y) >= hi })
	return first, end
}

// Keep the final line start and at most 2,048 regularly spaced offsets.
// Halve the sample density whenever the table fills up. This piggybacks
// on the existing newline scan without a second file pass.
type lineSamples struct {
	starts []int
	step   int
	last   int
}

func (s *lineSamples) add(at int) {
	if len(s.starts) == cap(s.starts) {
		all := s.starts
		s.starts = all[:len(all)/2]
		for i := range s.starts {
			s.starts[i] = all[2*i]
		}
		s.step *= 2
	}
	s.starts = append(s.starts, at)
}

func mapBuffer(rows int, pixels []byte) []byte {
	n := rows * mapStride
	if cap(pixels) < n {
		pixels = make([]byte, n)
	} else {
		pixels = pixels[:n]
		clear(pixels)
	}
	return pixels
}

func (k mapKey) raster(ctx context.Context, first, end int, pixels []byte) []byte {
	pixels = mapBuffer(end-first, pixels)
	var buf [mapPrefix]byte
	for y := first; y < end; y++ {
		if ctx.Err() != nil {
			return pixels[:0]
		}
		row := pixels[(y-first)*mapStride : (y-first+1)*mapStride]
		line := k.sample(y)
		if k.split != nil && k.split.stacked {
			t, gaps, size := k.root, k.split.rightRows, k.size
			if !gaps.has(line) {
				t, gaps, size = k.before, k.split.leftRows, k.beforeSize
			}
			if !k.paintSample(row, t, gaps, line, size, buf[:]) {
				return nil
			}
			continue
		}
		if k.split != nil {
			if !k.paintSample(row[:mapPaneBytes], k.before, k.split.leftRows, line, k.beforeSize, buf[:]) ||
				!k.paintSample(row[mapStride-mapPaneBytes:], k.root, k.split.rightRows, line, k.size, buf[:]) {
				return nil
			}
			continue
		}
		line = k.folds.source(line)
		t, size := k.root, k.size
		h := k.hunk
		if h != (gitHunk{}) && line >= h.line {
			if line == h.line {
				continue
			}
			if line <= h.line+h.removed {
				t, line, size = k.before, h.offset+line-h.line-1, k.beforeSize
			} else {
				line -= 1 + h.removed
			}
		}
		if !k.paintSample(row, t, nil, line, size, buf[:]) {
			return nil
		}
	}
	return pixels
}

func (k *mapKey) paintSample(row []byte, t *tree, gaps lineGaps, y, size int, buf []byte) bool {
	line := y
	if len(gaps) != 0 {
		line = gaps.source(y)
		if gaps.view(line) != y {
			return true // alignment padding
		}
	}
	if line >= t.lines() {
		return true
	}
	at := t.lineOffset(line, true)
	var b []byte
	if t.len() > initialPages*pageSize {
		// Do not evict the editor's hot pages for scattered samples.
		b = buf[:min(len(buf), t.len()-at)]
		if readWindow(t, at, b) != nil {
			return false
		}
	} else {
		b = t.read(at, at+mapPrefix)
	}
	b, _, _ = bytes.Cut(b, []byte{'\n'})
	k.paintLine(row, b, size, 0, len(b))
	return true
}

// Each sample is lexed independently. Do not recover multiline syntax
// state by scanning the omitted lines between samples.
func (k *mapKey) paintLine(row, b []byte, size, from, to int) {
	state := syntax{kind: k.kind}
	cols := len(row) / 4
	x := 0
	start := true
	paints := k.palette.syntaxColors()
	for len(b) > 0 && to > 0 && x < cols {
		n, role := state.next(&syntaxRoles, b, start)
		color := paints[role]
		start = false
		token := b[min(n, from):min(n, to)]
		from, to = max(0, from-n), to-n
		b = b[n:]
		for len(token) > 0 && x < cols {
			r, l := utf8.DecodeRune(token)
			token = token[l:]
			if r == '\t' {
				x += size
				continue
			}
			if r > ' ' {
				p := row[x*4:]
				p[0], p[1], p[2], p[3] = byte(color>>16), byte(color>>8), byte(color), 204
				if r < 128 && !ident(byte(r)) && !digit(byte(r)) {
					p[3] = 125
				}
			}
			x++
		}
	}
}

type mapResult struct {
	pixels []byte
	layout *wrapLayout
}

type minimap struct {
	slot       int
	marks      mapMarks
	problems   mapProblems
	doc        *document
	want, have mapKey
	due        time.Time
	cancel     context.CancelFunc
	result     chan mapResult
	spare      []byte
	first      int
	rows       *visualRows // immutable geometry of the uploaded texture
	samples    int         // visual samples in a wrapped texture
}

func (m *minimap) stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.cancel, m.result, m.due = nil, nil, time.Time{}
}

func (a *app) stopMinimaps() {
	a.minimap.stop()
	if d := a.minimap.doc; d != nil {
		d.mapEdits = nil
	}
	for i := range a.extraMaps {
		a.extraMaps[i].stop()
		if d := a.extraMaps[i].doc; d != nil {
			d.mapEdits = nil
		}
	}
	a.extraMaps = nil
}

func (a *app) paneMap() *minimap {
	if g := a.paneGroup(); g != nil && g.mapSlot > 0 && g.mapSlot <= len(a.extraMaps) {
		return &a.extraMaps[g.mapSlot-1]
	}
	return &a.minimap
}

// Keep slots in layout order so changing keyboard focus costs no uploads.
// Plain views of the same draft use identical samples, even at different
// widths. Wrapped views each need their own measured line breaks.
func (a *app) mapGroups() []*editorGroup {
	if !a.grouped() || !a.prefs.Minimap {
		return nil
	}
	a.layoutGroups()
	gs := a.groups
	clear(gs.maps)
	gs.maps = gs.maps[:0]
	gs.root.each(func(g *editorGroup) {
		g.mapSlot = 0
		t := g.selected
		if g.area.w == 0 || t.doc == nil || t.doc.binary() {
			return
		}
		if t.doc.folds == nil && !t.hasParkedFolds() && !a.wrapFor(t.Name, t.doc) && (t != a.current() || a.changes.open == nil) {
			for i, other := range gs.maps {
				if other.selected == t {
					g.mapSlot = i
					// The narrower view may have collapsed to a scrollbar.
					if g.area.w > other.area.w {
						gs.maps[i] = g
					}
					return
				}
			}
		}
		g.mapSlot = len(gs.maps)
		gs.maps = append(gs.maps, g)
	})
	return gs.maps
}

// The texture matches the document and layout on screen, though it can lag
// behind the latest edits.
func (a *app) mapReady() bool {
	m := a.paneMap()
	split := a.revision != nil && a.revision.split
	return m.doc == a.mapDocument() && m.have.palette != nil && !m.have.rowsOnly && (m.have.split != nil) == split &&
		(!split || m.have.split.stacked == a.revision.stacked) && (m.have.wrap != nil) == (a.handlers == &wrappedEditor)
}

func (a *app) pollMinimap(now time.Time) {
	if a.contentPending() {
		return // the previous content is still on screen with this texture
	}
	// A comparison that just arrived has yet to choose Unified or Split.
	// Drawing would choose too late, with nothing left to wake the window.
	a.bindEditor()
	groups := a.mapGroups()
	if extra := max(0, len(groups)-1); extra != len(a.extraMaps) {
		// Resizing the texture invalidates every slot, including the first.
		a.stopMinimaps()
		a.minimap = minimap{spare: a.minimap.spare}
		a.extraMaps = make([]minimap, extra)
		for i := range a.extraMaps {
			a.extraMaps[i].slot = i + 1
		}
	}
	a.waitForMap(now)
	if len(groups) == 0 {
		a.pollPaneMap(now)
		return
	}
	for _, g := range groups {
		if g == a.groups.focus {
			a.pollPaneMap(now)
		} else {
			a.withGroup(g, func(*document) { a.pollPaneMap(now) })
		}
	}
}

func (a *app) pollPaneMap(now time.Time) {
	m, d := a.paneMap(), a.mapDocument()
	// A temporary collapse during a drag shouldn't discard the texture.
	if a.resizingEditor() && a.prefs.Minimap && a.mapReady() && a.mapWidth() == 0 {
		return
	}
	// A narrow wrapped diff still needs the complete visual row index
	// for its scrollbar. Skip both rasterization and texture upload.
	p := a.revision
	needRows := a.prefs.Minimap && !a.zen && p != nil && p.split && p.old != nil && a.handlers == &wrappedEditor
	disabled := d == nil || a.mapWidth() == 0 && !needRows || d.src != nil && d.src.ready != nil
	if disabled || m.doc != d {
		m.stop()
		if m.doc != nil {
			m.doc.mapEdits = nil
		}
		*m = minimap{spare: m.spare, slot: m.slot}
		if disabled {
			m.spare = nil
		}
	}
	if disabled {
		return
	}
	k := a.mapKey(d)
	if k.rowsOnly && a.resizingEditor() {
		return
	}
	if a.resizingEditor() && k.wrap != nil && a.mapReady() {
		// The editor still reflows. Keep the old track and its visual rows
		// together instead of counting the whole file at each new width.
		previous := m.have
		previous.wrap = k.wrap
		if previous == k {
			return
		}
	}
	if m.want != k {
		// Let the previous worker return its buffer before starting another.
		// A cancelled job must never replace a more recent texture.
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.doc, m.want = d, k
		m.due = now
		if m.have.palette != nil && m.have.root != k.root {
			m.due = now.Add(65 * time.Millisecond)
		}
	}
	if m.result != nil {
		select {
		case out := <-m.result:
			pixels := out.pixels
			m.result = nil
			m.spare = pixels[:0]
			if m.cancel != nil {
				m.stop()
				if k.rowsOnly && out.layout != nil {
					a.installMapLayout(out.layout)
					m.have, m.rows, m.spare = k, nil, nil
					d.mapEdits = nil
					a.paint = true
				} else if len(pixels) > 0 {
					if a.win != nil && a.win.handle != nil {
						a.win.uploadMap(m.slot, 1+len(a.extraMaps), m.first, pixels)
					}
					m.rows = nil
					if out.layout != nil {
						m.rows = out.layout.index.rows
						m.samples = min(m.rows.view(k.count), mapRows)
						a.installMapLayout(out.layout)
					}
					m.have = k
					d.mapEdits = &mapEdits{}
					a.paint = true
				}
			}
		default:
			return
		}
	}
	if !m.due.IsZero() && !now.Before(m.due) {
		m.due = time.Time{}
		first, end := k.dirtyRows(m.have, d.mapEdits)
		if k == m.have || first == end {
			m.have = k
			d.mapEdits = &mapEdits{}
			return
		}
		var layout *wrapLayout
		if k.wrap != nil {
			layout = k.wrap.mapLayout()
		}
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan mapResult, 1)
		m.cancel, m.result, m.first = cancel, result, first
		buf := m.spare
		m.spare = nil
		go func() {
			if k.rowsOnly {
				buf = nil
				if layout.index.rows == nil && !layout.mapRows(ctx, k.count) {
					layout = nil
				}
			} else if layout != nil {
				buf = k.rasterWrapped(ctx, layout, first, end, buf)
			} else {
				buf = k.raster(ctx, first, end, buf)
			}
			result <- mapResult{buf, layout}
		}()
	}
}
