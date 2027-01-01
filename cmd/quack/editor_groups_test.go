package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEditorGroupInactiveScrollbar(t *testing.T) {
	a := previewApp(t)
	a.w, a.h, a.win = 1500, 700, &window{}
	a.open("a.go")
	a.splitEditor(false)
	a.layoutGroups()
	left, right := a.groups.root.first.leaf, a.groups.focus
	hover := func(x, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: 200})
		if a.win.cursor != want || a.groups.focus != right {
			t.Fatalf("hover at %d: pointer %d, want %d without focusing left", x, a.win.cursor, want)
		}
	}
	edge := left.area.x + left.area.w
	a.prefs.Minimap = false
	hover(edge-scrollW-10, cursorText)
	hover(edge-scrollW/2, cursorArrow)
	hover(edge, cursorWE)
	a.prefs.Minimap = true
	hover(left.area.x+160, cursorText)
	hover(edge-40, cursorArrow)
	a.groups.root.share = .24
	a.layoutGroups()
	edge = left.area.x + left.area.w
	hover(edge-40, cursorText)
	hover(edge-scrollW/2, cursorArrow)
}

func TestEditorGroupTabCursors(t *testing.T) {
	a := tabApp(t, 700)
	a.win, a.w, a.h = &window{}, 1600, 800
	check := func(x, y, want int) {
		t.Helper()
		a.win.cursor = cursorText
		a.mouse(event{kind: evMouse, x: x, y: y})
		if got := a.win.cursor; got != want {
			t.Fatalf("pointer at %d,%d = %d, want %d", x, y, got, want)
		}
	}
	check(a.tabs[0].x+40, bar/2, cursorArrow)
	check(a.tabClose(a.tabs[0].box).x+10, bar/2, cursorHand)
	a.splitEditor(false)
	a.layoutGroups()
	a.groups.root.each(func(g *editorGroup) {
		g.row.view = box{g.area.x, g.area.y, g.area.w - 60, bar}
		g.hits = []tabArea{{box{g.area.x, g.area.y + tabTop, 160, bar - tabTop}, 0}}
		g.row.titles = []tabTitle{{owner: g.tabs[0]}}
		g.add = box{g.area.x + 160, g.area.y, 30, bar}
		y := g.area.y + bar/2
		check(g.area.x+45, y, cursorArrow)
		check(g.area.x+250, y, cursorArrow)
		check(a.tabClose(g.hits[0].box).x+10, y, cursorHand)
		check(g.add.x+15, y, cursorHand)
	})
}

func TestEditorGroupTabFocus(t *testing.T) {
	a := tabApp(t, 600)
	a.w, a.h, a.palette = 1600, 800, &themes[0]
	a.small.glyphs = map[rune]glyph{'G': {advance: 8}, 'O': {advance: 8}}
	a.splitEditor(false)
	a.layoutGroups()
	left, right := a.groups.root.first.leaf, a.groups.focus
	// Both views select the same file. Only the focused copy gets the
	// selected appearance, but both must stay in front of their neighbors.
	check := func(g *editorGroup) {
		t.Helper()
		b := g.area
		b.h = a.barHeight()
		a.list = nil
		a.drawGroupTabs(g, b, 40)
		if len(g.hits) == 0 || g.tabs[g.hits[len(g.hits)-1].idx] != g.selected {
			t.Fatal("current tab is not in front")
		}
		focused := g == a.groups.focus
		for _, hit := range g.hits {
			front := g.tabs[hit.idx] == g.selected
			want := tabLook{selected: focused && front, inactive: !focused && front}
			if got := g.row.titles[hit.idx].look; got != want {
				t.Fatalf("tab %d in focused=%v group: got %+v, want %+v", hit.idx, focused, got, want)
			}
		}
		var marked, tinted, neutral, joined bool
		for _, q := range a.list {
			if q.color == a.blue && int(q.h) == a.px(2) {
				marked = true
			}
			if q.color == a.blue.opacity(45) {
				tinted = true
			}
			if q.color == a.fg.opacity(28) {
				neutral = true
			}
			if q.color == a.bg && int(q.y+q.h) == a.drawY(b.y+b.h) {
				joined = true
			}
		}
		if !joined || neutral == focused {
			t.Fatalf("tab meets editor=%v, neutral gradient=%v, group focused=%v", joined, neutral, focused)
		}
		if marked != focused || tinted != focused {
			t.Fatalf("tab marker=%v, gradient=%v, group focused=%v", marked, tinted, focused)
		}
	}
	check(left)
	check(right)
	a.focusGroup(left, left.selected)
	check(left)
	check(right)
}

