package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stackedApp() (*app, *revisionPreview) {
	a := scrollApp()
	a.win, a.palette, a.h, a.focus = &window{}, &themes[0], 700, "code"
	d := a.doc()
	d.root = tiny("start\ncommon\nnew\nmore\nanchor\nadded\nend")
	d.saved = d.root
	old := &document{root: tiny("start\nremoved\ncommon\nold\nanchor\nend"), readOnly: true, carets: []cursor{point(0)}}
	p := &revisionPreview{draft: d, snapshot: d.root, split: true, right: true, leftTitle: "Staged · file", rightTitle: "Current draft"}
	a.revision = p
	p.install(revisionResult{old: old, hunks: []gitHunk{
		{old: 1, line: 1, removed: 1},
		{old: 3, line: 2, removed: 1, added: 2},
		{old: 5, line: 5, added: 1},
	}})
	a.bindEditor()
	return a, p
}

func TestStackedRows(t *testing.T) {
	a, p := stackedApp()
	if !p.stacked || a.handlers != &wrappedEditor || p.rowCount() != 9 {
		t.Fatal("narrow comparison kept two panes", p.stacked, p.rowCount())
	}
	// start, -removed, common, -old, +new, +more, anchor, +added, end
	draft := []bool{true, false, true, false, true, true, true, true, true}
	change := []int{-1, 0, -1, 1, 1, 1, -1, 2, -1}
	for row := range draft {
		if p.rightRows.has(row) != draft[row] {
			t.Fatal("wrong version at row", row)
		}
		h := p.hunkAt(row)
		if (h == nil) != (change[row] < 0) || h != nil && h != &p.hunks[change[row]] {
			t.Fatal("wrong change at row", row, h)
		}
		for _, p.right = range []bool{false, true} {
			shown := 0
			for _, side := range []bool{false, true} {
				if p.gaps(side).has(row) && !p.hides(side, row) {
					shown++
				}
			}
			if shown != 1 {
				t.Fatal("row drawn", shown, "times", row, p.right)
			}
		}
	}
	if got := p.title(); got != "Staged → Current draft · file" {
		t.Fatal(got)
	}
	var marks mapMarks
	marks.update(&a.changes, p, p.rowCount(), wrapIndex{})
	if want := []mapMark{{1, 2, 3}, {3, 6, 2}, {7, 8, 1}}; len(marks.runs) != 3 || marks.runs[0] != want[0] || marks.runs[1] != want[1] || marks.runs[2] != want[2] {
		t.Fatal("scrollbar marks", marks.runs)
	}
}

func TestStackedResize(t *testing.T) {
	a, p := stackedApp()
	narrow := a.w
	rows := p.revisionAlignment
	a.bindEditor()
	if p.revisionAlignment != rows {
		t.Fatal("rebuilt an unchanged layout")
	}
	for line := 0; line < p.draft.root.lines(); line++ {
		p.row = position(p.rightRows.view(line)) + .5
		a.w = 1500
		a.bindEditor()
		if k := a.wrapGrid(); k.rules[0].cols != k.rules[1].cols {
			t.Fatal("unchanged text would wrap differently", k.rules)
		}
		if p.stacked || a.handlers != &wrappedEditor || p.rightRows.source(int(p.row)) != line {
			t.Fatal("wide window", p.stacked, p.row, line)
		}
		a.w = narrow
		a.bindEditor()
		if !p.stacked || p.rightRows.source(int(p.row)) != line {
			t.Fatal("lost the line being read", p.row, line)
		}
	}
	// Showing the minimap can't undo the choice that made room for it.
	for a.w = 700; a.w < 1800; a.w++ {
		a.bindEditor()
		rows := p.revisionAlignment
		if a.bindEditor(); p.revisionAlignment != rows {
			t.Fatal("layout flickered between one and two panes", a.w)
		}
		if a.mapWidth() < minMapWidth {
			t.Fatal("lost the overview", a.w, p.stacked)
		}
		// Each side gives up half of the overview.
		least := splitMinColumns - 2 - a.mapWidth()/2/a.cw
		if edge, right := a.revisionPane(true); !p.stacked && (right-edge-a.documentGutter(p.draft))/a.cw < least {
			t.Fatal("cramped pane", a.w, right-edge)
		}
	}
}

