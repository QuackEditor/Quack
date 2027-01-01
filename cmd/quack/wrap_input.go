package main

import "time"

// Work runs on the UI thread in bounded chunks. A navigation request keeps
// the old selection until the exact destination is available. Replacing the
// tree, changing tabs or moving again invalidates the request.
type wrapRequest struct {
	doc       *document
	version   uint64
	at        int
	jump      *jumpTarget
	key       *event
	restore   bool
	selection *cursor
	fraction  position
}

func (a *app) deferWrap(at int, jump *jumpTarget, key *event) bool {
	d := a.doc()
	if d.src == nil || d.src.ready == nil || at < initialPages*pageSize {
		if _, ok := a.wrapPosition(a.wrapGrid(), at); ok {
			return false
		}
	}
	a.wrapWork = &wrapRequest{doc: d, version: d.version, at: at, jump: jump, key: key}
	return true
}

func (a *app) advanceWrap() {
	q := a.wrapWork
	if a.handlers != &wrappedEditor || q.doc != a.doc() || q.doc.version != q.version {
		a.wrapWork = nil
		return
	}
	if q.doc.src != nil && q.doc.src.ready != nil {
		return
	}
	w := a.wrapGrid()
	stop := time.Now().Add(2 * time.Millisecond)
	for {
		base, ok := a.wrapPosition(w, q.at)
		if ok {
			break
		}
		l := w.breaks(base, a.wrapSide())
		t := q.doc.root
		l.advance(t, t.start(t.prefix(q.at).lines))
		w.index.put(*w.index.get(base))
		if time.Now().After(stop) {
			return
		}
	}
	a.wrapWork = nil
	switch {
	case q.selection != nil:
		q.doc.rememberSelection()
		q.doc.set(*q.selection)
		a.revealJump(q.doc.root.prefix(q.selection.Head).lines)
	case q.restore:
		row, _ := a.wrapPosition(w, q.at)
		w.saved = *a.plainEditorList().pos
		w.pos = position(row) + q.fraction
		a.paint = true
	case q.jump != nil:
		a.land(*q.jump)
	case q.key != nil:
		a.wrappedNavigate(*q.key)
	default:
		a.wrappedReveal()
	}
}

func (a *app) wrappedReveal() {
	a.target = nil
	a.stopWheel()
	d := a.doc()
	if d == nil {
		return
	}
	d.cursorView = cursorIndex{}
	a.paint = true
	a.wrapWork = nil
	if a.deferWrap(d.main().Head, nil, nil) {
		return
	}
	s := a.wrappedEditorList()
	row, _ := a.wrapPosition(a.wrapGrid(), d.main().Head)
	a.revealCodeRow(s, row)
}

func (a *app) wrappedTypeText(d *document, text string) {
	a.wrapWork = nil
	w := a.wrapGrid()
	w.previous, w.goals = nil, nil
	a.plainTypeText(d, text)
}

func (a *app) wrappedNavigate(e event) {
	d := a.doc()
	a.wrapWork = nil
	w := a.wrapGrid()
	if e.ctrl && e.key == "End" && a.deferWrap(d.root.len(), nil, &e) {
		return
	}
	switch e.key {
	case "Up", "Down", "PageDown", "PageUp":
	case "Home", "End":
		if !e.ctrl {
			break
		}
		fallthrough
	default:
		w.previous, w.goals = nil, nil
		a.plainNavigate(e)
		return
	}
	if d.capture != nil {
		d.capture.steps = append(d.capture.steps, macroStep{Kind: "navigate", Key: e.key, Ctrl: e.ctrl, Shift: e.shift})
	}
	d.rememberSelection()
	d.pending = -1
	n := 1
	if e.pageDirection() != 0 {
		n = a.wrappedEditorList().pageStep()
	}
	a.moveWrapped(d.carets, e.key, n, e.shift)
	a.reveal()
}

func (a *app) moveWrapped(cs []cursor, key string, n int, extend bool) {
	w := a.wrapGrid()
	side := a.wrapSide()
	count := a.plainEditorList().count
	if key == "Up" || key == "PageUp" {
		n = -n
	}
	vertical := key != "Home" && key != "End"
	if !vertical {
		w.goals = nil
	} else if len(w.goals) != len(cs) {
		w.goals = make([]wrapGoal, len(cs))
		for i := range w.goals {
			w.goals[i].at = -1
		}
	}
	for i, c := range cs {
		at := c.Head
		base := a.plainViewRow(a.doc().root.prefix(at).lines)
		w.ensure(base-abs(n), min(count, base+abs(n)+1))
		row, ok := a.wrapPosition(w, at)
		if !ok {
			continue
		}
		_, sub := w.index.source(row)
		if n > 0 {
			w.extend(base, sub+n+1)
		}
		s := w.segment(row, side)
		if !s.valid {
			continue
		}
		switch key {
		case "Home":
			at = s.from
			if s.sub == 0 {
				for at < s.to && at < s.left+4096 && (s.t.at(at) == ' ' || s.t.at(at) == '\t') {
					at++
				}
				if at == c.Head {
					at = s.from
				}
			}
		case "End":
			at = s.to
		default:
			g := &w.goals[i]
			if g.at != at {
				g.x = s.indent + s.rtl().edge(s.cells(at))
			}
			next := clamp(row+n, 0, w.index.view(count)-1)
			dir := 1
			if n < 0 {
				dir = -1
			}
			for next >= 0 && next < w.index.view(count) {
				dst := w.segment(next, side)
				if dst.valid && !dst.virtual {
					s = dst
					break
				}
				// Skip a whole block of alignment padding at once.
				if dir < 0 {
					// In a split, the other pane can be taller than this pane.
					// Moving up from the next line lands on our last real segment.
					if w.split && w.source(dst.base, side).valid {
						last := 0
						if l := w.breaks(dst.base, side); l != nil {
							last = l.rows - 1
						}
						next = w.index.view(dst.base) + last
						continue
					}
					// The row before an expanded hunk may be outside the
					// measured range. Land on its last wrapped segment.
					w.ensure(dst.base-1, dst.base)
					next = w.index.view(dst.base) - 1
				} else {
					w.ensure(dst.base+1, min(count, dst.base+2))
					next = w.index.view(dst.base + 1)
				}
			}
			at = s.hit(g.x)
			g.at = at
		}
		w.affinity(s, at)
		cs[i].Head = at
		if !extend {
			cs[i].Anchor = at
		}
	}
}

