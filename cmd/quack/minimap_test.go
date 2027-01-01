package main

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestMinimapSamples(t *testing.T) {
	// Cross the initial background-index boundary, with highly uneven rows.
	text := strings.Repeat("x\n", 150000) + strings.Repeat("a", 1<<20) + "\n" + strings.Repeat("\treturn 123\r\n", 70000)
	d, err := loadDoc(fixture(t, "huge.go", text))
	must(t, err)
	defer d.close()
	a := scrollApp()
	a.current().doc = d
	a.palette = &themes[0]
	a.pollMinimap(time.Now())
	if a.minimap.result != nil {
		t.Fatal("started before index handoff")
	}
	waitForIndex(t, d)
	s := d.src.samples
	if s == nil || len(s.starts) > 2*mapRows || s.step < 2 {
		t.Fatal("unbounded line sampling")
	}
	for i, off := range s.starts {
		if off != d.root.start(i*s.step) {
			t.Fatalf("sample %d has wrong byte position", i)
		}
	}
	before := d.src.cache.pages
	k := a.mapKey(d)
	pixels := k.raster(context.Background(), 0, mapRows, nil)
	if len(pixels) != mapStride*mapRows || pixels[3] == 0 || pixels[(mapRows-2)*mapStride+4*k.size+3] == 0 {
		t.Fatal("missing sampled lines")
	}
	if s.last != len(text) || !bytes.Equal(pixels[(mapRows-1)*mapStride:], make([]byte, mapStride)) {
		t.Fatal("the empty final line was replaced by an earlier sample")
	}
	if before != d.src.cache.pages {
		t.Fatal("minimap evicted a cached editor page")
	}
	// The second displayed row lands between two sparse line starts.
	// Editing its actual source line must invalidate this sample, too.
	d.mapEdits = &mapEdits{}
	at := d.root.lineOffset(k.sample(1), true)
	d.set(point(at + 1))
	d.typeText("edit", false)
	next := a.mapKey(d)
	first, end := next.dirtyRows(k, d.mapEdits)
	if first != 1 || end != 2 {
		t.Fatal("missed edited sample", first, end)
	}
	row := next.raster(context.Background(), first, end, nil)
	if row[3] == 0 {
		t.Fatal("sample started midway through an edited line")
	}
	copy(pixels[first*mapStride:], row)
	if !bytes.Equal(pixels, next.raster(context.Background(), 0, mapRows, nil)) {
		t.Fatal("stale large-file sample")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(k.raster(ctx, 0, mapRows, nil)) != 0 {
		t.Fatal("ignored cancellation")
	}
}

func TestMinimapTextAndEdits(t *testing.T) {
	a := scrollApp()
	a.current().Name = "file"
	a.palette = &themes[1]
	d := a.doc()
	d.root = tiny("func x() {\n\treturn 10\n}\n")
	d.indent.Size = 4
	plain := a.mapKey(d).raster(context.Background(), 0, 1, nil)
	if !bytes.Equal(plain[:3], []byte{byte(a.fg >> 16), byte(a.fg >> 8), byte(a.fg)}) {
		t.Fatal("highlighted a keyword in an extensionless file")
	}
	a.current().Name = "main.go"
	k := a.mapKey(d)
	pixels := k.raster(context.Background(), 0, k.count, nil)
	row := pixels[mapStride : 2*mapStride]
	if !bytes.Equal(row[:16], make([]byte, 16)) || row[4*10+3] != 0 {
		t.Fatal("lost indentation or space")
	}
	for i := 4; i < 10; i++ {
		if row[i*4+3] == 0 || row[i*4] != byte(a.purple>>16) {
			t.Fatal("keyword stroke", i)
		}
	}
	d.mapEdits = &mapEdits{}
	d.set(point(d.root.start(1) + 1))
	d.typeText("x", false)
	d.typeText("y", false)
	next := a.mapKey(d)
	first, end := next.dirtyRows(k, d.mapEdits)
	if first != 1 || end != 2 {
		t.Fatal("rebuilt unrelated rows", first, end)
	}
	copy(pixels[first*mapStride:], next.raster(context.Background(), first, end, nil))
	if !bytes.Equal(pixels, next.raster(context.Background(), 0, next.count, nil)) {
		t.Fatal("stale edit")
	}
	d.eol = "\n"
	d.typeText("\n", false)
	if d.mapEdits != nil {
		t.Fatal("retained stale line numbering")
	}
	d.history(false)
	if d.mapEdits != nil {
		t.Fatal("undo must invalidate")
	}
}

func TestMinimapInteractions(t *testing.T) {
	for _, past := range []bool{false, true} {
		a := scrollApp()
		a.prefs.ScrollPastEnd = past
		a.h = bar + statusHeight + 540
		a.palette = &themes[0]
		a.win = &window{}
		d := a.doc()
		before := d.main()
		s := a.editorList()
		p := a.mapPanel(s)
		x := p.x + 18
		if p.w != a.prefs.MinimapWidth || p.x+p.w != a.w || a.codeRight() != p.x || a.editorColumns().height != p.x-a.codeX() {
			t.Fatal("inconsistent viewport")
		}
		y := p.y + p.h/2
		a.mouse(event{kind: evDown, button: 1, x: x, y: y, clicks: 1})
		if a.drag != "minimap" || s.offset() != 0 || !a.scrolling() {
			t.Fatal("minimap press should start scrolling without jumping")
		}
		a.animateScroll(a.wheel.input.Add(time.Second))
		if abs(s.offset()-s.limit()/2) > a.lh {
			t.Fatal("missed midpoint", s.offset(), s.limit())
		}
		a.mouse(event{kind: evMouse, x: x, y: a.h})
		a.mouse(event{kind: evUp, button: 1, x: x, y: a.h})
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.offset() != s.limit() {
			t.Fatal("unreachable bottom")
		}
		at := s.offset()
		top, _ := s.thumb()
		y = top + 3
		a.mouse(event{kind: evDown, button: 1, x: x, y: y, clicks: 2})
		a.mouse(event{kind: evMouse, x: x, y: y})
		if s.offset() != at {
			t.Fatal("jumped on grab")
		}
		a.mouse(event{kind: evMouse, x: x, y: bar})
		a.mouse(event{kind: evUp, button: 1, x: x, y: bar})
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.offset() != 0 || d.main() != before || a.drag != "" {
			t.Fatal("drag changed caret or missed top")
		}
		a.prefs.Minimap = false
		if a.codeRight() != a.w-scrollW {
			t.Fatal("hidden map reserved space")
		}
		a.prefs.Minimap = true
		a.w = a.codeX() + mapMinColumns*a.cw + minMapWidth
		if a.mapWidth() != minMapWidth || a.editorColumns().height != mapMinColumns*a.cw {
			t.Fatal("minimap reserved extra space for the scrollbar")
		}
		a.w--
		if a.mapWidth() != 0 || a.codeRight() != a.w-scrollW || a.editorRegion(a.w-6, bar+6) != editorScrollbar {
			t.Fatal("missing scrollbar in a narrow window")
		}
	}
}

func minimapLayers(t *testing.T, list []quad) (handle, texture quad, overlays []quad) {
	t.Helper()
	i := slices.IndexFunc(list, func(q quad) bool { return q.u == -2 })
	if i < 1 {
		t.Fatal("missing minimap texture or viewport background")
	}
	return list[i-1], list[i], list[i+1:]
}

func TestMinimapWindowResize(t *testing.T) {
	for _, past := range []bool{false, true} {
		a := problemsApp(t)
		a.win = &window{}
		a.scale, a.palette = 163.0/96, &themes[0]
		a.h = bar + statusHeight + 1440
		a.prefs.ScrollPastEnd = past
		d := a.doc()
		d.root = tiny(strings.Repeat("x\n", 5000))
		waitWrappedMap(t, a)
		original := a.minimap.have
		a.changes.hunks = []gitHunk{{line: 2500, added: 1}}
		a.session.problems.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{
			"demo.ts": {problemAtLine(lspbridge.Error, 2500, 0, "error")},
		}})
		draw := func() quad {
			a.full()
			a.list = a.list[:0]
			a.drawMinimap(a.editorList())
			_, texture, layers := minimapLayers(t, a.list)
			problem, change := layers[len(layers)-2], layers[len(layers)-1]
			if change.color != a.gitNew || problem.color != a.red || change.y != problem.y ||
				int(change.h) != a.px(2) || change.h != problem.h ||
				math.Abs(float64(change.y-texture.y)-float64(texture.h)/2) > 3 {
				t.Fatalf("markers lost position or thickness: %+v %+v %+v", problem, change, texture)
			}
			return texture
		}
		first := draw()
		for _, height := range []int{610, 520, 265, 150, 720, 470, 1440} {
			a.win.resizeUntil = time.Now().Add(time.Second)
			a.h = bar + statusHeight + height
			a.pollMinimap(time.Now())
			q := draw()
			if abs(int(q.v)) != mapRows || q.v != first.v || q.color != first.color {
				t.Fatalf("changed samples during resize from %+v to %+v", first, q)
			}
			frame := slices.Clone(a.list)
			a.win.resizeUntil = time.Time{}
			a.paint = false
			a.pollMinimap(time.Now())
			if a.paint || a.minimap.result != nil || !a.minimap.due.IsZero() || a.minimap.have != original {
				t.Fatal("height change scheduled minimap work after resize")
			}
			if draw() != q || !slices.Equal(frame, a.list) {
				t.Fatal("minimap changed after resize stopped")
			}
		}
	}
}

