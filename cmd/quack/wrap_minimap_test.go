package main

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func wrappedMapApp(name, text string) *app {
	a := wrapApp(name, text, 40)
	a.palette = &themes[0]
	a.scale = 163.0 / 96
	a.prefs.Minimap = true
	a.w += a.prefs.MinimapWidth - scrollW
	a.h = bar + statusHeight + 450
	a.full()
	return a
}

func waitWrappedMap(t *testing.T, a *app) {
	t.Helper()
	m := &a.minimap
	t.Cleanup(m.stop)
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		a.pollMinimap(time.Now().Add(time.Second))
		if m.result == nil && m.have == a.mapKey(a.mapDocument()) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no map result")
}

func TestWrappedMinimapSpacing(t *testing.T) {
	a := wrappedMapApp("example.txt", strings.Repeat("x", 60))
	a.w = a.codeX() + 60*a.cw + a.prefs.MinimapWidth + 2 + 5
	if got := a.editorList().count; got != 1 {
		t.Fatalf("with 5px extra space got %d rows, want 1", got)
	}
	a.w--
	if got := a.editorList().count; got != 2 {
		t.Fatalf("with 4px extra space got %d rows, want 2", got)
	}
}

func TestWrappedMinimapSidebarDrag(t *testing.T) {
	a := wrappedMapApp("notes.md", strings.Repeat(strings.Repeat("word ", 80)+"\n", 200))
	a.w = 1300
	d := a.doc()
	a.changes.name, a.changes.snapshot = a.activeName(), d.root
	a.changes.hunks = []gitHunk{{line: 50, added: 1}}
	waitWrappedMap(t, a)
	m := &a.minimap
	original, rows := m.have, m.rows
	s := a.editorList()
	*s.pos = position(rows.view(50)) + 2.25
	a.editorList()
	y := a.h / 2
	a.mouse(event{kind: evDown, x: a.Width, y: y, button: 1})
	// Drag past the minimap collapse threshold and back, then reverse again.
	for _, width := range []int{380, a.maxSidebarWidth(), 260, 600, 350} {
		old := d.wrap
		anchor := old.segment(int(old.pos), 0).from
		a.mouse(event{kind: evMouse, x: (width + a.Width) / 2, y: y})
		a.mouse(event{kind: evMouse, x: width, y: y})
		if a.Width != width || d.wrap != old {
			t.Fatal("motion missed the divider or reflowed an intermediate width", width)
		}
		a.pollMinimap(time.Now())
		s = a.editorList()
		top := d.wrap.segment(int(*s.pos), 0)
		if d.wrap.rules[0].cols == old.rules[0].cols || !top.contains(anchor, false) || *s.pos-position(int(*s.pos)) != .25 {
			t.Fatal("lost live reflow or scroll anchor", width, top)
		}
		if !a.mapReady() || m.want != original || m.rows != rows || m.result != nil || !m.due.IsZero() {
			t.Fatal("rebuilt or discarded the minimap while dragging", width)
		}
	}
	a.mouse(event{kind: evUp, x: a.Width, y: y, button: 1})
	waitWrappedMap(t, a)
	if m.have.wrap != d.wrap || m.rows == rows || m.rows != d.wrap.index.rows {
		t.Fatal("final minimap and editor widths differ")
	}
}

func TestWrappedMinimapStableTrack(t *testing.T) {
	// The long paragraph sits beyond the editor's initial measured range.
	a := wrappedMapApp("example.txt", strings.Repeat("short\n", 70)+strings.Repeat("word ", 960)+"\n"+strings.Repeat("short\n", 54))
	d := a.doc()
	a.editorList()
	if d.wrap.breaks(70, 0) != nil {
		t.Fatal("expected initially unmeasured paragraph")
	}
	waitWrappedMap(t, a)
	m := &a.minimap
	for _, past := range []bool{false, true} {
		a.prefs.ScrollPastEnd = past
		s := a.editorList()
		if s.count != 70+120+55 || m.samples != s.count {
			t.Fatal("visual row count", s.count, m.samples)
		}
		var first quad
		lastTop, height := 0, 0
		for i := 0; i <= 100; i++ {
			s.moveTo(i * s.limit() / 100)
			s = a.editorList()
			top, thumb := s.thumb()
			a.list = a.list[:0]
			a.drawMinimap(s)
			_, texture, _ := minimapLayers(t, a.list)
			if i == 0 {
				first, height = texture, thumb
			}
			if top < lastTop || thumb != height || first != texture || s.count != m.samples {
				t.Fatalf("track moved at step %d, thumb %d -> %d, texture %v -> %v", i, height, thumb, first, texture)
			}
			lastTop = top
			a.pollMinimap(time.Now())
			if m.result != nil || !m.due.IsZero() {
				t.Fatal("scroll caused reraster")
			}
		}
		a.prefs.SmoothFactor = 1
		a.startDrag(s, lastTop+2, "minimap")
		a.dragList(s, s.top()+2+(s.height-height)/2)
		base, sub := d.wrap.index.source(int(*s.pos))
		if base != 70 || sub <= 0 || math.Abs(float64(s.offset()-s.limit()/2)) > float64(a.lh) {
			t.Fatal("missed visual midpoint", base, sub, s.offset())
		}
		a.dragList(s, s.top()+s.height)
		if s.offset() != s.limit() {
			t.Fatal("cannot reach bottom")
		}
		a.drag = ""
	}
}

