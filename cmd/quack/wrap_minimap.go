package main

import (
	"bytes"
	"context"
	"sort"
)

// Keep the sparse break cache for hit testing. Once the minimap worker has
// counted the whole file, all scrolling uses the same visual row numbers as
// the texture, even in areas the editor has never visited.
type wrapIndex struct {
	wrapBands
	rows    *visualRows
	version int // changes with each measured line
}

func (w *wrapIndex) put(b wrapBand) {
	w.version++
	w.wrapBands.put(b)
}

// Adjacent lines of equal height share one run. A file with millions of
// equally wide lines only needs one run and the end sentinel.
type visualRun struct{ base, visual, height int }
type visualRows struct{ runs []visualRun }

func (rows *visualRows) add(base, height int) {
	n := len(rows.runs)
	next := visualRun{base: base, height: height}
	if n > 0 {
		prev := rows.runs[n-1]
		if prev.height == height {
			return
		}
		next.visual = prev.visual + (base-prev.base)*prev.height
	}
	rows.runs = append(rows.runs, next)
}

func (w wrapIndex) view(base int) int {
	if w.rows == nil {
		return w.wrapBands.view(base)
	}
	return w.rows.view(base)
}

func (rows *visualRows) view(base int) int {
	if rows == nil || base < 0 {
		return base
	}
	runs := rows.runs
	r := runs[sort.Search(len(runs), func(i int) bool { return runs[i].base > base })-1]
	return r.visual + (base-r.base)*r.height
}

func (w wrapIndex) source(row int) (int, int) {
	if w.rows == nil || row < 0 {
		return w.wrapBands.source(row)
	}
	runs := w.rows.runs
	r := runs[sort.Search(len(runs), func(i int) bool { return runs[i].visual > row })-1]
	return r.base + (row-r.visual)/r.height, (row - r.visual) % r.height
}

// Use an independent layout on the worker. Only retain break details for
// sampled lines and giant lines whose checkpoints are needed for random
// access. Ordinary offscreen lines only contribute their height.
func (w *wrapLayout) mapRows(ctx context.Context, count int) bool {
	var rows visualRows
	if w.split || w.open != nil || w.folds != nil {
		for base := 0; base < count; base++ {
			if ctx.Err() != nil {
				return false
			}
			height := 1
			for side := range w.rules {
				if side == 1 && !w.split {
					break
				}
				src := w.source(base, side)
				if src.t == nil {
					continue
				}
				from, to := src.t.start(src.line), src.t.end(src.line)
				n, ok := w.mapLine(ctx, base, side, src.t, from, to)
				if !ok {
					return false
				}
				height = max(height, n)
			}
			rows.add(base, height)
		}
	} else if !w.countMapLines(ctx, &rows) {
		return false
	}
	rows.add(count, 1)
	w.index.rows = &rows
	return true
}

// Read sequentially without displacing the editor's hot pages. A line
// crossing a window uses the normal breaker with its bounded lookahead.
func (w *wrapLayout) countMapLines(ctx context.Context, rows *visualRows) bool {
	t, r := w.roots[0], w.rules[0]
	if t.widestLine(r.tab) <= r.cols {
		rows.add(0, 1)
		return true
	}
	buf := make([]byte, min(wrapChunk, t.len()))
	at, base := 0, 0
	for at < t.len() {
		b := buf[:min(len(buf), t.len()-at)]
		if ctx.Err() != nil || readWindow(t, at, b) != nil {
			return false
		}
		for len(b) > 0 {
			n := bytes.IndexByte(b, '\n')
			if n < 0 && at+len(b) < t.len() {
				if len(b) < len(buf) {
					break // read the partial line again in the next window
				}
				height, ok := w.mapLine(ctx, base, 0, t, at, t.end(base))
				if !ok {
					return false
				}
				rows.add(base, height)
				base++
				at = t.start(base)
				break
			}
			end := n
			if n < 0 {
				n, end = len(b), len(b)
			} else if end > 0 && b[end-1] == '\r' {
				end--
			}
			height := r.mapHeight(b[:end])
			rows.add(base, height)
			base++
			step := min(n+1, len(b))
			at, b = at+step, b[step:]
		}
	}
	// A terminal newline has an empty final row.
	rows.add(base, 1)
	return true
}

