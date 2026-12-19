package main

import (
	"math"
	"testing"
	"time"
)

func TestTabDragAndLanding(t *testing.T) {
	a := tabApp(t, 500)
	r := &a.tabRow
	first := a.current()
	a.typed("draft")
	start := a.tabs[0].x + 40
	a.mouse(event{kind: evDown, button: 1, x: start, y: tabMid})
	// Stop between slots with the other tabs still in motion.
	step := r.titles[0].w - tabOverlap
	end := start + 2*step - 30
	a.mouse(event{kind: evMouse, x: end, y: tabMid})
	a.animateTabs(r.last.Add(20 * time.Millisecond))
	if r.drag.to != 2 || a.Active != 0 || a.Tabs[0] != first {
		t.Fatal("the drag should preview the third slot without committing")
	}
	for _, i := range []int{1, 2} {
		if s := r.titles[i].shift; s >= 0 || s <= -float64(step) {
			t.Fatal("neighbor did not slide partway into the gap", i, s)
		}
	}
	neighbor := r.titles[1]
	a.mouse(event{kind: evUp, button: 1, x: end, y: tabMid})
	if a.Active != 2 || a.current() != first || !first.dirty() || a.Tabs[0].Name != "b.go" || a.Tabs[1].Name != "c.go" || a.checkpoint.IsZero() {
		t.Fatal("drop lost the order, document, or pending checkpoint")
	}
	if got := r.titles[0]; math.Abs(float64(got.x-neighbor.x)+got.shift-neighbor.shift) > 1e-6 {
		t.Fatal("neighbor jumped on release")
	}
	begin := r.last
	for _, f := range []float64{0, 0.25, 0.5, 0.75, 1} {
		a.animateTabs(begin.Add(time.Duration(float64(tabDropTime) * f)))
		a.layoutTabs(500)
		want := -30 * (1 - f*f*(3-2*f))
		if math.Abs(r.titles[2].shift-want) > 1e-6 || a.tabs[2].x != end-40+30+int(math.Round(want)) {
			t.Fatal("released tab did not glide from the pointer into place", f, r.titles[2].shift)
		}
	}
	for i := 0; i < 10; i++ {
		a.animateTabs(r.last.Add(50 * time.Millisecond))
	}
	if !r.last.IsZero() || r.landing != nil || r.drag != nil {
		t.Fatal("animation did not return to idle")
	}
	for _, title := range r.titles {
		if title.shift != 0 {
			t.Fatal("tab did not settle", title)
		}
	}
}

func TestTabDragAutoScroll(t *testing.T) {
	a := tabApp(t, 200)
	r := &a.tabRow
	left, right := r.view.x, r.view.x+r.view.w
	if r.dragSpeed(left+60) != 0 || r.dragSpeed(left) >= 0 || r.dragSpeed(right) <= 0 ||
		r.dragSpeed(right) >= r.dragSpeed(right+100) || r.dragSpeed(right+5000) != tabScrollCap || r.dragSpeed(left-5000) != -tabScrollCap {
		t.Fatal("edge scroll must accelerate toward a fixed cap in both directions")
	}
	a.mouse(event{kind: evDown, button: 1, x: left + 40, y: tabMid})
	for _, x := range []int{right + 500, left - 500, right + 500} {
		a.mouse(event{kind: evMouse, x: x, y: bar + 40})
		now := r.last
		// Hold still beyond the strip. Only the frame clock should be needed.
		for i := 1; i <= 30; i++ {
			previous := r.offset
			a.animateTabs(now.Add(time.Duration(i) * time.Second / 60))
			a.layoutTabs(200)
			if math.Abs(float64(r.offset-previous)) > tabScrollCap/60.0+0.001 {
				t.Fatal("exceeded speed limit")
			}
			held := false
			for _, b := range a.tabs {
				if b.idx == a.Active {
					held = true
					if x > right && b.x+b.w != right || x < left && b.x != left {
						t.Fatal("tab moved away from the edge during auto-scroll", b)
					}
				}
			}
			if !held {
				t.Fatal("dragged tab vanished when the original slot scrolled out")
			}
		}
		if x > right && (r.offset != position(a.tabList().limit()) || r.drag.to != 3) ||
			x < left && (r.offset != 0 || r.drag.to != 0) {
			t.Fatal("failed to reach the end of the strip", r.offset, r.drag.to)
		}
	}
	a.mouse(event{kind: evUp, button: 1, x: right + 500, y: bar + 40})
	if a.Active != 3 || a.activeName() != "a.go" || a.quit {
		t.Fatal("release outside the strip should commit the last slot")
	}
}

func TestTabDragClickAndCancel(t *testing.T) {
	a := tabApp(t, 500)
	a.Tabs[2].Preview = true
	x := a.tabs[2].x + 45
	down := event{kind: evDown, button: 1, x: x, y: tabMid}
	a.mouse(down)
	a.mouse(event{kind: evMouse, x: x + 2, y: tabMid})
	a.mouse(event{kind: evUp, button: 1, x: x + 2, y: tabMid})
	if a.Active != 2 || !a.current().Preview || a.tabRow.drag != nil || !a.tabRow.last.IsZero() {
		t.Fatal("a small pointer movement should remain a click")
	}
	a.mouse(down)
	a.mouse(event{kind: evMouse, x: a.Width + 30, y: tabMid})
	a.animateTabs(a.tabRow.last.Add(20 * time.Millisecond))
	if a.tabRow.drag.to != 0 || a.tabRow.titles[1].shift <= 0 {
		t.Fatal("did not open a slot on the left")
	}
	a.key(event{key: "Escape"})
	if a.tabRow.drag != nil || a.Tabs[0].Name != "a.go" || a.Active != 2 || a.activeName() != "c.go" || !a.current().Preview {
		t.Fatal("Escape should cancel reordering")
	}
}
