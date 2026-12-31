package main

import (
	"slices"
	"testing"
	"time"
)

func drawTestGroupRows(a *app) {
	a.list = nil
	a.groups.root.each(func(g *editorGroup) {
		b := g.area
		b.h = a.barHeight()
		a.drawGroupTabs(g, b, 40)
	})
}

func dragTestGroups(t *testing.T, width int) (*app, *editorGroup, *editorGroup) {
	t.Helper()
	a := tabApp(t, 600)
	a.w, a.h, a.palette = width, 800, &themes[0]
	a.splitEditor(false)
	a.layoutGroups()
	drawTestGroupRows(a)
	return a, a.groups.root.first.leaf, a.groups.root.second.leaf
}

func TestEditorGroupAnimatedDrag(t *testing.T) {
	a, left, _ := dragTestGroups(t, 1600)
	r := &left.row
	first := left.tabs[0]
	start, y := r.view.x+40, r.view.y+tabMid
	x := start + 2*(r.titles[0].w-r.profile.overlap) - 30
	a.mouse(event{kind: evDown, button: 1, x: start, y: y})
	a.mouse(event{kind: evMouse, x: x, y: y})
	a.animateTabs(r.last.Add(20 * time.Millisecond))
	drawTestGroupRows(a)
	if r.drag == nil || r.drag.to != 2 || left.tabs[0] != first || left.hits[len(left.hits)-1].x != x-40 {
		t.Fatal("the grabbed tab should move above the row without committing")
	}
	neighbor := r.titles[1]
	if neighbor.shift >= 0 || neighbor.shift <= -float64(r.titles[0].w-r.profile.overlap) {
		t.Fatal("neighbor should be partway through its slide", neighbor.shift)
	}
	a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	if left.tabs[2] != first || a.current() != first || r.landing == nil || r.drag != nil ||
		float64(r.titles[0].x)+r.titles[0].shift != float64(neighbor.x)+neighbor.shift {
		t.Fatal("reorder jumped on release or lost the selected file")
	}
	begin := r.last
	a.animateTabs(begin.Add(tabDropTime / 2))
	if r.titles[2].shift != -15 {
		t.Fatal("landing differs from the joined row", r.titles[2].shift)
	}
	for i := 1; i <= 12; i++ {
		a.animateTabs(begin.Add(tabDropTime + time.Duration(i)*50*time.Millisecond))
	}
	if a.groups.animating || r.landing != nil || r.titles[2].shift != 0 {
		t.Fatal("group row did not settle")
	}
}

func TestEditorGroupPullOutAndSnap(t *testing.T) {
	a, left, right := dragTestGroups(t, 1600)
	original := slices.Clone(left.tabs)
	dragged := original[1]
	start := left.row.view.x + left.row.titles[1].x + 40
	y := left.row.view.y + tabMid
	press := event{kind: evDown, button: 1, x: start, y: y}
	a.mouse(press)
	move := func(x, y int, over *editorGroup) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		a.animateTabs(time.Now().Add(25 * time.Millisecond))
		drawTestGroupRows(a)
		if a.groups.drag == nil || a.groups.drag.over != over || !slices.Equal(left.tabs, original) || len(right.tabs) != 1 || a.groups.focus != left {
			t.Fatal("preview changed membership or focus")
		}
		a.list = nil
		a.drawTabGhost()
		if (len(a.list) > 0) != (over == nil) {
			t.Fatal("only detached tabs should show a ghost")
		}
	}
	move(start, y+160, nil)
	if !a.groupDrop().split || len(left.hits) != 3 || left.row.titles[2].shift >= 0 {
		t.Fatal("source row did not close the gap above split preview")
	}
	x := right.row.view.x + 40
	move(x, y, right)
	if len(right.row.titles) != 2 || right.row.drag.to != 0 || right.row.titles[0].shift <= 0 {
		t.Fatal("target row did not open a slot")
	}
	move(x+180, y, right)
	if right.row.drag.to != 1 {
		t.Fatal("drag should reorder inside the destination")
	}
	move(x+180, y+200, nil)
	if len(right.row.titles) != 1 || right.row.drag != nil || a.groupDrop().split {
		t.Fatal("leaving the destination should clear its preview and show a pane move")
	}
	move(start, y, left)
	move(x, y, right)
	a.key(event{key: "Escape"})
	if a.groups.drag != nil || left.row.drag != nil || right.row.drag != nil || len(right.row.titles) != 1 || !slices.Equal(left.tabs, original) {
		t.Fatal("cancel kept a temporary slot or changed tabs")
	}
	a.animateTabs(time.Now().Add(500 * time.Millisecond))
	drawTestGroupRows(a)
	a.mouse(press)
	a.mouse(event{kind: evMouse, x: start, y: y + 150})
	// Release in another row before the next animation frame.
	a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	if a.groups.focus != right || len(right.tabs) != 2 || right.tabs[0] != dragged || slices.Contains(left.tabs, dragged) || a.current() != dragged {
		t.Fatal("release did not commit the snapped position")
	}
}