func (r wrapRules) mapHeight(b []byte) int {
	if len(b) <= r.cols && bytes.IndexByte(b, '\t') < 0 {
		return 1
	}
	ascii := asciiOnly(b) && bytes.IndexByte(b, '\t') < 0
	height, indent := 1, 0
	for {
		var n int
		if ascii {
			n = r.asciiCut(b, indent)
		} else {
			n = r.cut(b, indent)
		}
		if n >= len(b) {
			return height
		}
		if height == 1 {
			indent = r.continuation(b)
		}
		height++
		b = b[n:]
	}
}

func (w *wrapLayout) mapLine(ctx context.Context, base, side int, t *tree, from, to int) (int, bool) {
	r := w.rules[side]
	if to-from <= wrapChunk {
		return r.mapHeight(t.read(from, to)), true
	}
	l := measureWrap(t, from, to, r)
	if l == nil {
		return 1, true
	}
	for !l.complete() {
		if ctx.Err() != nil {
			return 0, false
		}
		l.advance(t, from)
	}
	w.giant = true
	b := wrapBand{base: base}
	if prev := w.index.get(base); prev != nil {
		b = *prev
	}
	b.side[side] = l
	w.index.put(b)
	return l.rows, true
}

// A render job borrows only immutable roots, alignment and completed row
// counts. The editor continues to navigate and extend its own break cache.
func (w *wrapLayout) mapLayout() *wrapLayout {
	job := &wrapLayout{wrapKey: w.wrapKey}
	if w.open != nil {
		h := *w.open
		job.open = &h
	}
	if !w.giant {
		job.index.rows = w.index.rows
	}
	return job
}

func (k mapKey) rasterWrapped(ctx context.Context, w *wrapLayout, first, end int, pixels []byte) []byte {
	if w.index.rows == nil && !w.mapRows(ctx, k.count) {
		return nil
	}
	count := w.index.view(k.count)
	end = min(end, count)
	if count == k.count {
		return k.raster(ctx, first, end, pixels)
	}
	k.count = count
	pixels = mapBuffer(end-first, pixels)
	for y := first; y < end; y++ {
		if ctx.Err() != nil {
			return nil
		}
		row := pixels[(y-first)*mapStride : (y-first+1)*mapStride]
		visual := k.sample(y)
		base, _ := w.index.source(visual)
		w.ensure(base, base+1)
		if w.split && k.split.stacked {
			side := 0
			if k.split.rightRows.has(base) {
				side = 1
			}
			k.paintSegment(row, w.segment(visual, side))
		} else if w.split {
			k.paintSegment(row[:mapPaneBytes], w.segment(visual, 0))
			k.paintSegment(row[mapStride-mapPaneBytes:], w.segment(visual, 1))
		} else {
			k.paintSegment(row, w.segment(visual, 0))
		}
	}
	return pixels
}

func (k *mapKey) paintSegment(row []byte, s wrapSegment) {
	if !s.valid || s.indent >= len(row)/4 {
		return
	}
	row = row[4*s.indent:]
	// Lex a wrapped assignment with its original key and opening quote,
	// just as the editor does. Giant lines still use a bounded sample.
	if k.kind.ini() && (s.from != s.left || s.to != s.end) && s.end-s.left <= syntaxLineLimit {
		k.paintLine(row, s.t.read(s.left, s.end), s.size, s.from-s.left, s.to-s.left)
		return
	}
	b := s.t.read(s.from, min(s.to, s.from+mapPrefix))
	k.paintLine(row, b, s.size, 0, len(b))
}

// Rebase both ends of a smooth scroll when full-file counts arrive. Keep
// the same continuation and fractional row under the reader's pointer.
func (a *app) installMapLayout(job *wrapLayout) {
	w := a.wrapGrid()
	if w.index.rows == job.index.rows {
		return
	}
	rebase := func(pos position) position {
		base, sub := w.index.source(int(pos))
		return pos + position(job.index.view(base)+sub-int(pos))
	}
	w.pos = rebase(w.pos)
	if m := &a.wheel; m.pos == &w.pos {
		m.target = float64(rebase(position(m.target/float64(m.stride)))) * float64(m.stride)
		s := a.plainEditorList()
		s.count = job.index.view(s.count)
		m.limit = float64(s.limit())
	}
	w.index.rows, w.giant = job.index.rows, job.giant
	if job.giant {
		w.index.wrapBands, w.measured = job.index.wrapBands, job.measured
	}
}
