package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Cursor-only undo is local to one text revision. Never pin old document trees.
type cursorStep struct {
	cs       []cursor
	packed   []byte
	row, col position
}

// Grow on demand. Once full, overwrite the oldest slot and reuse its
// caret buffer instead of allocating a new history during continuous motion.
const cursorHistoryLimit = 32

type cursorHistory struct {
	steps                     []cursorStep
	first, count, packedBytes int
}

func (h *cursorHistory) index(i int) int { return (h.first + i) % cursorHistoryLimit }

func (d *document) rememberSelection() {
	if d == nil || d.binary() || len(d.carets) == 0 {
		return
	}
	// Explicit cursor moves and selection changes end the current undo step.
	d.lastType = time.Time{}
	h := &d.movements
	if h.count > 0 && slices.Equal(h.steps[h.index(h.count-1)].cs, d.carets) {
		return
	}
	at := h.index(h.count)
	if at == len(h.steps) {
		h.steps = append(h.steps, cursorStep{})
	}
	step := cursorStep{row: d.row, col: d.col}
	if len(d.carets) > 256 {
		step.packed = packCursors(d.carets)
	} else {
		step.cs = append(h.steps[at].cs[:0], d.carets...)
	}
	// Always retain the newest step, even for an enormous selection.
	h.packedBytes += len(step.packed)
	for h.count > 0 && (h.count == cursorHistoryLimit || h.packedBytes > 2<<20) {
		h.packedBytes -= len(h.steps[h.first].packed)
		h.steps[h.first] = cursorStep{}
		h.first = h.index(1)
		h.count--
	}
	h.steps[at] = step
	h.count++
}

func (a *app) restoreSelection() bool {
	d := a.doc()
	h := &d.movements
	for h.count > 0 {
		h.count--
		at := h.index(h.count)
		s := h.steps[at]
		h.steps[at] = cursorStep{}
		h.packedBytes -= len(s.packed)
		if s.packed != nil {
			s.cs = unpackCursors(s.packed)
		}
		if slices.Equal(d.carets, s.cs) {
			continue
		}
		d.carets = s.cs
		a.scrollViewport(s.row, s.col)
		d.lastType = time.Time{}
		d.cursorView = cursorIndex{}
		return true
	}
	return false
}

func (t *tree) subword(at int, right bool) int {
	runeAt := func(i int) rune {
		b := t.at(i)
		if b < 128 {
			return rune(b)
		}
		r, _ := utf8.DecodeRune(t.read(i, i+4))
		return r
	}
	boundary := func(p int) bool {
		a, b := runeAt(t.prev(p)), runeAt(p)
		if a == '_' || b == '_' {
			return a != b
		}
		if wordKind(a) != wordKind(b) || unicode.IsDigit(a) != unicode.IsDigit(b) {
			return true
		}
		return unicode.IsUpper(b) && (unicode.IsLower(a) || unicode.IsUpper(a) && unicode.IsLower(runeAt(t.next(p))))
	}
	if right {
		for at < t.len() {
			at = t.next(at)
			if at >= t.len() || boundary(at) {
				break
			}
		}
	} else {
		for at > 0 {
			at = t.prev(at)
			if at == 0 || boundary(at) {
				break
			}
		}
	}
	return at
}
func (d *document) convertIndent(tabs bool) error {
	t := d.root
	var ops []change
	target := indentation{Tabs: tabs, Size: d.indent.size()}
	for _, r := range d.editRanges(trimSpaces) {
		if d.src != nil && d.src.ready != nil && r.last == t.lines()-1 {
			return errors.New("Indexing…")
		}
		for row := r.first; row <= r.last; row++ {
			start := t.start(row)
			at := start
			for t.at(at) == ' ' || t.at(at) == '\t' {
				at++
			}
			if at == start || at == t.end(row) {
				continue
			}
			old := string(t.read(start, at))
			if s := target.leading(old); s != old {
				ops = append(ops, change{start, at, s})
			}
		}
	}
	if len(ops) > 0 {
		d.applyLineEdits(ops)
	}
	return nil
}

