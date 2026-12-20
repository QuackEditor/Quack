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
	a.palette = &themes[1]
	d := a.doc()
	d.root = tiny("func x() {\n\treturn 10\n}\n")
	d.indent.Size = 4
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
		a.w = a.codeX() + 280 + minMapWidth
		if a.mapWidth() != minMapWidth || a.editorColumns().height != 280 {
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
				a.drawMinimap(s, top, thumb)
				handle, texture, fades := minimapLayers(t, a.list)
				if texture.y != uint16(a.px(bar)) || texture.y+texture.h != uint16(a.px(a.contentBottom())) {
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
					if q.x != handle.x || q.w != handle.w || q.color != a.bg.opacity(128) {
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
			top, thumb := s.thumb()
			a.list = a.list[:0]
			a.drawMinimap(s, top, thumb)
			handle, texture, overlays := minimapLayers(t, a.list)
			mark := overlays[len(overlays)-1]
			rows := float32(texture.color & 0xffff)
			height := float32(texture.h)
			if texture.v < 0 {
				height += height / (rows - 1)
			}
			last := float32(texture.y) + height*(rows-1)/rows
			if mark.color != a.gitNew || rows < 2 || math.Abs(float64(last-float32(handle.y))) > 0.01 || mark.y != handle.y {
				t.Fatalf("scale %g, %d lines: last stroke %g, Git marker %d, handle top %d", dpi, lines, last, mark.y, handle.y)
			}
			if handle.y+handle.h != uint16(a.px(a.contentBottom())) || texture.y != uint16(a.px(bar)) {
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
	m.update(&g, 20)
	if len(m.runs) != 3 || m.runs[0] != (mapMark{2, 5, 1}) || m.runs[1] != (mapMark{8, 9, 2}) || m.runs[2] != (mapMark{19, 20, 3}) {
		t.Fatal(m.runs)
	}
	g.open = &g.hunks[1]
	m.update(&g, 23)
	if m.runs[1] != (mapMark{8, 12, 2}) {
		t.Fatal("diff rows", m.runs)
	}
	g.open = nil
	g.hunks = make([]gitHunk, 20000)
	for i := range g.hunks {
		g.hunks[i] = gitHunk{line: i * 2, added: 1}
	}
	m.update(&g, 40000)
	if len(m.runs) == 0 || len(m.runs) > mapRows {
		t.Fatal("unbounded Git markers")
	}
}
