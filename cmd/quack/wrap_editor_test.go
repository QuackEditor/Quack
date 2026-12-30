package main

import (
	"strings"
	"testing"
)

func wrapApp(name, text string, cols int) *app {
	a := scrollApp()
	a.prefs.WordWrap = wrapOff
	a.prefs.Minimap = false
	a.prefs.EnableLSP = false
	a.focus = "code"
	a.current().Name = name
	d := a.doc()
	d.root = tiny(text)
	d.saved = d.root
	a.w = a.codeX() + cols*a.cw + scrollW + 2
	a.key(event{alt: true, key: "Z"})
	a.stopScroll()
	return a
}
func TestWrapMovementAndHit(t *testing.T) {
	a := wrapApp("a.md", "hello world again\nend", 8)
	d := a.doc()
	if a.editor() != &wrappedEditor || a.editorList().count != 4 {
		t.Fatal(a.editorList().count)
	}
	for _, step := range []struct {
		key     string
		at, row int
	}{
		{"End", 6, 0}, {"End", 6, 0}, {"Home", 0, 0}, {"Down", 6, 1}, {"Home", 6, 1}, {"Home", 6, 1},
		{"Right", 7, 1}, {"Down", 13, 2}, {"Down", 19, 3}, {"Up", 13, 2},
	} {
		a.key(event{key: step.key})
		row, ok := a.wrapPosition(d.wrap, d.main().Head)
		if !ok || d.main().Head != step.at || row != step.row {
			t.Fatalf("%s got %d,%d want %d,%d", step.key, d.main().Head, row, step.at, step.row)
		}
	}
	a.stopScroll()
	*a.editorList().pos = 0
	y := a.editorList().origin() + a.lh + 1
	if pos := a.at(a.codeX()+a.cw, y); pos != 7 {
		t.Fatal(pos)
	}
	if line, _, ok := a.textLineAt(a.codeX(), y); !ok || line != 0 {
		t.Fatal(line, ok)
	}
	if span, b, ok := a.symbolAt(a.codeX()+a.cw, y); !ok || b.x != a.codeX() || span.lo() != 6 {
		t.Fatal(span, b, ok)
	}
	d.set(point(1))
	a.key(event{shift: true, key: "Down"})
	if d.main() != (cursor{1, 7}) {
		t.Fatal(d.main())
	}
	a.typed("X")
	if contents(d.root) != "hXorld again\nend" {
		t.Fatal(contents(d.root))
	}
	a.key(event{ctrl: true, key: "Z"})
	if d.root != d.saved {
		t.Fatal("undo")
	}
	a.key(event{alt: true, key: "Z"})
	if d.wrap != nil || a.editor() != &plainEditor || d.root != d.saved {
		t.Fatal("disable")
	}
}
func TestWrapCodeAndResize(t *testing.T) {
	a := wrapApp("a.go", "  abc def ghi jkl\n  abc def ghi jkl", 10)
	d := a.doc()
	a.navigate(event{key: "Down"})
	w := d.wrap
	s := w.segment(1, 0)
	if s.indent != min(5, 2+d.indent.size()) || d.main().Head != s.from {
		t.Fatal(s, d.main())
	}
	y := a.editorList().origin() + a.lh + 1
	if col := a.sourceColumnAt(a.codeX()+(s.indent+1)*a.cw, y); col != s.from+1 {
		t.Fatal(col)
	}
	a.w += 300
	if a.editorList().count != 2 || d.wrap == w || d.root != d.saved {
		t.Fatal("resize")
	}
	a.prefs.WordWrap = wrapOn
	a.setWrap("a.go", false)
	if a.editor() != &plainEditor {
		t.Fatal("explicit off")
	}
	a.runCommand(command{id: defaultWordWrap})
	if a.editor() != &wrappedEditor || len(a.Wraps) != 0 {
		t.Fatal("reset")
	}
}

func TestWrapViewportMeasuresVisualRows(t *testing.T) {
	line := strings.Repeat("word ", 1000) + "\n"
	a := wrapApp("notes.md", strings.Repeat(line, 100), 80)
	d := a.doc()
	d.row = 50
	a.editorList()
	for _, width := range []int{380, 200, 320} {
		a.resizeSidebar(width)
		s := a.editorList()
		w := d.wrap
		// Each paragraph is taller than two pages, so the current and
		// previous ones suffice even with a page of overscan on both sides.
		if len(w.measured) != 1 || w.measured[0] != (wrapRange{49, 51}) {
			t.Fatal("measured offscreen paragraphs", w.measured)
		}
		for row := int(*s.pos) - s.pageRows(); row < int(*s.pos)+2*s.pageRows(); row++ {
			seg := w.segment(row, 0)
			if !seg.valid || seg.to-seg.from > w.rules[0].cols+1 {
				t.Fatal("incomplete viewport", row, seg)
			}
		}
	}
}