func TestWrappedMinimapWindowResize(t *testing.T) {
	a := wrappedMapApp("example.txt", strings.Repeat(strings.Repeat("abcd ", 27)+"\n", 200))
	a.win = &window{}
	waitWrappedMap(t, a)
	original := a.minimap.have
	rows := a.minimap.rows
	a.h = bar + statusHeight + 150
	a.editorList()
	a.pollMinimap(time.Now())
	if a.minimap.have != original || a.minimap.rows != rows || a.minimap.result != nil || !a.minimap.due.IsZero() {
		t.Fatal("a height change invalidated the wrapped layout")
	}
	a.win.resizeUntil = time.Now().Add(time.Second)
	for _, width := range []int{60, 120, 200, 320} {
		a.w += width
		a.editorList()
		a.pollMinimap(time.Now())
		if a.mapKey(a.doc()).wrap == original.wrap {
			t.Fatal("editor did not reflow")
		}
		if a.minimap.result != nil || a.minimap.want != original || !a.mapReady() {
			t.Fatal("replaced the wrapped map during the drag")
		}
	}
	a.win.resizeUntil = time.Time{}
	waitWrappedMap(t, a)
	if a.minimap.have == original || a.minimap.rows != a.wrapGrid().index.rows {
		t.Fatal("final texture and wrapped layout did not settle together")
	}
}