func TestEditorGroupCross(t *testing.T) {
	for _, down := range []bool{false, true} {
		a := previewApp(t)
		a.w, a.h, a.win = 1600, 920, &window{}
		a.open("a.go")
		a.splitEditor(down)
		a.splitEditor(!down)
		root := a.groups.root
		a.layoutGroups()
		first, second := root, root.second
		if down {
			first, second = second, first
		}
		x, y := first.axis(), second.axis()
		// First a T, then a four-way junction at the same spot.
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != cursorMove || a.corner.groups != [3]*groupNode{root, root.second} {
			t.Fatal("missed T junction", down, a.corner)
		}
		a.focusGroup(root.first.leaf, root.first.leaf.selected)
		a.splitEditor(!down)
		a.layoutGroups()
		width, focus := a.Width, a.groups.focus
		a.mouse(event{kind: evDown, button: 1, x: x + 2, y: y - 2})
		if a.drag != "corner" || a.corner.groups != [3]*groupNode{root, root.first, root.second} {
			t.Fatal("missed cross", down, a.corner)
		}
		for _, delta := range []int{45, -35, 25} {
			a.mouse(event{kind: evMouse, x: x + 2 + delta, y: y - 2 - delta})
			a.layoutGroups()
			if first.axis() != x+delta || second.axis() != y-delta || root.first.axis() != root.second.axis() ||
				a.Width != width || a.groups.focus != focus || a.win.cursor != cursorMove {
				t.Fatal("drag lost an arm, offset or focus", down, first.axis()-x, second.axis()-y)
			}
		}
		a.mouse(event{kind: evUp, button: 1, x: x + 27, y: y - 27})
		if a.drag != "" || a.corner.active() || a.checkpoint.IsZero() {
			t.Fatal("corner did not release")
		}
		a.mouse(event{kind: evDown, clicks: 2, button: 1, x: x + 25, y: y - 25})
		if root.share != .5 || root.first.share != .5 || root.second.share != .5 {
			t.Fatal("double click did not reset both axes")
		}
		root.first.share = .32
		a.layoutGroups()
		if c := a.splitCornerAt(x, y); c.groups != [3]*groupNode{root, root.second} {
			t.Fatal("captured a non-aligned divider", c)
		}
	}
}

func TestEditorGroupPanelCorners(t *testing.T) {
	a := previewApp(t)
	a.w, a.h, a.win = 1600, 960, &window{}
	a.open("a.go")
	a.splitEditor(true)
	a.splitEditor(false)
	a.showOutputPanel(true)
	a.layoutGroups()
	root := a.groups.root
	drag := func(x, y int) {
		t.Helper()
		a.mouse(event{kind: evDown, button: 1, x: x + 1, y: y + 1})
		a.mouse(event{kind: evMouse, x: x + 31, y: y - 19})
		if a.win.cursor != cursorMove {
			t.Fatal("expected panel corner cursor", a.win.cursor)
		}
		a.mouse(event{kind: evUp, button: 1, x: x + 31, y: y - 19})
		a.layoutGroups()
	}
	x, y := a.Width, root.axis()
	drag(x, y)
	if a.Width != x+30 || root.axis() != y-20 {
		t.Fatal("sidebar and group should move together")
	}
	x, y = root.second.axis(), a.problemsPanel().y
	drag(x, y)
	if root.second.axis() != x+30 || a.problemsPanel().y != y-20 {
		t.Fatal("bottom panel and group should move together")
	}
}

