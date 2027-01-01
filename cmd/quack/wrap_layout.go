package main

// The index belongs to the view. A revision owns one shared index for its
// two panes, independent of any layout attached to the live document.
type wrapKey struct {
	roots           [2]*tree
	rules           [2]wrapRules
	alignment       *revisionAlignment
	folds           *foldSet
	open            *gitHunk
	revision, split bool
}

type wrapLayout struct {
	wrapKey
	index      wrapIndex
	giant      bool
	patch      []reviewLine
	pos, saved position
	measured   []wrapRange
	previous   map[int]bool
	goals      []wrapGoal
	focus      int
}

type wrapRange struct{ lo, hi int }
type wrapGoal struct{ at, x int }

func (a *app) wrapSide() int {
	if p := a.revision; p != nil && p.right {
		return 1
	}
	return 0
}

func (a *app) wrapGrid() *wrapLayout {
	d := a.doc()
	ref := &d.wrap
	k := wrapKey{open: a.changes.open}
	if a.revision == nil && k.open == nil {
		k.folds = d.folds
	}
	if k.open != nil {
		k.roots[1] = a.changes.before
	}
	padding := 2
	if a.mapWidth() > 0 {
		padding += 5
	}
	pane := func(side int, d *document, width int) {
		kind, _ := d.languageFor(a.paneName(d))
		k.roots[side] = d.root
		cols := max(1, (width-a.documentGutter(d)-padding)/max(1, a.cw))
		k.rules[side] = wrapRules{cols: cols, tab: d.indent.size(), code: !kind.prose()}
	}
	if p := a.revision; p != nil {
		ref = &p.wrap
		k.revision, k.split, k.alignment, k.open = true, p.split, p.revisionAlignment, p.open
		edge, right := a.revisionPane(false)
		pane(0, p.old, right-edge)
		if p.split || p.open != nil {
			edge, right = a.revisionPane(true)
			pane(1, p.draft, right-edge)
			if p.split && !p.stacked {
				// Leave a cell by the divider and break unchanged text at
				// the same column even when line-number gutters differ.
				cols := max(1, min(k.rules[0].cols, k.rules[1].cols)-1)
				k.rules[0].cols, k.rules[1].cols = cols, cols
			}
		}
	} else {
		pane(0, d, a.editorRight()-a.editorLeft())
	}
	if *ref == nil || (*ref).wrapKey != k {
		old := *ref
		w := &wrapLayout{wrapKey: k, saved: -1}
		*ref = w
		if old != nil && old.folds == k.folds && old.roots != k.roots && !k.revision && old.open == nil && k.open == nil && old.saved == d.row {
			// The persisted source position omits the continuation number.
			// Keep it across undo/redo when the restored line is still tall.
			base, sub := old.index.source(int(old.pos))
			if sub > 0 && base == int(d.row) && base < d.root.lines() {
				w.ensure(base, base+1)
				w.saved = d.row
				w.pos = d.row + position(min(sub, w.index.view(base+1)-base-1))
			}
		}
		if old != nil && old.folds == k.folds && old.roots == k.roots && old.alignment == k.alignment && old.open == k.open && old.split == k.split {
			// Pin the first visible byte during a resize, including the fractional
			// row offset. Invalidated layouts in other tabs stay untouched.
			side := a.wrapSide()
			anchor := old.segment(int(old.pos), side)
			if anchor.valid && !anchor.virtual {
				row, ready := a.wrapPosition(w, anchor.from)
				if ready {
					w.saved = old.saved
					w.pos = position(row) + old.pos - position(int(old.pos))
				} else if a.wrapWork == nil {
					a.wrapWork = &wrapRequest{doc: d, version: d.version, at: anchor.from, restore: true, fraction: old.pos - position(int(old.pos))}
				}
			}
		}
	}
	if (*ref).focus != a.wrapSide() {
		(*ref).focus = a.wrapSide()
		(*ref).previous, (*ref).goals = nil, nil
	}
	return *ref
}

// A source can be an ordinary row, a virtual row of removed/added text,
// or an alignment gap (nil tree). Only ordinary rows are editable.
type wrapSource struct {
	t              *tree
	line           int
	virtual, valid bool
}

func (k *wrapKey) source(base, side int) wrapSource {
	line := k.folds.source(base)
	if k.revision && k.split {
		gaps := k.alignment.leftRows
		if side == 1 {
			gaps = k.alignment.rightRows
		}
		line = gaps.source(base)
		if gaps.view(line) != base {
			return wrapSource{}
		}
	} else if h := k.open; h != nil {
		header, extra, start := h.line, h.removed, h.offset
		if k.revision {
			header, extra, start = h.old+h.removed, h.added, h.line
		}
		if base == header {
			return wrapSource{}
		}
		if base > header {
			if base <= header+extra {
				return wrapSource{k.roots[1], start + base - header - 1, true, true}
			}
			line -= extra + 1
		}
	}
	if line < 0 || line >= k.roots[side].lines() {
		return wrapSource{}
	}
	return wrapSource{k.roots[side], line, false, true}
}