func TestMinimapTrack(t *testing.T) {
	a := scrollApp()
	a.scale = 163.0 / 96
	a.h = bar + statusHeight + 650
	a.full()
	a.minimap.doc = a.doc()
	for _, theme := range []string{"Monokai", "Daylight"} {
		a.palette = themeFor(theme)
		a.prefs.ScrollPastEnd = false
		for _, lines := range []int{100, 100000} {
			s := a.editorList()
			s.count = lines
			a.minimap.have = mapKey{palette: a.palette, count: lines}
			panel := a.rect(a.mapPanel(s))
			for _, offset := range []int{0, s.limit() / 2, s.limit()} {
				s.moveTo(offset)
				top, thumb := s.thumb()
				a.list = a.list[:0]
				a.drawMinimap(s)
				handle, texture, fades := minimapLayers(t, a.list)
				if texture.y != uint16(a.px(s.top())) || texture.y+texture.h != uint16(a.px(a.contentBottom())) {
					t.Fatal("minimap does not fill the track", texture)
				}
				if handle.x != uint16(panel.x) || handle.w != uint16(panel.w) || handle.y != uint16(a.px(top)) || handle.y+handle.h != uint16(a.px(top+thumb)) {
					t.Fatal("misaligned minimap handle", handle)
				}
				if handle.color&0xffffff != a.editorThumbColor(false) || handle.color>>24 == 0 {
					t.Fatal("expected translucent scrollbar color", theme, handle.color)
				}
				faded := uint16(0)
				for _, q := range fades {
					if q.y < handle.y+handle.h && q.y+q.h > handle.y {
						t.Fatal("fade obscures the viewport", q, handle)
					}
					if q.x != handle.x || q.w != handle.w || q.color != a.bg.opacity(102) {
						t.Fatal("unexpected minimap fade", q)
					}
					faded += q.h
				}
				if faded+handle.h != uint16(panel.h) {
					t.Fatal("offscreen rows left at full brightness")
				}
			}
		}
	}
}