func TestWrapWaitAndCancel(t *testing.T) {
	a := wrapApp("a.txt", strings.Repeat("x ", 300000), 29)
	d := a.doc()
	a.navigate(event{ctrl: true, key: "End"})
	if a.wrapWork == nil || d.main().Head != 0 {
		t.Fatal("premature jump")
	}
	a.navigate(event{key: "Right"})
	if a.wrapWork != nil || d.main().Head != 1 {
		t.Fatal("cancel")
	}
	a.land(jumpTarget{at: d.root.len() - 2})
	for i := 0; i < 200 && a.wrapWork != nil; i++ {
		a.advanceWrap()
	}
	if d.main().Head != d.root.len()-2 || !d.wrap.breaks(0, 0).complete() {
		t.Fatal(d.main())
	}
	a.typed("!")
	if a.wrapWork != nil || d.main().Head != 600000-1 {
		t.Fatal("lost prefix", d.main())
	}
}
func TestWrapSplitAlignment(t *testing.T) {
	a := wrapApp("a.md", "short", 18)
	g := gitDelta{before: []string{"a very long line with words\n", "end"}, after: []string{"short\n", "end"}, hunks: []gitHunk{{removed: 1, added: 1}}}
	p, err := snapshotComparison(stagedFile{}, g, "a.md", "old", "new")
	must(t, err)
	a.revision = p
	a.bindEditor()
	s := a.editorList()
	w := p.wrap
	if s.count < 4 || w.segment(1, 1).t != nil || w.segment(1, 0).t == nil || w.segment(s.count-1, 1).line != 1 {
		t.Fatal(s, w.index)
	}
	p.right = true
	a.navigate(event{key: "Down"})
	if p.draft.main().Head != 6 {
		t.Fatal(p.draft.main())
	}
	a.navigate(event{key: "Up"})
	if p.draft.main().Head != 0 {
		t.Fatal("skipped short side", p.draft.main())
	}
}

func TestWrapCompactPatch(t *testing.T) {
	a := wrapApp("draft.go", "untouched", 16)
	a.review = &gitReview{item: entry{name: "docs.md"}, reviewData: reviewData{lines: []reviewLine{{'-', 42, "hello world one two three four five"}, {'+', 43, "short"}}}}
	a.focus = "review"
	a.key(event{key: "Z", alt: true})
	r := a.review
	s := a.reviewList()
	if r.wrap == nil || s.count < 3 {
		t.Fatal(s)
	}
	a.reviewMouse(event{kind: evDown, button: 1, x: a.Width + 100, y: s.origin() + a.lh + 1})
	if r.head != 0 || r.sub != 1 || !r.selection().removed[42] {
		t.Fatal(r.head, r.sub)
	}
	a.reviewKey(event{key: "Up"})
	if r.head != 0 || r.sub != 0 {
		t.Fatal("visual up")
	}
	a.setWrap("docs.md", true)
	if r.wrap != nil || !a.Wraps["draft.go"] {
		t.Fatal("review toggle affected underlying tab")
	}
}

func TestWrapMergeScroll(t *testing.T) {
	// The versions share the height of the longer one. The result uses its own.
	a := scrollApp()
	a.prefs.WordWrap = wrapOn
	long := strings.Repeat("word ", 40)
	c := mergeFixture(long+"\nend", "short\nend", "short\nend")
	v, _ := a.mergeView(c)
	rows := v.lineRows(0, 0)
	if rows < 3 || v.lineRows(1, 0) != 1 || v.screenRow(false, 1) != rows || v.screenRow(true, 1) != 1 {
		t.Fatal(rows, v.tops, v.resultTops)
	}
	for row, want := range map[int][2]int{0: {0, 0}, rows - 1: {0, rows - 1}, rows: {1, 0}} {
		if line, sub := v.lineAt(false, row); line != want[0] || sub != want[1] {
			t.Fatal(row, line, sub)
		}
	}
}

func TestWrapUpAcrossOpenHunk(t *testing.T) {
	a := wrapApp("a.md", "hello world again\nend", 8)
	a.changes.open = &gitHunk{line: 1, removed: 1}
	a.changes.before = tiny("removed")
	d := a.doc()
	d.set(point(d.root.start(1)))
	a.moveWrapped(d.carets, "Up", 1, false)
	if d.main() != point(12) {
		t.Fatal("expected to land on the last wrapped segment", d.main())
	}
}