func (w *wrapLayout) measure(base int) {
	if w.patch != nil {
		w.measurePatch(base)
		return
	}
	b := wrapBand{base: base}
	for side, r := range w.rules {
		if side == 1 && !w.split {
			break
		}
		// A mapped giant line already has complete checkpoints, even if
		// none of its rows were sampled for the texture.
		if w.giant {
			if l := w.breaks(base, side); l != nil && l.stride > 1 && l.complete() {
				b.side[side] = l
				continue
			}
		}
		src := w.source(base, side)
		if t := src.t; t != nil {
			b.side[side] = measureWrap(t, t.start(src.line), t.end(src.line), r)
		}
	}
	if b.side != [2]*wrapBreaks{} {
		w.index.put(b)
	}
}

// Remember even short lines with one range per contiguous visited area.
// Return the whole measured range containing the requested lines.
func (w *wrapLayout) ensure(lo, hi int) wrapRange {
	lo = max(0, lo)
	if hi <= lo {
		return wrapRange{}
	}
	i := 0
	for i < len(w.measured) && w.measured[i].hi < lo {
		i++
	}
	next, j := lo, i
	for j < len(w.measured) && w.measured[j].lo <= hi {
		span := w.measured[j]
		if span.lo <= lo && span.hi >= hi {
			return span
		}
		for ; next < span.lo; next++ {
			w.measure(next)
		}
		next = max(next, span.hi)
		lo = min(lo, span.lo)
		hi = max(hi, span.hi)
		j++
	}
	for ; next < hi; next++ {
		w.measure(next)
	}
	if j == i {
		w.measured = append(w.measured, wrapRange{})
		copy(w.measured[i+1:], w.measured[i:])
	} else if j > i+1 {
		w.measured = w.measured[:i+1+copy(w.measured[i+1:], w.measured[j:])]
	}
	w.measured[i] = wrapRange{lo, hi}
	return w.measured[i]
}

func (w *wrapLayout) breaks(base, side int) *wrapBreaks {
	if b := w.index.get(base); b != nil {
		return b.side[side]
	}
	return nil
}

// Keep the persisted scroll coordinate in source rows. When newly measured
// rows appear above the viewport, keep the same text under the pointer.
func (a *app) wrappedEditorList() scrollList {
	s := a.plainEditorList()
	w := a.wrapGrid()
	if w.saved != *s.pos {
		w.pos = position(w.index.view(int(*s.pos))) + *s.pos - position(int(*s.pos))
	}
	base, sub := w.index.source(int(w.pos))
	n := s.pageRows() + 3
	w.ensureViewport(base, sub, n, s.count)
	// When scrolling into the final measured block, extend it before the
	// viewport can cross the unfinished boundary into the next source line.
	w.extend(base, sub+2*n)
	offset := position(w.index.view(base) + sub - int(w.pos))
	w.pos += offset
	if m := s.motion; m != nil && m.pos == &w.pos {
		m.target += float64(offset) * float64(s.stride)
	}
	w.saved = position(base) + (w.pos - position(int(w.pos)))
	*s.pos = w.saved
	s.pos = &w.pos
	s.count = w.index.view(s.count)
	return s
}

// Keep a page of overscan in each direction, in visual rows. On a new
// width a single paragraph can already cover the entire viewport.
func (w *wrapLayout) ensureViewport(base, sub, page, count int) {
	if w.index.rows != nil {
		// Once the minimap has counted the file, both ends are known.
		row := w.index.view(base) + sub
		lo, _ := w.index.source(max(0, row-page))
		hi, _ := w.index.source(row + 2*page - 1)
		w.ensure(lo, min(count, hi+1))
		return
	}
	if base < 0 || base >= count {
		w.ensure(base-page, min(count, base+2*page))
		return
	}
	span := w.ensure(base, base+1)
	for span.lo > 0 && w.index.view(base)+sub-w.index.view(span.lo) < page {
		span = w.ensure(span.lo-1, span.lo)
	}
	end := w.index.view(base) + sub + 2*page
	for span.hi < count && w.index.view(span.hi) < end {
		span = w.ensure(span.hi, span.hi+1)
	}
}

func (a *app) wrappedEditorColumns() scrollList {
	return scrollList{pos: &a.doc().col, stride: a.cw, height: 1, motion: &a.horizontal}
}
func (a *app) wrappedViewRow(line int) int { return a.wrapGrid().index.view(a.plainViewRow(line)) }
func (a *app) wrappedSourceLine(row int) int {
	base, _ := a.wrapGrid().index.source(row)
	return a.plainSourceLine(base)
}
func (a *app) baseRow(row int) int {
	if a.handlers == &wrappedEditor {
		row, _ = a.wrapGrid().index.source(row)
	}
	return row
}
func (a *app) visualRow(base int) int {
	if a.handlers == &wrappedEditor {
		return a.wrapGrid().index.view(base)
	}
	return base
}