func TestWrappedMinimapSegments(t *testing.T) {
	a := wrappedMapApp("a.go", "  "+strings.Repeat("x", 40)+" end\nshort")
	d := a.doc()
	k := a.mapKey(d)
	job := k.wrap.mapLayout()
	pixels := k.rasterWrapped(context.Background(), job, 0, mapRows, nil)
	if len(pixels) != 3*mapStride {
		t.Fatal("missing continuation", len(pixels))
	}
	s := job.segment(1, 0)
	row := pixels[mapStride : 2*mapStride]
	if s.indent <= 0 || !bytes.Equal(row[:4*s.indent], make([]byte, 4*s.indent)) || row[4*s.indent+3] == 0 || row[4*(s.indent+s.to-s.from)+3] != 0 || pixels[2*mapStride+3] == 0 {
		t.Fatal("wrong continuation placement", s)
	}
	waitWrappedMap(t, a)
	before := a.minimap.have
	d.set(point(d.root.len()))
	d.typeText("!", false)
	first, end := a.mapKey(d).dirtyRows(before, d.mapEdits)
	if first != 2 || end != 3 {
		t.Fatal("expected just the edited visual row", first, end)
	}
	waitWrappedMap(t, a)
	if a.minimap.first != 2 || a.minimap.samples != 3 {
		t.Fatal("incremental sample changed the map height")
	}
	d.set(point(0))
	d.typeText(strings.Repeat("x", 90), false)
	waitWrappedMap(t, a)
	if a.minimap.samples <= 3 || before == a.minimap.have {
		t.Fatal("edit left old breaks")
	}
	a.w += 2000
	waitWrappedMap(t, a)
	if a.minimap.samples != 2 || a.editorList().count != 2 {
		t.Fatal("resize left old breaks")
	}
	a.setWrap(a.wrapPath(), false)
	waitWrappedMap(t, a)
	if a.minimap.have.wrap != nil || d.wrap != nil {
		t.Fatal("stale wrapped map")
	}
}

func TestWrappedMinimapSplitAndInline(t *testing.T) {
	a := wrappedMapApp("example.txt", "short\nend")
	a.w = 1400
	d := a.doc()
	p := &revisionPreview{draft: d, snapshot: d.root, split: true}
	a.revision = p
	p.install(revisionResult{old: &document{root: tiny(strings.Repeat("x", 110) + "\nend"), readOnly: true}, hunks: []gitHunk{{added: 1, removed: 1}}})
	a.bindEditor()
	k := a.mapKey(d)
	job := k.wrap.mapLayout()
	pixels := k.rasterWrapped(context.Background(), job, 0, mapRows, nil)
	count := job.index.view(k.count)
	if count < 4 || len(pixels) != count*mapStride {
		t.Fatal("missing split rows", count)
	}
	for i := 0; i < count; i++ {
		row := pixels[i*mapStride : (i+1)*mapStride]
		if row[3] == 0 || (row[mapStride-mapPaneBytes+3] != 0) != (i == 0 || i == count-1) {
			t.Fatal("bad split padding", i)
		}
	}
	var marks mapMarks
	marks.update(&a.changes, p, count, job.index)
	if !slices.Equal(marks.runs, []mapMark{{0, count - 1, 2}}) {
		t.Fatal("marker missed continuations", marks.runs)
	}
	p.right = true
	if k != a.mapKey(a.mapDocument()) {
		t.Fatal("focus changed split map")
	}
	p.toggleSplit()
	p.open = &p.hunks[0]
	k = a.mapKey(a.mapDocument())
	job = k.wrap.mapLayout()
	pixels = k.rasterWrapped(context.Background(), job, 0, mapRows, nil)
	count = job.index.view(k.count)
	if count < 5 || pixels[(count-3)*mapStride+3] != 0 || pixels[(count-2)*mapStride+3] == 0 {
		t.Fatal("bad inline header or replacement", count)
	}
}

func TestWrappedMinimapLongLines(t *testing.T) {
	text := strings.Repeat("a\t😀. é\r\n", 8500) + strings.Repeat("word ", 48000) + "\nend"
	a := wrappedMapApp("example.txt", text)
	k := a.mapKey(a.doc())
	job := k.wrap.mapLayout()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if k.rasterWrapped(ctx, job, 0, mapRows, nil) != nil {
		t.Fatal("ignored cancellation")
	}
	waitWrappedMap(t, a)
	w := a.doc().wrap
	s := a.editorList()
	if len(w.index.rows.runs) > 4 || !w.breaks(8500, 0).complete() || s.count != 8500+6000+1 || a.minimap.samples != mapRows {
		t.Fatal("incomplete giant layout", s.count)
	}
	s.moveTo((8500 + 5500) * s.stride)
	s = a.editorList()
	if seg := w.segment(int(*s.pos), 0); !seg.valid || seg.sub != 5500 || seg.from != len(text)-len("\nend")-500*40 {
		t.Fatal("missing visual target", seg)
	}
}