// Expand through successively larger containing pairs. The outer search
// uses the same textual bracket rules as Jump to Matching Bracket.
func (a *app) expandSelection() {
	d := a.doc()
	t, cs := d.root, slices.Clone(d.carets)
	lineFallback := make([]bool, len(cs))
	startedEmpty := make([]bool, len(cs))
	for i, c := range cs {
		if c.empty() {
			startedEmpty[i] = true
			cs[i] = wordAt(t, c.Head)
		}
	}
	a.scanFile(t.len(), func(ctx context.Context) func() {
		buf := make([]byte, min(32768, t.len()))
		for j, c := range cs {
			if ctx.Err() != nil {
				break
			}
			lo, hi := c.lo(), c.hi()
			if lo == hi || startedEmpty[j] {
				continue
			}
			if lo > 0 && hi < t.len() && readWindow(t, lo-1, buf[:1]) == nil && readWindow(t, hi, buf[1:2]) == nil {
				if i := strings.IndexByte(bracketPairs, buf[0]); i >= 0 && i%2 == 0 && buf[1] == bracketPairs[i+1] && t.bracketEnd(ctx, lo-1, i, buf) == hi {
					cs[j] = oriented(c, lo-1, hi+1)
					continue
				}
			}
			depth := 0
			found := false
			for p := lo; p > 0 && !found && ctx.Err() == nil; {
				left := max(0, p-len(buf))
				if readWindow(t, left, buf[:p-left]) != nil {
					break
				}
				for p > left {
					p--
					k := strings.IndexByte(bracketPairs, buf[p-left])
					if k < 0 {
						continue
					}
					if k%2 != 0 {
						depth++
						continue
					}
					if depth > 0 {
						depth--
						continue
					}
					end := t.bracketEnd(ctx, p, k, buf)
					if end >= hi {
						cs[j] = oriented(c, p+1, end)
						found = true
					}
					// bracketEnd reused the scratch window.
					break
				}
			}
			if !found {
				lineFallback[j] = true
			}
		}
		return func() {
			for i, c := range cs {
				if lineFallback[i] {
					cs[i] = oriented(c, t.start(t.prefix(c.lo()).lines), t.start(t.prefix(c.hi()).lines+1))
				}
			}
			d.rememberSelection()
			d.carets = cs
			a.reveal()
		}
	})
}

func (a *app) allOccurrences() {
	d := a.doc()
	c := d.main()
	if c.empty() {
		c = wordAt(d.root, c.Head)
	}
	if c.empty() {
		return
	}
	root := d.root
	m := a.textMatcher(string(root.read(c.lo(), c.hi())))
	a.scanFile(root.len(), func(ctx context.Context) func() {
		var cs []cursor
		err := m.scan(ctx, root, 0, root.len(), func(p, end int) bool { cs = append(cs, cursor{p, end}); return true })
		return func() {
			if err != nil {
				a.message(err.Error())
				return
			}
			if len(cs) > 0 {
				d.rememberSelection()
				d.carets = cs
				a.reveal()
			}
		}
	})
}

type boxSelection struct {
	active                   bool
	row, col, endRow, endCol int
}

func (a *app) columnAt(x int) int {
	return max(0, x-a.codeX()+a.horizontal.pixels(a.columnPos(a.doc()), a.cw)+a.cw/2) / a.cw
}
func (a *app) rectangle(row, col int) {
	d, b := a.doc(), &a.block
	if b.endRow == row && b.endCol == col {
		return
	}
	b.endRow, b.endCol = row, col
	size := d.indent.size()
	n := abs(row-b.row) + 1
	step := 1
	if row < b.row {
		step = -1
	}
	cs := d.carets[:0]
	if cap(cs) < n {
		cs = make([]cursor, 0, n)
	}
	for i := 0; i < n; i++ {
		r := b.row + step*i
		rtl := d.root.lineDirections(r, size)
		cs = append(cs, cursor{d.root.offset(r, rtl.edge(b.col), size), d.root.offset(r, rtl.edge(col), size)})
	}
	d.carets = cs
	d.lastType = time.Time{}
	d.cursorView = cursorIndex{}
}