func TestMinimapScrollPastEnd(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[1]
	a.h = bar + statusHeight + 650
	a.full()
	a.minimap.doc = a.doc()
	for _, dpi := range []scale{1, 163.0 / 96, 2} {
		a.scale = dpi
		for _, lines := range []int{2, 33, 292, 100000} {
			s := a.editorList()
			s.count = lines
			s.scrollPastEnd = true
			a.minimap.have = mapKey{palette: a.palette, count: lines}
			a.changes.hunks = []gitHunk{{line: lines - 1, added: 1}}
			s.moveTo(s.limit())
			a.list = a.list[:0]
			a.drawMinimap(s)
			handle, texture, overlays := minimapLayers(t, a.list)
			mark := overlays[len(overlays)-1]
			last := texture.y + texture.h
			if mark.color != a.gitNew || int(texture.v) != -min(lines, mapRows) || last != handle.y || mark.y != handle.y {
				t.Fatalf("scale %g, %d lines: last stroke %d, Git marker %d, handle top %d", dpi, lines, last, mark.y, handle.y)
			}
			if handle.y+handle.h != uint16(a.px(a.contentBottom())) || texture.y != uint16(a.px(s.top())) {
				t.Fatal("track moved away from editor edges")
			}
		}
	}
}

func TestMinimapWorker(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	m := &a.minimap
	defer m.stop()
	wait := func() {
		for i := 0; i < 2000; i++ {
			a.pollMinimap(time.Now().Add(time.Second))
			if m.have == a.mapKey(a.doc()) && m.result == nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("no map result")
	}
	a.pollMinimap(time.Now())
	a.current().doc = &document{root: tiny("next\n  tab\n"), carets: []cursor{point(0)}}
	wait()
	k := m.have
	a.w += 200
	a.doc().row = 1
	a.pollMinimap(time.Now())
	if m.result != nil || !m.due.IsZero() || m.have != k {
		t.Fatal("scroll or resize resampled")
	}
	a.doc().typeText("hi", false)
	a.pollMinimap(time.Now())
	if m.due.IsZero() {
		t.Fatal("typing not coalesced")
	}
	a.doc().typeText("!", false)
	a.pollMinimap(time.Now())
	wait()
	a.palette = &themes[3]
	wait()
	a.prefs.Minimap = false
	a.pollMinimap(time.Now())
	if m.doc != nil || m.result != nil || a.doc().mapEdits != nil {
		t.Fatal("worker retained a hidden map")
	}
}

func TestMinimapGitMarkers(t *testing.T) {
	g := diffTracker{gitDiff: gitDiff{hunks: []gitHunk{{line: 2, added: 3}, {line: 8, added: 1, removed: 2}, {line: 20, removed: 1}}}}
	var m mapMarks
	m.update(&g, nil, 20, wrapIndex{})
	if len(m.runs) != 3 || m.runs[0] != (mapMark{2, 5, 1}) || m.runs[1] != (mapMark{8, 9, 2}) || m.runs[2] != (mapMark{19, 20, 3}) {
		t.Fatal(m.runs)
	}
	g.open = &g.hunks[1]
	m.update(&g, nil, 23, wrapIndex{})
	if m.runs[1] != (mapMark{8, 12, 2}) {
		t.Fatal("diff rows", m.runs)
	}
	g.open = nil
	g.hunks = make([]gitHunk, 20000)
	for i := range g.hunks {
		g.hunks[i] = gitHunk{line: i * 2, added: 1}
	}
	m.update(&g, nil, 40000, wrapIndex{})
	if len(m.runs) == 0 || len(m.runs) > mapRows {
		t.Fatal("unbounded Git markers")
	}
}

func TestMinimapRevisionRows(t *testing.T) {
	a := scrollApp()
	a.w, a.palette = 1200, &themes[0]
	d := a.doc()
	d.root = tiny("start\ncommon\nnew\nmore\nanchor\nadded\nend")
	old := &document{root: tiny("start\nremoved\ncommon\nold\nanchor\nend"), readOnly: true}
	p := &revisionPreview{draft: d, snapshot: d.root}
	a.revision = p
	p.install(revisionResult{old: old, hunks: []gitHunk{
		{old: 1, line: 1, removed: 1},
		{old: 3, line: 2, removed: 1, added: 2},
		{old: 5, line: 5, added: 1},
	}})
	var marks mapMarks
	check := func(want []mapMark) mapKey {
		t.Helper()
		k := a.mapKey(a.mapDocument())
		if k.count != a.editorList().count {
			t.Fatal("track length differs from editor", k.count)
		}
		marks.update(&a.changes, p, k.count, wrapIndex{})
		if !slices.Equal(marks.runs, want) {
			t.Fatalf("markers %v, want %v", marks.runs, want)
		}
		return k
	}
	check([]mapMark{{1, 2, 3}, {3, 4, 2}, {5, 6, 1}})
	p.open = &p.hunks[1]
	inline := check([]mapMark{{1, 2, 3}, {3, 7, 2}, {8, 9, 1}})
	ctx := context.Background()
	pixels := inline.raster(ctx, 0, inline.count, nil)
	// The inline heading is empty, followed by two draft lines and the
	// remaining historical text.
	expected := mapKey{root: tiny("start\nremoved\ncommon\nold\n\nnew\nmore\nanchor\nend"), palette: inline.palette, size: inline.size, count: 9, kind: inline.kind}
	if !bytes.Equal(pixels, expected.raster(ctx, 0, expected.count, nil)) {
		t.Fatal("expanded draft lines missing from overview")
	}

	p.toggleSplit()
	k := check([]mapMark{{1, 2, 3}, {3, 5, 2}, {6, 7, 1}})
	pixels = k.raster(ctx, 0, k.count, nil)
	for i, want := range []string{"LR", "L", "LR", "LR", "R", "LR", "R", "LR"} {
		row := pixels[i*mapStride : (i+1)*mapStride]
		if (row[3] != 0) != strings.Contains(want, "L") || (row[mapStride-mapPaneBytes+3] != 0) != strings.Contains(want, "R") {
			t.Fatal("misaligned overview at row", i)
		}
	}
	p.right = true
	if a.mapDocument() != d || a.mapKey(a.mapDocument()) != k {
		t.Fatal("focus changed the shared overview")
	}

	// Editing below a deletion updates the aligned row, not its line number.
	d.mapEdits = &mapEdits{}
	at := d.root.start(1)
	d.apply([]change{{at, at, "  "}}, false)
	p.install(revisionResult{old: old, hunks: slices.Clone(p.hunks)})
	next := a.mapKey(a.mapDocument())
	first, end := next.dirtyRows(k, d.mapEdits)
	if first != 2 || end != 3 {
		t.Fatal("unexpected dirty rows", first, end)
	}
	copy(pixels[first*mapStride:], next.raster(ctx, first, end, nil))
	if !bytes.Equal(pixels, next.raster(ctx, 0, next.count, nil)) {
		t.Fatal("stale draft after incremental update")
	}
}

func TestMinimapRevisionScroll(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.win = 2100, 620, &window{}
	a.palette, a.focus = &themes[0], "tree"
	d := a.doc()
	p := &revisionPreview{draft: d, snapshot: d.root}
	p.install(revisionResult{old: &document{root: d.root, readOnly: true}})
	a.revision = p
	for _, split := range []bool{false, true} {
		p.split, p.row = split, 0
		// Measure the same layout the mouse will hit after changing views.
		a.bindEditor()
		if split {
			waitWrappedMap(t, a)
		}
		s := a.editorList()
		panel := a.mapPanel(s)
		if !s.minimap || panel.y != a.barHeight()+revisionBar || panel.y+panel.h != a.contentBottom() || panel.x != a.editorRight() {
			t.Fatal("wrong preview track", panel)
		}
		if split && a.revisionDivider() != (a.Width+panel.x)/2 {
			t.Fatal("unequal pane widths")
		}
		x, y := panel.x+10, panel.y+panel.h/2
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		if a.drag != "minimap" || !a.scrolling() || s.offset() != 0 {
			t.Fatal("click did not start smooth scrolling")
		}
		a.animateScroll(a.wheel.input.Add(time.Second))
		if abs(s.offset()-s.limit()/2) > a.lh {
			t.Fatal("missed middle")
		}
		a.mouse(event{kind: evMouse, x: x, y: a.h})
		a.mouse(event{kind: evUp, x: x, y: a.h, button: 1})
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.offset() != s.limit() || a.focus != "tree" || p.right || d.row != 0 || p.old.main().Head != 0 || d.main().Head != 0 {
			t.Fatalf("drag changed focus, moved a caret or missed the bottom (split=%t, offset=%d, limit=%d)", split, s.offset(), s.limit())
		}
	}
	a.w = a.Width + 2*(splitMapColumns*a.cw+a.gutter()) + minMapWidth
	if a.mapWidth() != minMapWidth {
		t.Fatal("missing narrow split overview")
	}
	a.w--
	if a.mapWidth() != 0 || a.editorRight() != a.w-scrollW {
		t.Fatal("missing narrow split scrollbar")
	}
	a.w = 1200
	a.prefs.Minimap = false
	if a.editorList().minimap || a.revisionDivider() != (a.Width+a.w-scrollW)/2 {
		t.Fatal("disabled minimap reserved space")
	}
}

func TestNarrowSplitChangeMarkers(t *testing.T) {
	a := scrollApp()
	a.scale, a.palette = 1, &themes[0]
	a.full()
	d := a.doc()
	last := d.root.lines() - 1
	p := &revisionPreview{draft: d, snapshot: d.root}
	p.install(revisionResult{old: &document{root: d.root, readOnly: true}, hunks: []gitHunk{
		{old: 0, line: 0, removed: 1, added: 1},
		{old: last, line: last, removed: 1, added: 1},
	}})
	p.split, a.revision = true, p
	for _, past := range []bool{false, true} {
		a.prefs.ScrollPastEnd = past
		s := a.editorList()
		if s.minimap {
			t.Fatal("expected a narrow diff")
		}
		a.list = nil
		a.drawSplitMarks(s, p)
		if len(a.list) != 2 {
			t.Fatal("missing change markers", a.list)
		}
		first, final := a.list[0], a.list[1]
		bottom, thumb := s.thumbAt(s.limit())
		if int(first.y) != s.top()+s.arrowHeight() || int(final.y) < bottom-2 || int(final.y+final.h) > bottom+thumb || int(final.x) < a.editorRight() {
			t.Fatal("markers must stay inside the scrollbar track", first, final)
		}
	}
}

func TestMinimapProblems(t *testing.T) {
	a := problemsApp(t)
	a.full()
	warning := problemAtLine(lspbridge.Warning, 2, 0, "warning")
	warning.Range.End = lspbridge.Position{Line: 5}
	err := problemAtLine(lspbridge.Error, 3, 0, "error")
	report := func(items ...lspbridge.Diagnostic) {
		a.session.problems.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{"demo.ts": items}})
	}
	report(warning, err)
	a.changes.hunks = []gitHunk{{line: 3, added: 1}}
	s := a.editorList()
	s.scrollPastEnd = true
	a.drawMinimap(s)
	p := a.mapPanel(s)
	var left, right quad
	for _, q := range a.list {
		if int(q.x) == p.x+1 && q.color == a.gitNew {
			left = q
		}
		if int(q.x) == p.x+p.w-4 && q.color == a.red {
			right = q
		}
	}
	if left.w != 3 || left.w != right.w || left.h != right.h || left.y != right.y {
		t.Fatalf("error and Git markers on line 3 should mirror each other: %+v %+v", left, right)
	}
	check := func(want ...mapMark) {
		t.Helper()
		if got := a.minimap.problems.runs; !slices.Equal(got, want) {
			t.Fatalf("problem markers %v, want %v", got, want)
		}
	}
	check(mapMark{2, 3, lspbridge.Warning}, mapMark{3, 4, lspbridge.Error}, mapMark{4, 5, lspbridge.Warning})
	report(err)
	a.changes.open = &gitHunk{line: 1, removed: 2}
	rows := &visualRows{}
	rows.add(0, 1)
	rows.add(6, 3)
	rows.add(7, 1)
	a.updateMapProblems(s.count+5, rows)
	check(mapMark{6, 9, lspbridge.Error})
	report()
	a.updateMapProblems(s.count+5, rows)
	check()
}

