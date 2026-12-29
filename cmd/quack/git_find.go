package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
)

// Only comparisons of two immutable snapshots search both sides. A working
// comparison still uses the focused document, which may be editable.
type diffSource struct {
	page       *commitOverview
	patch      *gitReview
	pair       *revisionPreview
	sideBySide bool
}

func (a *app) diffSource() diffSource {
	if p := a.revision; p != nil {
		if p.old != nil && p.draft.readOnly {
			return diffSource{pair: p, sideBySide: p.split && !p.stacked}
		}
	} else if o := a.overview(); o != nil && !o.busy() {
		return diffSource{page: o}
	} else if a.compactReview() && len(a.review.lines) > 0 {
		return diffSource{patch: a.review}
	}
	return diffSource{}
}

// A match stays on its source line through folding, wrapping and resizing.
// Byte offsets are relative to that line, even in a two-pane comparison.
type diffHit struct {
	overviewSpot
	right bool
	span  cursor
}

type diffFind struct {
	diffSource
	m              matcher
	hits           []diffHit
	total, current int // one-based, zero until a match is selected
	hit            diffHit
	ready          bool
	repeat         bool // F3 with the panel closed
}

func (f *diffFind) summary() findSummary {
	if !f.ready {
		return findSummary{}
	}
	s := findSummary{label: matchLabel(f.total), noMatches: f.total == 0}
	if f.current > 0 {
		s.label = strconv.Itoa(f.current) + " of " + strconv.Itoa(f.total)
	}
	return s
}

func (f *overviewFile) heading() string {
	name := filepath.ToSlash(f.name)
	if f.from != "" {
		name = filepath.ToSlash(f.from) + " → " + name
	}
	return name
}

// Walk the patch in reading order. Folded files still contribute matches.
// The UI owns folds and screen rows, so workers read only source text.
func (s diffSource) scan(ctx context.Context, m matcher, visit func(diffHit) bool) {
	line := func(file, n int, right bool, text []byte) bool {
		for at := 0; at < len(text); {
			i, j := m.next(text, at)
			if i < 0 {
				break
			}
			if !visit(diffHit{overviewSpot{file, n}, right, cursor{i, j}}) || ctx.Err() != nil {
				return false
			}
			at = j
		}
		return ctx.Err() == nil
	}
	if o := s.page; o != nil {
		for i := range o.files {
			f := &o.files[i]
			if !line(i, overviewHead, false, []byte(f.heading())) {
				return
			}
			for n, l := range f.lines {
				if !line(i, n, false, []byte(l.text)) {
					return
				}
			}
		}
		return
	}
	if r := s.patch; r != nil {
		for n, l := range r.lines {
			if l.sign != '@' && !line(0, n, false, []byte(l.text)) {
				return
			}
		}
		return
	}

	// Context is common to both snapshots. Visit it once, then interleave
	// replacements in Split or read removals before additions in Unified.
	p := s.pair
	old, next := p.old.root, p.draft.root
	// Each read-only snapshot is backed by one immutable slice. Advance
	// through it once instead of looking up two byte offsets on every row.
	take := func(b *[]byte) []byte {
		var text []byte
		text, *b, _ = bytes.Cut(*b, []byte{'\n'})
		return bytes.TrimSuffix(text, []byte{'\r'})
	}
	left := old.read(0, old.len())
	right := next.read(0, next.len())
	from := 0
	contextLines := func(to int) bool {
		for ; from < to; from++ {
			take(&right)
			if !line(0, from, false, take(&left)) {
				return false
			}
		}
		return true
	}
	for i := range p.hunks {
		h := &p.hunks[i]
		if !contextLines(h.old) {
			return
		}
		offset := 0
		if !s.sideBySide {
			offset = h.removed
		}
		for row := 0; row < max(h.removed, offset+h.added); row++ {
			if row < h.removed && !line(0, h.old+row, false, take(&left)) {
				return
			}
			if n := row - offset; n >= 0 && n < h.added && !line(0, h.line+n, true, take(&right)) {
				return
			}
		}
		from = h.old + h.removed
	}
	contextLines(old.lines())
}

func (s diffSource) large() bool {
	if p := s.pair; p != nil {
		return p.old.root.len()+p.draft.root.len() > 1<<20
	}
	if r := s.patch; r != nil {
		return len(r.lines)*max(1, r.width) > 1<<20
	}
	lines := 0
	for i := range s.page.files {
		lines += 1 + len(s.page.files[i].lines)
		if lines*overviewText > 1<<20 {
			return true
		}
	}
	return false
}

