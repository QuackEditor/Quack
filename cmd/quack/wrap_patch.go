package main

// Compact patches select source rows for staging and copying, even if a
// long replacement spans several screen rows. Cache only the visited area.
func (r *gitReview) source(row int) (int, int) {
	if r.wrap == nil {
		return row, 0
	}
	return r.wrap.index.source(row)
}
func (a *app) wrapPatch(s scrollList) scrollList {
	r := a.review
	kind, _ := languageByName(r.item.name)
	rules := wrapRules{cols: max(1, (a.w-a.Width-83-scrollW)/max(1, a.cw)), tab: 4, code: kind != plainCode && kind != markdown}
	if r.wrap == nil || r.wrap.rules[0] != rules || len(r.wrap.patch) != len(r.lines) {
		r.wrap = &wrapLayout{patch: r.lines, saved: -1}
		r.wrap.rules[0] = rules
		r.sub = 0
	}
	w := r.wrap
	if r.row != w.saved {
		w.pos = position(w.index.view(int(r.row)))
	}
	base, sub := w.index.source(int(w.pos))
	n := s.pageRows() + 3
	w.ensure(base-n, min(s.count, base+2*n))
	w.pos += position(w.index.view(base) + sub - int(w.pos))
	w.saved = position(base)
	r.row = w.saved
	s.count, s.pos = w.index.view(s.count), &w.pos
	return s
}
func (w *wrapLayout) measurePatch(base int) {
	r := w.rules[0]
	b := []byte(w.patch[base].text)
	n := r.cut(b, 0)
	if n >= len(b) {
		return
	}
	l := &wrapBreaks{rules: r, length: len(b), stride: 1, rows: 1, marks: []int{0}, through: n}
	if r.code {
		l.indent = r.continuation(b)
	}
	for l.through < len(b) {
		l.marks = append(l.marks, l.through)
		l.rows++
		l.through += r.cut(b[l.through:], l.indent)
	}
	w.index.put(wrapBand{base: base, side: [2]*wrapBreaks{l, nil}})
}