func TestStackedClicks(t *testing.T) {
	a, p := stackedApp()
	y := func(row int) int {
		return a.editorList().origin() + a.visualRow(row)*a.lh + a.lh/2
	}
	x := a.Width + a.documentGutter(p.draft)
	for row, want := range []struct {
		right bool
		line  int
	}{{true, 0}, {false, 1}, {true, 1}, {false, 3}, {true, 2}, {true, 3}, {true, 4}, {true, 5}, {true, 6}} {
		a.mouse(event{kind: evDown, button: 1, x: x + 1, y: y(row)})
		a.mouse(event{kind: evUp, button: 1, x: x + 1, y: y(row)})
		d := a.doc()
		if p.right != want.right || d.root.prefix(d.main().Head).lines != want.line {
			t.Fatal("row", row, "focused", p.right, d.root.prefix(d.main().Head).lines)
		}
	}
	// The marker belongs to its change on both halves of a replacement.
	for _, row := range []int{3, 5} {
		if h, _ := a.revisionHit(x-p.markInset(), y(row)); h != &p.hunks[1] {
			t.Fatal("marker missed its change", row, h)
		}
	}
	// Typing goes to the draft, never the removed text.
	a.mouse(event{kind: evDown, button: 1, x: x + 1, y: y(3)})
	a.mouse(event{kind: evUp, button: 1, x: x + 1, y: y(3)})
	was := [2]*tree{p.old.root, p.draft.root}
	a.typed("X")
	if was != [2]*tree{p.old.root, p.draft.root} {
		t.Fatal("edited removed text")
	}
	a.mouse(event{kind: evDown, button: 1, x: x + 1, y: y(4)})
	a.mouse(event{kind: evUp, button: 1, x: x + 1, y: y(4)})
	a.typed("X")
	if line := p.draft.root; string(line.read(line.start(2), line.end(2))) != "Xnew" {
		t.Fatal("missed the added line", contents(line))
	}
}