func TestEditorGroupDragSharedTabCollapse(t *testing.T) {
	a, left, right := dragTestGroups(t, 1600)
	shared := right.selected
	y := right.row.view.y + tabMid
	x := left.row.view.x + left.row.extent
	a.mouse(event{kind: evDown, button: 1, x: right.row.view.x + 40, y: y})
	a.mouse(event{kind: evMouse, x: x, y: y})
	drawTestGroupRows(a)
	if len(left.row.titles) != len(left.tabs) || left.row.drag == nil || left.row.drag.to != 3 {
		t.Fatal("a shared file should move its existing slot")
	}
	a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	if a.groups != nil || len(a.Tabs) != 4 || a.Tabs[3] != shared || a.current() != shared {
		t.Fatal("last group collapse lost the snapped order")
	}
}

func TestEditorGroupDragAutoScroll(t *testing.T) {
	a, left, _ := dragTestGroups(t, 800)
	r := &left.row
	y := r.view.y + tabMid
	a.mouse(event{kind: evDown, button: 1, x: r.view.x + 40, y: y})
	a.mouse(event{kind: evMouse, x: r.view.x + r.view.w + 20, y: y})
	now := r.last
	for i := 1; i <= 60; i++ {
		a.animateTabs(now.Add(time.Duration(i) * time.Second / 60))
		drawTestGroupRows(a)
	}
	if r.offset != position(r.extent-r.view.w) || r.drag.to != 3 {
		t.Fatal("stationary edge drag did not reach the last slot", r.offset, r.drag)
	}
}

func TestTabDragDetachAndReturn(t *testing.T) {
	a := tabApp(t, 600)
	a.h, a.palette = 800, &themes[0]
	x := a.tabs[1].x + 40
	a.mouse(event{kind: evDown, button: 1, x: x, y: tabMid})
	// Pull straight down, without crossing the horizontal reorder threshold.
	a.mouse(event{kind: evMouse, x: x, y: 200})
	if !a.tabRow.drag.outside || !a.groupDrop().split {
		t.Fatal("pulling a joined tab down should show a split target")
	}
	a.drawTabGhost()
	if len(a.list) == 0 {
		t.Fatal("missing floating tab")
	}
	a.mouse(event{kind: evMouse, x: x, y: tabMid})
	a.list = nil
	a.drawTabGhost()
	if a.tabRow.drag.outside || len(a.list) != 0 || a.groupDrop().split {
		t.Fatal("returning to the title bar should snap the tab back")
	}
	a.mouse(event{kind: evUp, button: 1, x: x, y: tabMid})
	if a.groups != nil || a.current() != a.Tabs[1] {
		t.Fatal("unexpected split or reorder")
	}
}