func TestEditorGroupHandlePixels(t *testing.T) {
	a := previewApp(t)
	a.w, a.h, a.palette = 1400, 800, &themes[0]
	a.open("a.go")
	a.splitEditor(false)
	a.splitEditor(true)
	a.layoutGroups()
	n := a.groups.root
	a.mouse(event{kind: evMouse, x: n.axis(), y: n.second.axis()})
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		a.full()
		a.list = nil
		a.drawGroupDividers(n)
		if len(a.list) != 4 || a.list[0].w != 1 || a.list[2].h != 1 ||
			a.list[1].w != handlePixels || a.list[3].h != handlePixels ||
			a.list[1].x+handlePixels/2 != a.list[0].x || a.list[3].y+handlePixels/2 != a.list[2].y {
			t.Fatalf("unexpected divider widths or centers at %v: %+v", dpi, a.list)
		}
	}
}

func waitGroupMaps(t *testing.T, a *app) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		a.pollMinimap(time.Now().Add(time.Second))
		ready := func(m *minimap) bool {
			return m.doc != nil && m.have.root == m.doc.root && m.have == m.want && m.result == nil
		}
		ok := ready(&a.minimap)
		for i := range a.extraMaps {
			ok = ok && ready(&a.extraMaps[i])
		}
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("group minimaps did not finish")
}

func TestEditorGroupMinimaps(t *testing.T) {
	a := previewApp(t)
	a.palette, a.scale, a.w, a.h = &themes[0], 1, 1500, 710
	t.Cleanup(a.stopMinimaps)
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(strings.Repeat("package example\n", 300)), 0600))
	a.open("a.go")
	a.splitEditor(false)
	waitGroupMaps(t, a)
	gs := a.groups
	left, right := gs.root.first.leaf, gs.focus
	if len(a.extraMaps) != 0 || !a.editorList().minimap {
		t.Fatal("plain views should share rasterized text")
	}
	var panel box
	a.withGroup(left, func(d *document) {
		s := a.editorList()
		panel = a.mapPanel(s)
		if !s.minimap || !a.mapReady() || panel.w < minMapWidth || panel.x+panel.w != gs.root.divider.x {
			t.Fatal("missing or misplaced left map", panel)
		}
	})
	x, y := panel.x+15, panel.y+panel.h/2
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	if gs.focus != left || a.drag != "minimap" {
		t.Fatal("could not drag inactive map", a.drag)
	}
	a.mouse(event{kind: evUp, x: x, y: y, button: 1})
	a.animateScroll(a.wheel.input.Add(time.Second))
	if a.doc().row < 100 || a.current().parked[right].Row != 0 {
		t.Fatal("left map did not scroll independently", a.doc().row)
	}
	gs.root.share = .23
	waitGroupMaps(t, a)
	if a.mapWidth() != 0 || !a.mapReady() {
		t.Fatal("collapsing left map dropped the right map")
	}
	gs.root.share = .5
	a.open("b.go")
	waitGroupMaps(t, a)
	if len(a.extraMaps) != 1 || a.minimap.doc != left.selected.doc || a.extraMaps[0].doc != right.selected.doc {
		t.Fatal("separate drafts need separate textures")
	}
	a.focusGroup(right, right.selected)
	a.pollMinimap(time.Now())
	if a.paneMap().slot != 1 || !a.mapReady() || a.minimap.result != nil || a.extraMaps[0].result != nil {
		t.Fatal("focus change rerasterized a map")
	}
	a.groupKey(joinEditors)
	waitGroupMaps(t, a)
	if len(a.extraMaps) != 0 || a.minimap.doc != a.doc() {
		t.Fatal("join kept an unused minimap")
	}
}