func TestMinimapMarkerStrokeAlignment(t *testing.T) {
	a := problemsApp(t)
	a.h = bar + statusHeight + 721
	a.minimap.doc = a.doc()
	for _, lines := range []int{21, 1025, 8193, 100000} {
		a.doc().root = tiny(strings.Repeat("x\n", lines-1) + "x")
		a.minimap.have = mapKey{palette: a.palette, count: lines}
		for _, dpi := range []scale{1, 1.25, 163.0 / 96, 2} {
			a.scale = dpi
			a.full()
			for _, past := range []bool{false, true} {
				s := a.editorList()
				s.scrollPastEnd = past
				a.list = nil
				a.drawMinimap(s)
				_, texture, _ := minimapLayers(t, a.list)
				rows := abs(int(texture.v))
				if rows != min(lines, mapRows) {
					t.Fatalf("displayed %d samples for %d lines", rows, lines)
				}
				intervals := rows
				if texture.v < 0 {
					intervals--
				}
				panel := a.rect(a.mapPanel(s))
				for _, row := range []int{1, rows / 3, rows / 2, rows - 2, rows - 1} {
					line := a.minimap.have.sample(row)
					a.session.problems.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{
						"demo.ts": {problemAtLine(lspbridge.Error, line, 0, "error")},
					}})
					a.changes.hunks = []gitHunk{{line: line, added: 1}}
					a.list = nil
					a.drawMinimap(s)
					want := int(texture.y) + int(math.Round(float64(row)*float64(texture.h)/float64(intervals)))
					want = min(want, panel.y+panel.h-a.px(2))
					for _, q := range a.list[len(a.list)-2:] {
						if int(q.y) != want || int(q.h) != a.px(2) {
							t.Fatalf("%d lines at %gx, past=%v, line %d: marker %+v misses stroke at %d", lines, dpi, past, line, q, want)
						}
					}
				}
			}
		}
	}
}