// Cache ordinary result sets for instant stepping. Beyond the cache keep
// counting, and rescan for an uncached destination only when requested.
func (a *app) findDiff(s diffSource, query string, step int) {
	m := a.textMatcher(query)
	f := a.finder.diff
	if f.diffSource != s || f.m.query != query || f.m.options != m.options {
		f = diffFind{diffSource: s, m: m}
	}
	f.repeat = !a.findOpen()
	want := f.current + step
	if step == 0 {
		want = 1 // live search starts at the top
	}
	if want <= 0 {
		want = f.total
	} else if want > f.total {
		want = 1
	}
	if want > 0 && want <= len(f.hits) {
		f.current, f.hit = want, f.hits[want-1]
		a.showDiffMatch(f)
		return
	}
	// Record even a pending query. Escape cancels the worker and the next
	// frame must not start the same search again.
	a.finder.diff = f
	work := func(ctx context.Context) func() {
		n := 0
		s.scan(ctx, m, func(hit diffHit) bool {
			n++
			if f.total == 0 && n <= 10000 {
				f.hits = append(f.hits, hit)
			}
			if n == want || want == 0 {
				f.hit, f.current = hit, n
			}
			return f.total == 0 || n < want
		})
		f.total, f.ready = max(n, f.total), true
		return func() {
			if s != a.diffSource() {
				return
			}
			if step == 0 && !a.findFocused() {
				// Pinning Find should not jump away from a newly opened file.
				f.hit, f.current = diffHit{}, 0
				a.finder.diff, a.paint = f, true
				return
			}
			a.showDiffMatch(f)
		}
	}
	if s.large() {
		a.gitScan(work)
	} else {
		work(context.Background())()
	}
}

func (a *app) showDiffMatch(f diffFind) {
	a.finder.diff, a.paint = f, true
	if f.total == 0 {
		a.message("No match")
		return
	}
	a.notice = ""
	h := f.hit
	if o := f.page; o != nil {
		if h.line != overviewHead && o.files[h.file].folded {
			a.foldOverview(o, h.file)
		}
		s := a.overviewList()
		row := o.heads[h.file]
		if h.line >= 0 {
			row = o.find(h.overviewSpot)
			for row < len(o.rows) && o.rows[row].to <= h.span.lo() {
				row++
			}
		}
		// Leave room for the pinned file and, in Changes, its hunk.
		headers := 1
		if a.review != nil && h.line >= 0 && o.files[h.file].lines[h.line].sign != '@' {
			headers++
		}
		a.revealRange(s, (row-headers)*s.stride, (row+1)*s.stride+s.pad, s.stride)
		return
	}
	if r := f.patch; r != nil {
		s := a.reviewList()
		row := h.line
		if w := r.wrap; w != nil {
			w.ensure(row, row+1)
			row = w.index.view(row) + w.breaks(row, 0).locate(nil, 0, h.span.lo(), false)
			s.count = w.index.view(len(r.lines))
		} else {
			col := measure([]byte(r.lines[row].text[:h.span.hi()])).cells(4)
			a.revealRow(a.reviewColumns(), col, 2)
		}
		a.revealRow(s, row, 1)
		return
	}
	p := f.pair
	if !p.split && h.right {
		a.showGutterMatch(p, h)
		return
	}
	if p.right != h.right {
		d := a.doc()
		d.set(point(d.main().Head))
	}
	p.right, p.open = h.right, nil
	a.bindEditor()
	d := a.doc()
	start := d.root.start(h.line)
	d.set(cursor{start + h.span.lo(), start + h.span.hi()})
	a.reveal()
}

// In Gutter the added lines are virtual rows underneath the old version.
func (a *app) showGutterMatch(p *revisionPreview, h diffHit) {
	for i := range p.hunks {
		change := &p.hunks[i]
		if h.line < change.line || h.line >= change.line+change.added {
			continue
		}
		p.open = change
		p.old.set(point(p.old.root.start(change.old)))
		row := change.old + change.removed + 1 + h.line - change.line
		t := p.draft.root
		start := t.start(h.line)
		if a.handlers == &wrappedEditor {
			w := a.wrapGrid()
			w.ensure(row, row+1)
			row = w.index.view(row) + w.breaks(row, 0).locate(t, start, start+h.span.lo(), false)
		} else {
			col, _ := t.xy(start+h.span.hi(), p.draft.indent.size())
			a.revealRow(a.editorColumns(), col, 2)
		}
		a.revealRow(a.editorList(), row, 1)
		return
	}
}

// Drop references to a comparison when it leaves the screen. A pinned
// query or a restored session can arrive before the patch has loaded.
func (a *app) syncDiffFind() {
	s := a.diffSource()
	f := &a.finder.diff
	if f.diffSource != s {
		*f = diffFind{}
	}
	if s == (diffSource{}) || !a.findOpen() {
		return
	}
	q := a.findQuery()
	if q == "" {
		*f = diffFind{}
	} else if a.scanning == nil && (f.m.query != q || f.m.word != a.options.WholeWord || f.m.options.IgnoreCase != a.options.IgnoreCase) {
		a.findDiff(s, q, 0)
	}
}