func TestEditorGroupWrappedMinimaps(t *testing.T) {
	a := previewApp(t)
	a.palette, a.scale, a.w, a.h = &themes[0], 1, 1650, 700
	a.prefs.WordWrap = wrapOn
	t.Cleanup(a.stopMinimaps)
	text := strings.Repeat(strings.Repeat("word ", 80)+"\n", 120)
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(text), 0600))
	a.open("a.go")
	a.splitEditor(false)
	a.groups.root.share = .4
	waitGroupMaps(t, a)
	check := func() {
		t.Helper()
		right := a.editorList().count
		if len(a.extraMaps) != 1 || a.paneMap().rows != a.wrapGrid().index.rows {
			t.Fatal("missing right wrap geometry")
		}
		a.withGroup(a.groups.root.first.leaf, func(d *document) {
			if !a.mapReady() || a.paneMap().rows != a.wrapGrid().index.rows || a.editorList().count <= right {
				t.Fatal("left map lost its own wrapped layout")
			}
		})
	}
	check()
	a.typed("edit")
	waitGroupMaps(t, a)
	check()
}

func TestEditorGroupSharedDraft(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.carets = []cursor{{6, 11}, point(3)}
	d.row, d.col = 12, 7
	a.key(event{ctrl: true, alt: true, key: "\\"})
	if a.groups == nil || a.doc() != d || len(a.Tabs) != 1 || a.current().Preview {
		t.Fatal("split failed to keep one draft")
	}
	d.set(point(0))
	d.row, d.col = 0, 0
	a.typed("é")
	a.key(event{ctrl: true, alt: true, key: "PageUp"})
	if !slices.Equal(d.carets, []cursor{{8, 13}, point(5)}) || d.row != 12 || d.col != 7 {
		t.Fatalf("left selection and viewport: %v %v %v", d.carets, d.row, d.col)
	}
	checkText(t, a, "éhello world\n")
	d.history(false)
	checkText(t, a, "hello world\n")
	a.cycleGroup(1, false)
	if d.main() != point(0) || d.row != 0 {
		t.Fatal("undo did not map the other view", d.main())
	}
	d.history(true)
	checkText(t, a, "éhello world\n")
	a.key(event{ctrl: true, key: "W"})
	if a.groups != nil || a.doc() != d || a.dialog != "" || !d.dirty() || len(d.parked) > 0 {
		t.Fatal("closing duplicate lost draft")
	}
	a.key(event{ctrl: true, key: "W"})
	if a.dialog != "close" {
		t.Fatal("closing final view should ask")
	}
}

func TestEditorGroupRestore(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.doc().set(point(1))
	a.splitEditor(false)
	a.doc().set(point(4))
	a.splitEditor(true)
	a.groups.root.share = .63
	a.doc().set(point(6))
	a.typed("!")
	a.open("b.go")
	a.keepPreview()
	a.groupKey(maximizeGroup)
	must(t, a.persist())
	root := a.root
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	a.loadGroups()
	gs := a.groups
	if gs == nil || !gs.maximized || gs.root.share != .63 || !gs.root.second.down || gs.focus != gs.root.second.second.leaf || a.activeName() != "b.go" {
		t.Fatal("lost layout or focus", gs)
	}
	a.key(event{ctrl: true, key: "1"})
	checkText(t, a, "hello !world\n")
	d := a.doc()
	for _, want := range []int{7, 1, 4, 7} {
		if d != a.doc() || d.main() != point(want) {
			t.Fatalf("view got %v want %v", a.doc().main(), want)
		}
		a.cycleGroup(1, false)
	}
	a.groupKey(joinEditors)
	if a.groups != nil || !d.dirty() || len(a.Tabs) != 2 {
		t.Fatal("join lost work")
	}
}