func TestMinimapDenseHandle(t *testing.T) {
	a := problemsApp(t)
	a.h = bar + statusHeight + 721
	a.h += a.breadcrumbHeight(a.doc()) // retain a 721px text viewport
	a.prefs.SmoothFactor = 1
	a.doc().root = tiny(strings.Repeat("x\n", 8192))
	for _, past := range []bool{false, true} {
		a.prefs.ScrollPastEnd = past
		s := a.editorList()
		s.moveTo(0)
		top, height := s.thumb()
		scale := float64(s.height) / float64(s.height+s.limit())
		if math.Abs(float64(height)-float64(s.height)*scale) > .5 {
			t.Fatalf("handle covers %g lines, editor shows %g", float64(height)/scale/float64(s.stride), float64(s.height)/float64(s.stride))
		}
		a.startDrag(s, top+height/2, "minimap")
		for _, y := range []int{8, 94, 242, 356, 589, 711} {
			a.dragList(s, top+y)
			first, last := s.index(top), s.index(top+s.height-1)
			line := int(float64(y) / scale / float64(s.stride))
			if line < first || line > last {
				t.Fatalf("drag to %d points at line %d, editor displays %d..%d", y, line, first, last)
			}
		}
		a.drag = ""
	}
}

func TestWrappedSplitScrollbarMarkersStable(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.Width, a.scale, a.palette = 860, 670, 220, 1.5, &themes[0]
	a.prefs.DiffLayout = splitLayout
	a.full()
	prefix := strings.Repeat("short\n"+strings.Repeat("prefix ", 28)+"\n", 42)
	changed := strings.Repeat(strings.Repeat("changed ", 24)+"\n", 32)
	suffix := strings.Repeat("short\n", 132)
	d := a.doc()
	d.root = tiny(prefix + changed + suffix)
	d.saved = d.root
	p := &revisionPreview{split: true, draft: d, snapshot: d.root}
	p.install(revisionResult{old: &document{root: tiny(prefix + suffix), readOnly: true}, hunks: []gitHunk{{old: 84, line: 84, added: 32}}})
	a.revision = p
	a.bindEditor()
	if a.handlers != &wrappedEditor || a.mapWidth() != 0 || p.stacked {
		t.Fatal("expected a wrapped two-pane diff with a narrow scrollbar")
	}
	waitWrappedMap(t, a)
	w := a.wrapGrid()
	if w.index.rows == nil || a.mapReady() || len(a.minimap.spare) != 0 {
		t.Fatal("expected exact row counts without a texture")
	}
	for _, past := range []bool{false, true} {
		a.prefs.ScrollPastEnd = past
		s := a.editorList()
		start := s.pad + w.index.view(84)*s.stride
		end := s.pad + w.index.view(116)*s.stride
		for _, dpi := range []scale{1, 1.5, 163.0 / 96, 2} {
			a.scale = dpi
			a.full()
			for _, delta := range []int{-s.stride, 0, s.stride} {
				for _, entering := range []bool{true, false} {
					offset := end + delta
					if entering {
						offset = start - s.height + delta
					}
					s.moveTo(offset)
					a.list = nil
					a.drawScrollbar(s, a.editorEdge(), false)
					top, cap := a.list[0], a.list[2]
					a.list = nil
					a.drawSplitMarks(s, p)
					mark := a.list[0]
					gap := int(top.y) - int(mark.y+mark.h)
					if entering {
						gap = int(cap.y+cap.h) - int(mark.y)
					}
					// A row smaller than a device pixel may round to the same edge.
					resolved := a.px(s.height-2*s.arrowHeight())*s.stride >= s.height+s.limit()
					if delta == 0 && gap != 0 || delta*gap < 0 || resolved && delta != 0 && gap == 0 {
						t.Fatalf("dpi=%g past=%v entering=%v offset=%d delta=%d gap=%d thumb=%d..%d marker=%+v", dpi, past, entering, offset, delta, gap, top.y, cap.y+cap.h, mark)
					}
				}
			}
		}
		var first quad
		for i, line := range []int{0, 60, 100, 160, 240, 40, 0} {
			p.row = position(line)
			s := a.editorList()
			a.list = nil
			a.drawSplitMarks(s, p)
			if len(a.list) != 1 {
				t.Fatal("missing change marker", a.list)
			}
			if i == 0 {
				first = a.list[0]
			} else if a.list[0] != first {
				t.Fatalf("marker moved at line %d: %+v, want %+v", line, a.list[0], first)
			}
		}
	}
}
