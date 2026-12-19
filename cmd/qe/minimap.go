package main

import (
	"bytes"
	"context"
	"sort"
	"time"
	"unicode/utf8"
)

const (
	minMapWidth = 64
	maxMapWidth = 176
	mapCols     = 100
	mapRows     = 1024
	mapStride   = mapCols * 4
	mapPrefix   = 192
)

// A key describes the immutable inputs only. Neither scrolling nor resizing
// changes the texture. Inline diffs insert rows into the same vertical grid.
type mapKey struct {
	root, before *tree
	hunk         gitHunk
	palette      *palette
	kind         syntaxKind
	size, count  int
}

func (a *app) mapKey(d *document) mapKey {
	kind, _ := d.languageFor(a.activeName())
	k := mapKey{root: d.root, palette: a.palette, kind: kind, size: d.indent.size(), count: d.root.lines()}
	if h := a.changes.open; h != nil {
		k.hunk, k.before = *h, a.changes.before
		k.count += h.removed + 1
	}
	return k
}

// The common typing path only invalidates a few lines. Changing the line
// count can move every sample, so invalidate the bounded overview instead.
type mapEdits struct{ first, end int }

func (d *document) trackMapEdit(old *tree, ops []change) {
	r := d.mapEdits
	if r == nil {
		return
	}
	if old.lines() != d.root.lines() {
		d.mapEdits = nil
		return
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
	n := min(k.count, mapRows)
	previous.root = k.root
	if k != previous || edits == nil || edits.end == 0 || k.hunk != (gitHunk{}) {
		return 0, n
	}
	first := sort.Search(n, func(y int) bool { return k.sample(y) >= edits.first })
	end := sort.Search(n, func(y int) bool { return k.sample(y) >= edits.end })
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

func (k mapKey) raster(ctx context.Context, first, end int, pixels []byte) []byte {
	n := (end - first) * mapStride
	if cap(pixels) < n {
		pixels = make([]byte, n)
	} else {
		pixels = pixels[:n]
		clear(pixels)
	}
	var buf [mapPrefix]byte
	for y := first; y < end; y++ {
		if ctx.Err() != nil {
			return pixels[:0]
		}
		t, line := k.root, k.sample(y)
		h := k.hunk
		if h != (gitHunk{}) && line >= h.line {
			if line == h.line {
				continue
			}
			if line <= h.line+h.removed {
				t, line = k.before, h.offset+line-h.line-1
			} else {
				line -= 1 + h.removed
			}
		}
		at := t.lineOffset(line, true)
		var b []byte
		if t.len() > initialPages*pageSize {
			// Do not evict the editor's hot pages for scattered samples.
			b = buf[:min(len(buf), t.len()-at)]
			if readWindow(t, at, b) != nil {
				return nil
			}
		} else {
			b = t.read(at, at+mapPrefix)
		}
		b, _, _ = bytes.Cut(b, []byte{'\n'})
		row := (y - first) * mapStride
		k.paintLine(pixels[row:row+mapStride], b)
	}
	return pixels
}

// Each sample is lexed independently. Do not recover multiline syntax
// state by scanning the omitted lines between samples.
func (k mapKey) paintLine(row, b []byte) {
	state := syntax{kind: k.kind}
	x := 0
	start := true
	for len(b) > 0 && x < mapCols {
		n, color := state.next(k.palette, b, start)
		start = false
		token := b[:n]
		b = b[n:]
		for len(token) > 0 && x < mapCols {
			r, l := utf8.DecodeRune(token)
			token = token[l:]
			if r == '\t' {
				x += k.size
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

type minimap struct {
	marks      mapMarks
	doc        *document
	want, have mapKey
	due        time.Time
	cancel     context.CancelFunc
	result     chan []byte
	spare      []byte
	first      int
}

func (m *minimap) stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.cancel, m.result, m.due = nil, nil, time.Time{}
}

func (a *app) pollMinimap(now time.Time) {
	m, d := &a.minimap, a.doc()
	disabled := d == nil || a.mapWidth() == 0 || d.src != nil && d.src.ready != nil
	if disabled || m.doc != d {
		m.stop()
		if m.doc != nil {
			m.doc.mapEdits = nil
		}
		*m = minimap{spare: m.spare}
		if disabled {
			m.spare = nil
		}
	}
	if disabled {
		return
	}
	k := a.mapKey(d)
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
		case pixels := <-m.result:
			m.result = nil
			m.spare = pixels[:0]
			if m.cancel != nil {
				m.stop()
				if len(pixels) > 0 {
					if a.win != nil && a.win.handle != nil {
						a.win.uploadMap(m.first, pixels)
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
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan []byte, 1)
		m.cancel, m.result, m.first = cancel, result, first
		buf := m.spare
		m.spare = nil
		go func() { result <- k.raster(ctx, first, end, buf) }()
	}
}