func TestEditorGroupMove(t *testing.T) {
	a := tabApp(t, 600)
	a.splitEditor(false)
	left, right := a.groups.root.first.leaf, a.groups.focus
	a.moveGroupTab(left, right, a.Tabs[2], 0)
	if a.activeName() != "c.go" || len(left.tabs) != 3 || right.tabs[0] != a.current() {
		t.Fatal("move failed")
	}
	a.key(event{ctrl: true, key: "Tab"})
	if a.activeName() != "a.go" || a.groups.focus != right {
		t.Fatal("tab cycle left group")
	}
	a.groupKey(movePrevGroup)
	if a.groups.focus != left || len(a.current().parked) != 0 || right.selected.Name != "c.go" {
		t.Fatal("move into duplicate")
	}
	a.activate(2)
	a.removeTab(2, false)
	if a.groups != nil || len(a.Tabs) != 3 {
		t.Fatal("empty leaf did not collapse")
	}
}

func TestEditorGroupGeometry(t *testing.T) {
	a := previewApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(strings.Repeat("1234567890\n", 100)), 0600))
	a.open("a.go")
	a.h = 700
	a.splitEditor(false)
	a.splitEditor(true)
	gs := a.groups
	a.layoutGroups()
	b := gs.focus.area
	if b.x <= a.Width || b.y <= 0 || a.editorList().top() != b.y+bar+a.breadcrumbHeight(a.doc()) || a.editorEdge() != a.w {
		t.Fatal("wrong geometry", b)
	}
	a.mouse(event{kind: evWheel, x: a.Width + 100, y: 150, dy: -3})
	if a.doc().row != 0 || a.current().parked[gs.root.first.leaf].Row <= 0 {
		t.Fatal("wheel changed wrong viewport")
	}
	x, y := a.codeX()+2*a.cw, a.editorList().top()+codePad+a.lh/2
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	a.mouse(event{kind: evUp, x: x, y: y, button: 1})
	if c := a.doc().main(); c != point(2) {
		t.Fatal("wrong lower caret", c)
	}
	a.mouse(event{kind: evDown, x: gs.root.divider.x, y: 100, button: 1})
	a.mouse(event{kind: evMouse, x: a.Width + 240, y: 100})
	a.mouse(event{kind: evUp, x: a.Width + 240, y: 100, button: 1})
	if gs.root.share >= .5 {
		t.Fatal("divider did not resize")
	}
	a.mouse(event{kind: evDown, x: a.Width + 100, y: 150, button: 1})
	if gs.focus != gs.root.first.leaf {
		t.Fatal("could not focus by clicking text")
	}
}

func TestEditorGroupCloseOthers(t *testing.T) {
	a := tabApp(t, 600)
	a.typed("keep")
	a.splitEditor(false)
	a.cycleGroup(-1, false)
	b := a.Tabs[1]
	a.chooseTabAction(b, "closeOthers")
	if a.dialog != "" || len(a.Tabs) != 2 || a.current() != b || len(a.groups.focus.tabs) != 1 {
		t.Fatal("close others should affect just this group")
	}
	a.cycleGroup(1, false)
	checkText(t, a, "keephello world\n")
	if !a.doc().dirty() || len(a.current().parked) != 0 {
		t.Fatal("lost the remaining draft")
	}
}

func TestEditorGroupDropPixels(t *testing.T) {
	a := tabApp(t, 600)
	a.w, a.h, a.palette = 1500, 800, &themes[0]
	a.splitEditor(false)
	a.layoutGroups()
	from, to := a.groups.focus, a.groups.root.first.leaf
	a.groups.drag = &groupDrag{from: from, tab: from.selected, moving: true}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2, 3} {
		a.scale = dpi
		a.mx, a.my = to.area.x+10, to.area.y+10
		a.list = nil
		a.drawGroupDrop()
		if len(a.list) != 0 || !a.groupDrop().row {
			t.Fatal("tab rows should preview the tab itself without a drop marker")
		}
		for _, x := range []int{to.area.x + 5, to.area.x + to.area.w/2} {
			a.mx, a.my = x, to.area.y+to.area.h/2
			a.list = nil
			a.drawGroupDrop()
			if len(a.list) != 5 || a.list[1].h != handlePixels || a.list[2].h != handlePixels ||
				a.list[3].w != handlePixels || a.list[4].w != handlePixels {
				t.Fatalf("drop outline at %v, x=%d: %+v", dpi, x, a.list)
			}
		}
	}
}