func TestWrappedMinimapAnchor(t *testing.T) {
	a := wrappedMapApp("example.txt", strings.Repeat(strings.Repeat("abcd ", 16)+"\n", 500))
	s := a.editorList()
	w := a.doc().wrap
	s.moveTo(241*s.stride + s.stride/4)
	s = a.editorList()
	before := w.segment(int(w.pos), 0)
	fraction := w.pos - position(int(w.pos))
	a.scrollPage(s, 6)
	goal := w.segment(int(s.destination()/float64(s.stride)), 0)
	waitWrappedMap(t, a)
	s = a.editorList()
	after := w.segment(int(w.pos), 0)
	target := w.segment(int(s.destination()/float64(s.stride)), 0)
	if after.from != before.from || fraction != w.pos-position(int(w.pos)) || goal.from != target.from || int(a.wheel.limit) != s.limit() {
		t.Fatal("lost scroll anchors", before.from, after.from, goal.from, target.from, s.limit(), a.wheel.limit)
	}
}

// An undo restores an immutable tree. Before the worker has finished,
// the editor only knows the wraps near its viewport. The uploaded map
// must keep its own scale, scroll position and Git marks in that frame.
func TestWrappedMinimapUndo(t *testing.T) {
	text := strings.Repeat("short\n", 60) + strings.Repeat(strings.Repeat("abcd ", 159)+"\n", 20) + strings.Repeat("short\n", 60)
	for _, where := range []string{"top", "inside", "bottom"} {
		a := wrappedMapApp("example.txt", text)
		a.changes.hunks = []gitHunk{{line: 68, added: 1}}
		d := a.doc()
		switch where {
		case "inside":
			d.set(point(d.root.start(70) + 320))
		case "bottom":
			d.set(point(d.root.len()))
		}
		d.typeText("x", false)
		waitWrappedMap(t, a)
		s := a.editorList()
		switch where {
		case "inside":
			s.moveTo((d.wrap.index.view(70)+4)*s.stride + s.stride/4)
		case "bottom":
			s.moveTo((s.count - s.pageRows() + 1) * s.stride)
		}
		frame := func() []quad {
			v := a.editorList()
			a.list = a.list[:0]
			a.drawMinimap(v)
			return slices.Clone(a.list)
		}
		want := frame()
		for _, redo := range []bool{false, true, false} {
			d.history(redo)
			a.wrappedReveal()
			a.pollMinimap(time.Now())
			if a.minimap.due.IsZero() {
				t.Fatal("expected deferred map refresh")
			}
			if got := frame(); !slices.Equal(got, want) {
				h1, tex1, _ := minimapLayers(t, want)
				h2, tex2, _ := minimapLayers(t, got)
				t.Fatalf("%s redo=%t: handle %v -> %v, texture %v -> %v, quads %d -> %d", where, redo, h1, h2, tex1, tex2, len(want), len(got))
			}
			waitWrappedMap(t, a)
			if !slices.Equal(frame(), want) {
				t.Fatal("map changed after equal-height refresh")
			}
		}
	}
}

func TestWrappedMinimapChangesHeightOnPublish(t *testing.T) {
	a := wrappedMapApp("example.txt", strings.Repeat("short\n", 140))
	d := a.doc()
	waitWrappedMap(t, a)
	initial := a.minimap.rows
	s := a.editorList()
	_, height := s.thumb()
	d.typeText(strings.Repeat("abcd ", 800), false)
	a.editorList()
	a.pollMinimap(time.Now())
	if d.wrap.index.rows != nil || a.minimap.rows != initial {
		t.Fatal("discarded published geometry while recomputing")
	}
	shown, at, live := a.displayedTrack(a.editorList(), 0)
	if _, h := shown.thumbAt(at); live == nil || h != height {
		t.Fatal("rescaled old map")
	}
	waitWrappedMap(t, a)
	s = a.editorList()
	_, taller := s.thumb()
	if height <= taller || a.minimap.rows == initial {
		t.Fatal("did not update height with new texture")
	}
	d.history(false)
	a.wrappedReveal()
	a.pollMinimap(time.Now())
	shown, at, live = a.displayedTrack(a.editorList(), 0)
	if _, h := shown.thumbAt(at); live == nil || h != taller {
		t.Fatal("undo rescaled old map")
	}
	a.prefs.SmoothFactor = 1
	s = a.editorList()
	a.startDrag(s, s.top()+1, "minimap")
	a.dragList(s, s.top()+s.height)
	if s.offset() != s.limit() {
		t.Fatal("cannot drag to bottom during refresh", s.offset(), s.limit())
	}
	waitWrappedMap(t, a)
	if _, h := a.editorList().thumb(); h != height {
		t.Fatal("did not restore thumb after undo")
	}
}