func (a *app) wrappedHit(x, y int) (wrapSegment, int) {
	s := a.wrappedEditorList()
	seg := a.wrapGrid().segment(min(s.count-1, s.index(y)), a.wrapSide())
	return seg, max(0, x-a.codeX()+a.cw/2) / a.cw
}
func (a *app) wrappedAt(x, y int) int {
	a.wrapWork = nil
	seg, col := a.wrappedHit(x, y)
	w := a.wrapGrid()
	w.goals = nil
	if !seg.valid || seg.virtual {
		return a.doc().root.start(a.plainSourceLine(seg.base))
	}
	at := seg.hit(col)
	w.affinity(seg, at)
	return at
}
func (a *app) sourceColumnAt(x, y int) int {
	if a.handlers == &wrappedEditor {
		s, col := a.wrappedHit(x, y)
		if s.valid && !s.virtual {
			// A click in the unused tail of a soft row must not reach
			// invisible text on the next one. At EOL keep virtual columns.
			if s.to < s.end {
				col = min(col, s.indent+s.cells(s.to))
			}
			return s.column(col)
		}
	}
	return a.columnAt(x)
}
func (a *app) wrappedTextLineAt(x, y int) (int, int, bool) {
	if x < a.codeX() || x >= a.codeRight() || a.editorRegion(x, y) != editorText {
		return 0, 0, false
	}
	s := a.wrappedEditorList()
	row := s.index(y)
	seg := a.wrapGrid().segment(row, a.wrapSide())
	return seg.line, s.origin() + row*a.lh, y >= s.origin() && row < s.count && seg.valid && !seg.virtual
}
func (a *app) wrappedSelectionAt(x, y int) cursor {
	left := a.codeX()
	if x <= a.editorLeft()+splitGrab {
		return cursor{}
	}
	if _, _, ok := a.wrappedTextLineAt(max(left, x), y); !ok {
		return cursor{}
	}
	s, col := a.wrappedHit(x, y)
	at := s.hit(col)
	for _, c := range a.doc().visibleCursors(s.from, s.to) {
		if !c.empty() && c.hi() > s.from && c.lo() <= s.to && (x < left || col >= s.indent && col <= s.indent+s.cells(s.to) && at >= c.lo() && at <= c.hi()) {
			return c
		}
	}
	return cursor{}
}
func (a *app) wrappedDragSpan(list scrollList, x, y int) cursor {
	if a.dragUnit == dragLines {
		return a.plainDragSpan(list, x, y)
	}
	s, col := a.wrappedHit(x-a.cw/2, y)
	if !s.valid || s.virtual || s.from == s.to {
		return point(a.wrappedAt(x, y))
	}
	t := s.t
	at := t.prev(min(s.to, t.offset(s.line, s.rtl().cell(max(0, col-s.indent))-s.cells(s.left)+1, s.size)))
	return cursor{runStart(t, at, s.left), runEnd(t, at, s.end)}
}
func (a *app) wrappedSymbolAt(x, y int) (cursor, box, bool) {
	_, top, ok := a.wrappedTextLineAt(x, y)
	if !ok {
		return cursor{}, box{}, false
	}
	s, _ := a.wrappedHit(x, y)
	left := a.codeX() + s.indent*a.cw
	col := (x - left) / a.cw
	if x < left || col >= s.cells(s.to) {
		return cursor{}, box{}, false
	}
	rtl := s.rtl()
	at := s.t.offset(s.line, rtl.cell(col)-s.cells(s.left), s.size)
	span := symbolSpan(s.t, at, false)
	var anchor box
	rtl.spans(selectionSpan{s.cells(max(s.from, span.lo())), s.cells(min(s.to, span.hi()))}, func(part selectionSpan) {
		if col >= part.left && col < part.right {
			anchor = box{left + part.left*a.cw, top, (part.right - part.left) * a.cw, a.lh}
		}
	})
	return span, anchor, !span.empty() && anchor.has(x, y)
}
