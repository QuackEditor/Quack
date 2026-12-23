package main

import "testing"

func TestSelectionSpans(t *testing.T) {
	root := tiny("abc\t🦆\r\n\r\n\tok\nend")
	end := root.start(3) + 1
	want := []selectionSpan{{}, {2, 10}, {0, 1}, {0, 7}, {0, 1}, {}}
	for _, c := range []cursor{{2, end}, {end, 2}} {
		var run selectionRun
		for i := 0; i < root.lines(); i++ {
			// A fresh viewport starting here should match continuous scrolling.
			for _, r := range []*selectionRun{&run, {}} {
				a, b, d := r.spans(root, nil, c, i, root.start(i), root.end(i), 4)
				if a != want[i] || b != want[i+1] || d != want[i+2] {
					t.Fatalf("row %d: spans %v %v %v", i, a, b, d)
				}
			}
		}
	}

	// Selecting up to column zero leaves the next row empty. An inline
	// diff also interrupts the connection between otherwise adjacent rows.
	var run selectionRun
	hunk := &gitHunk{line: 2, removed: 1}
	c := cursor{0, root.start(3)}
	_, _, below := run.spans(root, hunk, c, 1, root.start(1), root.end(1), 4)
	a, b, d := run.spans(root, hunk, c, 2, root.start(2), root.end(2), 4)
	if below != (selectionSpan{}) || a != below || d != below || b != want[3] {
		t.Fatal("joined across a diff or an unselected line", below, a, b, d)
	}
}

func TestWrappedSelectionSpans(t *testing.T) {
	root := tiny("ab🦆cdefghijklmnop\r\n\r\n\tok")
	w := new(wrapLayout)
	w.roots[0], w.rules[0] = root, wrapRules{cols: 10, tab: 4, code: true}
	w.ensure(0, root.lines())
	end := root.start(2) + 2
	// Each row sees its neighbors relative to its own indent. The first
	// two breaks are soft, then a selected CRLF ends the third segment.
	want := [][3]selectionSpan{
		{{}, {2, 10}, {4, 10}},
		{{-2, 6}, {0, 6}, {0, 3}},
		{{0, 6}, {0, 3}, {-4, -3}},
		{{4, 7}, {0, 1}, {0, 5}},
		{{0, 1}, {0, 5}, {}},
	}
	for _, c := range []cursor{{2, end}, {end, 2}} {
		var run selectionRun
		for row, expected := range want {
			s := w.segment(row, 0)
			for _, r := range []*selectionRun{&run, {}} {
				a, b, d := r.wrappedSpans(w, 0, row, s, c)
				if got := [3]selectionSpan{a, b, d}; got != expected {
					t.Fatalf("row %d: got %v, want %v", row, got, expected)
				}
			}
		}
	}
	s := w.segment(1, 0)
	var run selectionRun
	above, span, below := run.wrappedSpans(w, 0, 1, s, cursor{s.from, s.to})
	if above != (selectionSpan{}) || span != (selectionSpan{0, 6}) || below != (selectionSpan{}) {
		t.Fatal("selection leaked across a soft break", above, span, below)
	}
}

func TestWrappedSelectionSkipsDiffPadding(t *testing.T) {
	w := &wrapLayout{wrapKey: wrapKey{
		roots:    [2]*tree{tiny("one\ntwo"), tiny("one two\ntwo")},
		rules:    [2]wrapRules{{cols: 4, tab: 4}, {cols: 4, tab: 4}},
		revision: true, split: true, alignment: &revisionAlignment{},
	}}
	w.ensure(0, 2)
	var run selectionRun
	c := cursor{0, w.roots[0].len()}
	_, first, below := run.wrappedSpans(w, 0, 0, w.segment(0, 0), c)
	above, last, _ := run.wrappedSpans(w, 0, 2, w.segment(2, 0), c)
	if first.right != 4 || last.right != 3 || above != (selectionSpan{}) || below != (selectionSpan{}) {
		t.Fatal("selection joined across diff padding", first, below, above, last)
	}
}

func TestSelectionCorners(t *testing.T) {
	p := painter{palette: &themes[0], scale: 1, cw: 10, lh: 25, clip: box{0, 0, 60, 25}}
	r := p.selectionRadius()
	mask := diskMask(r, true)
	p.selectionMask = box{w: 4 * r, h: 2 * r}
	// The row is narrower than its predecessor and wider than its successor.
	p.drawSelection(0, 0, selectionSpan{0, 5}, selectionSpan{1, 4}, selectionSpan{2, 3})
	alpha := func(x, y int) uint8 {
		for _, q := range p.list {
			b := box{int(q.x), int(q.y), int(q.w), int(q.h)}
			if b.has(x, y) {
				if q.u < 0 {
					return 255
				}
				return mask.AlphaAt(int(q.u)+x-b.x, int(q.v)+y-b.y).A
			}
		}
		return 0
	}
	for _, x := range []int{9, 40} {
		if alpha(x, 0) != 255 || alpha(x, r) != 0 {
			t.Fatal("missing inset", x)
		}
	}
	for _, x := range []int{10, 39} {
		if alpha(x, p.lh-1) != 0 || alpha(x, p.lh-r-1) != 255 {
			t.Fatal("missing outer curve", x)
		}
	}
}