func TestEditorGroupNearestDrop(t *testing.T) {
	a := tabApp(t, 600)
	a.w, a.h = a.Width+1001, 850
	a.mouse(event{kind: evDown, button: 1, x: a.tabs[1].x + 40, y: tabMid})
	x, y := (a.Width+a.w)/2, (a.barHeight()+a.editorBottom())/2
	// All these points are well outside the old edge bands.
	for _, tc := range []struct {
		x, y         int
		down, before bool
	}{
		{a.Width + 200, y, false, true},
		{a.w - 200, y, false, false},
		{x, a.barHeight() + 180, true, true},
		{x, y, true, false},
	} {
		a.mouse(event{kind: evMouse, x: tc.x, y: tc.y})
		d := a.groupDrop()
		if !d.split || d.down != tc.down || d.before != tc.before || !d.area.has(tc.x, tc.y) {
			t.Fatalf("wrong split at %d,%d: %+v", tc.x, tc.y, d)
		}
	}
	a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	gs := a.groups
	if gs == nil || !gs.root.down || gs.focus != gs.root.second.leaf || a.activeName() != "b.go" {
		t.Fatal("center drop did not open the previewed bottom pane")
	}
	a.layoutGroups()
	g := gs.focus
	gs.drag = &groupDrag{from: g, tab: g.selected, moving: true}
	y = g.area.y + a.barHeight() + 120
	a.mouse(event{kind: evMouse, x: x, y: y})
	if d := a.groupDrop(); d.to != g || !d.split || !d.down || !d.before || !d.area.has(x, y) {
		t.Fatalf("missing top split in source pane: %+v", d)
	}
	// Moving between panes must not lose the preview over the resize handle.
	for i := -splitGrab; i <= splitGrab; i++ {
		a.mouse(event{kind: evMouse, x: x, y: gs.root.axis() + i})
		if d := a.groupDrop(); d.area.w == 0 || (d.to == g) != (i > 0) {
			t.Fatalf("wrong target at divider offset %d: %+v", i, d)
		}
	}
	a.mouse(event{kind: evMouse, x: a.Width - 10, y: y})
	if d := a.groupDrop(); d.area.w != 0 {
		t.Fatalf("sidebar should not accept a tab: %+v", d)
	}
}

func TestEditorGroupDragEdges(t *testing.T) {
	a := tabApp(t, 600)
	a.h = 820
	a.mouse(event{kind: evDown, button: 1, x: a.tabs[1].x + 40, y: tabMid})
	a.mouse(event{kind: evMouse, x: a.w - 10, y: 250})
	a.mouse(event{kind: evUp, button: 1, x: a.w - 10, y: 250})
	if a.groups == nil || a.groups.focus != a.groups.root.second.leaf || a.activeName() != "b.go" || len(a.groups.root.first.leaf.tabs) != 3 {
		t.Fatal("drag to right edge did not split")
	}
	gs := a.groups
	a.layoutGroups()
	g := gs.focus
	gs.drag = &groupDrag{from: g, tab: g.selected, moving: true}
	a.mouse(event{kind: evUp, button: 1, x: a.w - 90, y: a.editorBottom() - 4})
	if !gs.root.second.down || len(a.current().parked) != 1 {
		t.Fatal("single tab drag should split the view")
	}
	a.layoutGroups()
	gs.drag = &groupDrag{from: gs.focus, tab: a.current(), moving: true}
	a.mouse(event{kind: evUp, button: 1, x: a.Width + 100, y: 240})
	if gs.focus != gs.root.first.leaf || gs.root.second.leaf != g || len(gs.focus.tabs) != 4 {
		t.Fatal("drag between groups should move the view and collapse its old leaf")
	}
}