func TestStackedStaging(t *testing.T) {
	root, run := gitFixture(t)
	name := "values.txt"
	write := func(s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	write("100\nkeep\nend\n")
	run("add", ".")
	run("commit", "-qm", "base")
	write("120\nkeep\nstaged\n")
	run("add", ".")
	a := historyApp(t, root)
	a.h = 550
	a.toggleGitView()
	a.openReview(entry{name: name, staged: true})
	waitReview(t, a)
	a.bindEditor()
	p := a.revision
	if p == nil || !p.stacked || len(p.hunks) != 2 {
		t.Fatal("missing stacked preview")
	}
	y := func(row int) int { return a.editorList().origin() + a.visualRow(row)*a.lh + 3 }
	for _, row := range []int{0, 1} {
		a.revisionPress(event{button: 1, ctrl: true, x: a.Width + 90, y: y(row)})
	}
	a.revisionPress(event{button: 3, x: a.Width + 90, y: y(1)})
	if m := a.treeMenu; m == nil || m.action(0).label != "Unstage Selection" || !m.git.selection.added[0] || !m.git.selection.removed[0] {
		t.Fatal("missing combined selection")
	}
	a.chooseTreeAction(0)
	waitGitAction(t, a)
	gitText(t, root, ":"+name, "100\nkeep\nstaged\n")
}

// Removed and unchanged lines scroll sideways together, so a click has to
// use the same position whichever version it lands on.
func TestStackedClickScrolledSideways(t *testing.T) {
	a, p := stackedApp()
	a.Wraps = map[string]bool{a.wrapPath(): false}
	p.old.root = tiny("start\n" + strings.Repeat("abcdefghij", 40) + "\ncommon\nold\nanchor\nend")
	a.bindEditor()
	if !p.stacked || a.handlers == &wrappedEditor {
		t.Fatal("expected one unwrapped column")
	}
	a.editorColumns().moveTo(120 * a.cw)
	x := a.Width + a.documentGutter(p.draft) + 5*a.cw
	y := a.editorList().origin() + a.lh + a.lh/2
	for _, right := range []bool{true, false} {
		p.right = right
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
		if want := len("start\n") + 125; p.right || p.old.main().Head != want {
			t.Fatal("click landed on", p.old.main().Head, "want", want)
		}
	}
}

func TestSplitMarksFollowMeasuredWraps(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.Width, a.scale, a.palette = 700, 800, 200, 1, &themes[0]
	a.full()
	text := strings.Repeat(strings.Repeat("word ", 40)+"\n", 40) + "last\n"
	p := &revisionPreview{split: true, working: true, draft: &document{root: tiny(text + "new\n"), carets: []cursor{point(0)}}}
	p.install(revisionResult{old: &document{root: tiny(text), readOnly: true}, hunks: []gitHunk{{old: 41, line: 41, added: 1}}})
	a.revision = p
	a.bindEditor()
	if a.handlers != &wrappedEditor {
		t.Fatal("comparison does not wrap")
	}
	at := func() float64 {
		a.list = nil
		a.drawSplitMarks(a.editorList(), p)
		if len(a.list) != 1 {
			t.Fatal("missing change marker", a.list)
		}
		return float64(a.list[0].y)
	}
	check := func() {
		t.Helper()
		s := a.editorList()
		inset := s.arrowHeight()
		row := a.visualRow(p.changeRow(&p.hunks[0]))
		want := float64(s.top()+inset) + float64(row)*float64(s.height-2*inset)/float64(s.count)
		if got := at(); got < want-6 || got > want+6 {
			t.Fatalf("marker at %.0f, change at %.0f of %d rows", got, want, s.count)
		}
	}
	a.prefs.ScrollPastEnd = false
	waitWrappedMap(t, a)
	check()
	w := a.wrapGrid()
	for line := 0; line < 40; line += 8 {
		w.ensure(line, line+8)
		check()
	}
	if a.editorList().count < 100 {
		t.Fatal("lines did not wrap", a.editorList().count)
	}
}

func TestStackedMinimap(t *testing.T) {
	a, p := stackedApp()
	// Removed lines come from the old version, everything else from the draft.
	want := "start\nremoved\ncommon\nold\nnew\nmore\nanchor\nadded\nend"
	check := func() {
		t.Helper()
		ctx := context.Background()
		k := a.mapKey(a.mapDocument())
		job := k.wrap.mapLayout()
		got := k.rasterWrapped(ctx, job, 0, mapRows, nil)
		wrap := newMapReference(t, k, want, job)
		if !bytes.Equal(got, wrap) {
			t.Fatal("overview differs from one column of text")
		}
	}
	check()
	// A wrapped removal takes the other raster path.
	long := strings.Repeat("word ", 60)
	p.old.root = tiny("start\n" + long + "\ncommon\nold\nanchor\nend")
	want = strings.Replace(want, "removed", long, 1)
	a.bindEditor()
	check()

	// Only separate panes get a divider. Changed lines are tinted across
	// their own column.
	a.scale = 1
	for _, w := range []int{a.w, 1500} {
		a.w = w
		a.full()
		a.bindEditor()
		waitWrappedMap(t, a)
		a.list = nil
		s := a.editorList()
		a.drawMinimap(s)
		panel, divider := a.mapPanel(s), false
		for _, q := range a.list {
			divider = divider || int(q.x) == a.px(panel.x+panel.w/2) && q.w == 1
		}
		if panel.w == 0 || divider == p.stacked {
			t.Fatal("wrong overview divider", w, panel.w, divider, p.stacked)
		}
		red, green := 0, 0
		for _, q := range a.list {
			x, width := panel.x, panel.w
			switch q.color {
			case a.red.opacity(80):
				red++
				if !p.stacked {
					width /= 2
				}
			case a.gitNew.opacity(80):
				green++
				if !p.stacked {
					x, width = x+width/2, width-width/2
				}
			default:
				continue
			}
			if int(q.x) != x || int(q.w) != width {
				t.Fatal("tint in the wrong column", w, q)
			}
		}
		if red != 2 || green != 2 {
			t.Fatal("missing line backgrounds", w, red, green)
		}
	}
}

// Raster the same rows as one plain wrapped document.
func newMapReference(t *testing.T, k mapKey, text string, job *wrapLayout) []byte {
	t.Helper()
	root := tiny(text)
	if job.index.view(k.count) == k.count {
		ref := mapKey{root: root, palette: k.palette, kind: k.kind, size: k.size, count: root.lines()}
		return ref.raster(context.Background(), 0, ref.count, nil)
	}
	ref := mapKey{root: root, palette: k.palette, kind: k.kind, size: k.size, count: root.lines()}
	one := &wrapLayout{wrapKey: job.wrapKey}
	one.revision, one.split, one.open, one.alignment = false, false, nil, nil
	one.roots[0], one.roots[1] = root, nil
	return ref.rasterWrapped(context.Background(), one, 0, mapRows, nil)
}
