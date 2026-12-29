package main

// Only the changed lines are projected. The source tree, syntax caches and
// persisted document never contain suggested text. Replacements show both
// versions. Insertions occupy the caret line and push its suffix down.
type hintPreview struct {
	op                         change
	start, firstLine, lastLine int
	added                      cursor
	counterEnd                 int
	grid                       wrapLayout
	first, rows                int
}

func newHintPreview(t *tree, op change) *hintPreview {
	first, last := t.prefix(op.a).lines, t.prefix(op.b).lines
	start, end := t.start(first), t.end(last)
	if op.a-start+end-op.b+len(op.text) > wrapChunk {
		return nil
	}
	b := make([]byte, 0, op.a-start+end-op.b+len(op.text))
	b = append(b, t.read(start, op.a)...)
	b = append(b, op.text...)
	b = append(b, t.read(op.b, end)...)
	p := &hintPreview{op: op, start: start, firstLine: first, lastLine: last, added: cursor{op.a - start, op.a - start + len(op.text)}}
	p.grid.roots[0] = textTree(b)
	p.counterEnd = p.added.Head
	return p
}

// Put the count in the temporary layout so it wraps and moves the suffix
// with the suggestion, without changing the edit or its source range.
func (p *hintPreview) addCounter(total int) {
	label := completionCounter(0, total)
	if label == "" {
		return
	}
	end := p.added.Head
	p.grid.roots[0] = p.grid.roots[0].replaceMany([]change{{end, end, label}})
	p.counterEnd = end + len(label)
}

func (p *hintPreview) insertion() bool { return p.op.a == p.op.b }

// The existing variable-height scroll row keeps all the following source
// rows aligned, including the gutter and clicks below a multiline hint.
func (a *app) layoutHint(list *scrollList, p *hintPreview) {
	rules := wrapRules{tab: a.doc().indent.size(), cols: wrapChunk * 16}
	if a.handlers == &wrappedEditor {
		w := a.wrapGrid()
		w.ensure(p.lastLine, p.lastLine+1)
		rules = w.rules[0]
	}
	if p.grid.rules[0] != rules {
		t := p.grid.roots[0]
		p.grid = wrapLayout{}
		p.grid.roots[0], p.grid.rules[0] = t, rules
		p.grid.ensure(0, t.lines())
		p.rows = p.grid.index.view(t.lines())
	}
	after := a.viewRow(p.lastLine + 1)
	p.first = after
	if p.insertion() {
		p.first = a.viewRow(p.firstLine)
	}
	list.tall = after - 1
	list.extra = max(0, p.rows-(after-p.first)) * a.lh
	list.hint = p
}

func (p *hintPreview) replaces(line int) bool {
	return p != nil && p.insertion() && line == p.firstLine
}

func (p *hintPreview) strike(a *app, s wrapSegment, x, y int) {
	if p == nil || p.insertion() || s.to < p.op.a || s.from >= p.op.b {
		return
	}
	left, right := s.cells(max(s.from, p.op.a)), s.cells(min(s.to, p.op.b))
	if s.to == s.end && s.to < p.op.b {
		right++ // include removed line breaks
	}
	if right <= left {
		return
	}
	x += left * a.cw
	a.fill(x, y, (right-left)*a.cw, a.lh, a.red.opacity(40))
	a.fill(x, y+a.lh/2, (right-left)*a.cw, 1, a.red)
}

func (p *hintPreview) draw(a *app, list scrollList, pane box, x0 int, horizontal scrollShift) {
	if p == nil {
		return
	}
	clip := a.clip
	defer func() { a.clip = clip; a.shiftX = scrollShift{} }()
	top := list.origin() + p.first*a.lh
	kind, _ := a.doc().languageFor(a.paneName(a.doc()))
	for i := max(0, (pane.y-top)/a.lh); i < p.rows; i++ {
		y := top + i*a.lh
		if y >= pane.y+pane.h {
			break
		}
		s := p.grid.segment(i, 0)
		baseline := y + a.codeBaseline(a.Font)
		a.clip = pane
		if p.insertion() {
			if a.prefs.HighlightLine && s.line == 0 {
				a.fill(pane.x, y, pane.w, a.lh, a.lineBG)
			}
			if i == 0 && a.prefs.LineNumbers {
				a.lineNumberAt(x0, p.firstLine, baseline, a.fg, false)
			}
		} else {
			a.fill(pane.x, y, pane.w, a.lh, a.gitNew.opacity(33))
			if s.sub == 0 {
				a.icon(iconPlus, x0-8, y+a.lh/2, a.gitNew)
			}
		}
		a.shiftX = a.codeShift(x0, horizontal)
		a.clip = box{x0 - 2, pane.y, pane.x + pane.w - x0 + 2, pane.h}
		x := x0 + s.indent*a.cw - horizontal.logical
		if a.prefs.IndentGuides && s.sub == 0 {
			a.drawGuides(x, y, s.size, indentDepth(s.t.read(s.left, min(s.end, s.left+guidePrefix)), s.size))
		}
		from, to := clamp(p.added.Anchor, s.from, s.to), clamp(p.added.Head, s.from, s.to)
		paint := func(start, end int, suggested bool) {
			if start >= end {
				return
			}
			at := len(a.list)
			state := syntax{}
			if !suggested {
				state.kind = kind
			}
			a.codeText(s.t.read(start, end), x+s.cells(start)*a.cw, x0, baseline, s.size, state, start == s.left)
			if !suggested {
				return
			}
			color := a.muted
			if !p.insertion() && start < p.added.Head {
				color = a.gitNew
			}
			for j := at; j < len(a.list); j++ {
				a.list[j].color = color
			}
		}
		paint(s.from, from, false)
		paint(from, to, true)
		labelEnd := clamp(p.counterEnd, s.from, s.to)
		paint(to, labelEnd, true)
		paint(labelEnd, s.to, false)
		if p.insertion() && s.contains(p.added.Anchor, false) && a.caretFocused() {
			a.drawCaret(x+s.cells(p.added.Anchor)*a.cw, y, a.lh, true)
		}
		a.shiftX = scrollShift{}
	}
}

func (a *app) hintHit(x, y int) (int, bool) {
	list := a.editorList()
	p := list.hint
	if p == nil {
		return 0, false
	}
	top := list.origin() + p.first*a.lh
	if y < top {
		return 0, false
	}
	if y >= top+p.rows*a.lh {
		return a.editor().at(a, x, y-list.extra), true
	}
	s := p.grid.segment((y-top)/a.lh, 0)
	scroll := 0
	if a.handlers != &wrappedEditor {
		scroll = a.horizontal.pixels(a.columnPos(a.doc()), a.cw)
	}
	at := s.hit(max(0, x-a.codeX()+scroll+a.cw/2) / a.cw)
	if at < p.added.Anchor {
		return p.start + at, true
	}
	if at >= p.counterEnd {
		return p.op.b + at - p.counterEnd, true
	}
	return a.doc().main().Head, true
}