func TestEditorGroupWrapAndSave(t *testing.T) {
	a := previewApp(t)
	a.h = 800
	path := filepath.Join(a.root, "a.go")
	source := strings.Repeat("a long line of words that goes on and on and on for a while\n", 90)
	must(t, os.WriteFile(path, []byte(source), 0600))
	a.open("a.go")
	a.prefs.WordWrap = wrapOn
	a.bindEditor()
	d := a.doc()
	d.row = 25.5
	a.splitEditor(false)
	gs := a.groups
	gs.root.share = .33
	a.layoutGroups()
	right := a.wrapGrid()
	a.withGroup(gs.root.first.leaf, func(other *document) {
		if left := a.wrapGrid(); other != d || left == right || left.rules[0].cols >= right.rules[0].cols {
			t.Fatal("wrap layout shared between unequal views")
		}
	})
	d.set(point(0))
	d.apply([]change{{0, 0, "new\n"}}, false)
	if got := a.current().parked[gs.root.first.leaf].Row; got != 26.5 {
		t.Fatal("lost scroll anchor", got)
	}
	a.saveFiles(true)
	if !a.finishSave(true) || a.current().dirty() {
		t.Fatal("save failed")
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "new\n"+source {
		t.Fatal("wrong bytes")
	}
	a.cycleGroup(-1, false)
	if d != a.doc() || d.dirty() || d.row != 26.5 {
		t.Fatal("saved state or viewport lost")
	}
	d.history(false)
	checkText(t, a, source)
}

func TestEditorGroupPreviewAndBatch(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.splitEditor(false)
	a.open("b.go")
	right := a.groups.focus
	b := a.current()
	a.cycleGroup(-1, false)
	a.open("c.go")
	a.open("d.go")
	if right.selected != b || !b.Preview || len(right.tabs) != 2 || len(a.Tabs) != 3 {
		t.Fatal("preview replaced in another group")
	}
	a.insertTabs(&tab{Name: "c.go"}, &tab{Name: "e.go"})
	g := a.groups.focus
	if g.tabs[2].Name != "c.go" || g.tabs[3].Name != "e.go" {
		t.Fatal("batch not kept in focused group")
	}
	a.groupKey(joinEditors)
	if a.activeName() != "d.go" || a.Tabs[4] != b {
		t.Fatal("join should follow visual order")
	}
}

func TestEditorGroupButtonAlignment(t *testing.T) {
	a := tabApp(t, 600)
	a.h, a.palette = 800, &themes[0]
	a.splitEditor(false)
	for _, width := range []int{1600, a.Width + 320} {
		a.w = width
		layout, _ := layoutBar(width, a.Width, bar, false, customFrame)
		close := layout.buttons[closeButton]
		for _, maximized := range []bool{false, true} {
			a.groups.maximized = maximized
			a.layoutGroups()
			g := a.groups.focus
			b := g.area
			b.h = bar
			a.list = nil
			a.drawGroupTabs(g, b, close.w)
			icon := a.list[len(a.list)-1]
			if int(icon.x+icon.w/2) != a.drawX(close.x+close.w/2) || g.add.x+g.add.w > g.maximize.x {
				t.Fatalf("width=%d maximized=%v: close=%v group=%v add=%v", width, maximized, close, g.maximize, g.add)
			}
		}
	}
}

func TestEditorGroupDedicatedTabRows(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.h = 780
	a.splitEditor(false)
	gs := a.groups
	for _, width := range []int{1850, 1050, 590, 440, 1850} {
		a.w = width
		a.layoutGroups()
		if gs.focus.area.y != bar || a.editorTop() != 2*bar {
			t.Fatal("tabs must be below the window controls", width)
		}
		if !gs.single {
			left, right := gs.root.first.leaf.area, gs.root.second.leaf.area
			if left.y != bar || right.y != bar || left.w+right.w+1 != width-a.Width {
				t.Fatal("tab rows do not span editor", left, right)
			}
		}
	}
	if gs.single {
		t.Fatal("groups did not return after widening")
	}
	a.groupKey(maximizeGroup)
	a.layoutGroups()
	if !gs.single || a.editorTop() != 2*bar || gs.focus.area.w != a.w-a.Width {
		t.Fatal("maximized group should keep its tab row")
	}
}

func TestEditorGroupJoinButton(t *testing.T) {
	a := previewApp(t)
	a.h = 690
	a.open("a.go")
	a.splitEditor(false)
	a.splitEditor(true)
	a.typed("draft")
	d := a.doc()
	d.set(cursor{1, 4})
	d.row = 6
	for _, style := range []frameStyle{systemFrame, macFrame, customFrame} {
		for _, dirty := range []bool{false, true} {
			b, _ := layoutBar(a.w, a.Width, bar, dirty, style)
			if b.buttons[joinEditorsButton].w != 0 {
				t.Fatal("join visible in single row")
			}
			b.groupTitle(a.Width)
			join := b.buttons[joinEditorsButton]
			if join.w == 0 || b.hit(join.x, bar/2) != joinEditorsButton || join.x+join.w != b.buttons[leftPanelButton].x || b.drag.x+b.drag.w > join.x {
				t.Fatal("overlapping join button", b)
			}
			if dirty && (b.buttons[saveAllButton].x+b.buttons[saveAllButton].w != join.x || b.drag.x+b.drag.w != b.buttons[saveButton].x) {
				t.Fatal("save controls overlap", b)
			}
			a.strip = b
		}
	}
	b := a.strip.buttons[joinEditorsButton]
	press := event{kind: evDown, button: 1, x: b.x + b.w/2, y: bar / 2}
	a.mouse(press)
	a.mouse(event{kind: evUp, button: 1, x: b.x - 8, y: bar / 2})
	if a.groups == nil {
		t.Fatal("release outside joined groups")
	}
	a.mouse(press)
	press.kind = evUp
	a.mouse(press)
	if a.groups != nil || len(a.Tabs) != 1 || a.doc() != d || d.main() != (cursor{1, 4}) || d.row != 6 || !d.dirty() || len(d.parked) > 0 {
		t.Fatal("join lost active view, duplicated a tab or cleared draft")
	}
	checkText(t, a, "drafthello world\n")
}

func TestEditorGroupSeparatorConsumesHover(t *testing.T) {
	a := previewApp(t)
	a.palette, a.scale, a.w, a.h = &themes[0], 1.5, 1600, 820
	t.Cleanup(a.stopMinimaps)
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(strings.Repeat("package example\n", 300)), 0600))
	a.open("a.go")
	a.splitEditor(false)
	a.splitEditor(true)
	a.layoutGroups()
	root := a.groups.root
	edge, y := root.axis(), root.second.axis()
	a.withGroup(root.first.leaf, func(*document) {
		for _, show := range []bool{false, true} {
			a.prefs.Minimap = show
			s := a.editorList()
			region, idle, hover := editorScrollbar, a.pane.mix(a.fg, 86), a.muted
			if show {
				region, idle, hover = editorMinimap, a.border.opacity(224), a.muted.opacity(88)
			}
			for _, dx := range []int{splitGrab + 1, splitGrab, 1, splitGrab + 1} {
				a.mx, a.my = edge-dx, y
				want, color := region, hover
				if dx <= splitGrab {
					want, color = outsideEditor, idle
				}
				if got := a.editorRegion(a.mx, a.my); got != want {
					t.Fatalf("minimap %v at offset %d: region %d, want %d", show, dx, got, want)
				}
				a.list = nil
				a.finishEditor(s)
				if !slices.ContainsFunc(a.list, func(q quad) bool { return q.color == color }) {
					t.Fatalf("minimap %v at offset %d: missing thumb color %v", show, dx, color)
				}
			}
		}
	})
	a.withGroup(root.second.first.leaf, func(*document) {
		x := a.codeX() + 80
		if a.editorRegion(x, y-1) != outsideEditor || a.editorRegion(x, y-splitGrab-1) != editorText {
			t.Fatal("horizontal divider did not isolate text hover")
		}
	})
}