type wrapSegment struct {
	wrapSource
	base, sub, left, end, from, to, indent, size int
}

func (w *wrapLayout) segment(row, side int) wrapSegment {
	base, sub := w.index.source(row)
	s := wrapSegment{wrapSource: w.source(base, side), base: base, sub: sub, size: w.rules[side].tab}
	if !s.valid {
		return s
	}
	s.left, s.end = s.t.start(s.line), s.t.end(s.line)
	s.from, s.to = s.left, s.end
	if l := w.breaks(base, side); l != nil {
		if sub < l.rows {
			s.from, s.to = l.at(s.t, s.left, sub), l.at(s.t, s.left, sub+1)
			s.indent = l.pad(sub)
			return s
		}
	} else if sub == 0 {
		return s
	}
	s.t, s.valid = nil, false // padding beside a taller row in the other pane
	return s
}

func (s wrapSegment) cells(at int) int {
	if s.t.byteColumns(s.size) {
		return at - s.from
	}
	return s.t.prefix(at).cells(s.size) - s.t.prefix(s.from).cells(s.size)
}
func (s wrapSegment) rtl() hebrewRuns {
	if s.t != nil && s.t.widths.mayHaveUnicode {
		return hebrewLayout(s.t.read(s.from, s.to), s.size)
	}
	return nil
}
func (s wrapSegment) column(x int) int { return s.rtl().edge(max(0, x-s.indent)) - s.cells(s.left) }
func (s wrapSegment) hit(x int) int {
	return clamp(s.t.offset(s.line, s.column(x), s.size), s.from, s.to)
}
func (s wrapSegment) contains(pos int, previous bool) bool {
	return pos >= s.from && pos <= s.to && (pos != s.from || s.from == s.left || !previous) && (pos != s.to || s.to == s.end || previous)
}
func (w *wrapLayout) affinity(s wrapSegment, at int) {
	if at == s.to && at < s.end {
		if w.previous == nil {
			w.previous = make(map[int]bool)
		}
		w.previous[at] = true
	} else {
		delete(w.previous, at)
	}
}

func (a *app) wrapPosition(w *wrapLayout, at int) (int, bool) {
	t := a.doc().root
	line := t.prefix(at).lines
	base := a.plainViewRow(line)
	w.ensure(base, base+1)
	l := w.breaks(base, a.wrapSide())
	left := t.start(line)
	if l != nil && !l.complete() && at-left >= l.through {
		return base, false
	}
	return w.index.view(base) + l.locate(t, left, at, w.previous[at]), true
}

// A normal keystroke changes one band. Preserve measured lines on both
// sides of it, and keep the unchanged prefix of an unusually long line.
func (w *wrapLayout) edited(old, next *tree, ops []change) {
	if w.folds != nil || w.roots[0] != old || w.open != nil || len(ops) != 1 || old.lines() != next.lines() {
		return
	}
	op := ops[0]
	base := old.prefix(op.a).lines
	if op.a != op.b && old.prefix(op.b).lines != base {
		return
	}
	if w.index.rows != nil {
		// An offscreen edit may not yet have a local break cache.
		w.ensure(base, base+1)
		anchor, sub := w.index.source(int(w.pos))
		height := w.index.view(base+1) - w.index.view(base)
		defer func() {
			l := w.breaks(base, 0)
			if l == nil && height == 1 || l != nil && l.complete() && l.rows == height {
				return
			}
			w.index.rows = nil
			w.pos += position(w.index.view(anchor) + sub - int(w.pos))
		}()
	}
	w.roots[0] = next
	w.previous, w.goals = nil, nil
	// A change outside the visited ranges needs no measurement yet.
	if w.breaks(base, 0) == nil {
		for _, span := range w.measured {
			if span.lo <= base && base < span.hi {
				w.measure(base)
				break
			}
		}
		return
	}
	left, end := next.start(base), next.end(base)
	l := w.breaks(base, 0)
	if l != nil && l.stride > 1 && op.a-left > w.rules[0].cols {
		// A break can depend on the following word up to one row ahead.
		safe := op.a - left - (w.rules[0].cols+1)*maxEmojiBytes
		n := len(l.marks)
		for n > 0 && l.marks[n-1] > safe {
			n--
		}
		if n > 1 {
			l.rows, l.through, l.length = (n-1)*l.stride, l.marks[n-1], end-left
			l.marks = l.marks[:n-1]
			l.advance(next, left)
			w.index.put(wrapBand{base: base, side: [2]*wrapBreaks{l, nil}})
			return
		}
	}
	w.index.put(wrapBand{base: base, side: [2]*wrapBreaks{measureWrap(next, left, end, w.rules[0]), nil}})
}

func (w *wrapLayout) extend(base, through int) {
	b := w.index.get(base)
	if b == nil {
		return
	}
	for side, l := range b.side {
		if l != nil && !l.complete() && through >= l.rows {
			src := w.source(base, side)
			l.advance(src.t, src.t.start(src.line))
			w.index.put(*b)
		}
	}
}
