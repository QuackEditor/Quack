package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

const tabMid = (bar + tabTop) / 2

func tabApp(t *testing.T, space int) *app {
	t.Helper()
	a := previewApp(t)
	a.scale = 163.0 / 96
	a.files.glyphs = make(map[rune]glyph)
	for _, r := range "abcd.go…" {
		a.files.glyphs[r] = glyph{advance: 8}
	}
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		a.open(name)
		a.keepPreview()
	}
	a.activate(0)
	a.layoutTabs(space)
	return a
}

func TestTabGitStatus(t *testing.T) {
	a := tabApp(t, 500)
	width := a.tabRow.titles[0].w
	a.git.gitStatus = parseGitStatus("# branch.head main\x001 .M N... 1 1 1 h i a.go\x00! b.go\x00? src/\x00", "")
	a.git.digest[0] = 1
	a.layoutTabs(500)
	titles := a.tabRow.titles
	if titles[0].kind != gitModified || titles[0].w != width+tabBadge || titles[0].label != "a.go" {
		t.Fatal("modified filename and marker should both fit", titles[0])
	}
	if titles[1].kind != gitIgnored || titles[1].w != width || titles[2].kind != gitClean || titles[2].w != width {
		t.Fatal("ignored and clean tabs should not reserve a marker", titles[1:3])
	}

	// Replacing a preview can change its status without changing its basename.
	a.Tabs[0].Name = filepath.Join("src", "a.go")
	a.layoutTabs(500)
	if titles[0].kind != gitUntracked {
		t.Fatal("tab did not inherit status from its new directory", titles[0])
	}
	a.layoutTabs(96)
	if titles[0].label != "a…" {
		t.Fatal("narrow tab did not leave room for the marker", titles[0])
	}
	a.git.gitStatus = gitStatus{}
	a.layoutTabs(96)
	if titles[0].kind != gitClean || titles[0].label != "a.go" {
		t.Fatal("clearing status should restore the full label at the same width", titles[0])
	}
}

func TestTabPinButton(t *testing.T) {
	a := tabApp(t, 500)
	active, target := a.current(), a.Tabs[1]
	a.pinTab(target)
	b := a.tabs[1].closeBox()
	down := event{kind: evDown, button: 1, x: b.x + b.w/2, y: tabMid}
	up := down
	up.kind = evUp

	a.mouse(down)
	a.mouse(event{kind: evUp, button: 1, x: b.x - 10, y: tabMid})
	if !target.Pinned || len(a.Tabs) != 4 {
		t.Fatal("releasing outside the pin should cancel the click")
	}
	a.mouse(down)
	a.mouse(up)
	if target.Pinned || a.current() != active || len(a.Tabs) != 4 || len(a.nav.closed) != 0 {
		t.Fatal("clicking the pin should only unpin the background tab")
	}
	a.mouse(down)
	a.mouse(up)
	if len(a.Tabs) != 3 || a.Tabs[1].Name != "c.go" || a.current() != active {
		t.Fatal("the restored close button should close the unpinned tab")
	}

	a.typed("draft")
	a.pinTab(active)
	down.x = a.tabs[0].closeBox().x + 10
	up.x = down.x
	a.mouse(down)
	a.mouse(up)
	if active.Pinned || !active.dirty() || a.dialog != "" {
		t.Fatal("unpinning a draft should leave it open without a close prompt")
	}
	a.mouse(down)
	a.mouse(up)
	if a.dialog != "close" {
		t.Fatal("closing the unpinned draft should prompt for unsaved edits")
	}
}

func TestCtrlWClosesEmptyWindow(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	ctrlW := event{ctrl: true, key: "W"}
	a.key(ctrlW)
	if a.quit || a.dialog != "close" {
		t.Fatal("Ctrl+W should prompt for unsaved edits")
	}
	a.key(event{key: "D"})
	if a.quit || a.current() != nil {
		t.Fatal("closing the last tab should leave the window open")
	}
	a.key(ctrlW)
	if !a.quit {
		t.Fatal("Ctrl+W should close an empty window")
	}
}

func TestTabWheelAxes(t *testing.T) {
	a := tabApp(t, 200)
	a.prefs.ScrollSpeed = 0
	a.prefs.OverscrollBounce = false
	for _, step := range []struct {
		dx, dy float64
		want   position
	}{
		{0, -0.25, 16}, {0.5, 0, 48}, {-0.125, 0, 40}, {0, 0.25, 24},
		{0.25, -0.5, 56}, {0.5, 0.25, 88}, {0, -0.5 / wheelPixels, 88.5},
		{10, 0, position(a.tabList().limit())}, {0, 10, 0},
	} {
		a.mouse(event{kind: evWheel, x: a.Width + 60, y: tabMid, continuous: true, dx: step.dx, dy: step.dy})
		a.layoutTabs(200)
		if a.tabRow.offset != step.want || a.Active != 0 || a.doc().row != 0 || a.doc().col != 0 {
			t.Fatalf("wheel (%g,%g) moved strip to %g, want %g, active %d", step.dx, step.dy, a.tabRow.offset, step.want, a.Active)
		}
	}
	// The grip and window buttons do not scroll the editor underneath.
	a.scroll(event{x: a.Width + 201, y: tabMid, dy: -1})
	if a.doc().row != 0 || a.tabRow.offset != 0 {
		t.Fatal("wheel outside the strip should be ignored")
	}
	a.layoutTabs(500)
	a.prefs.OverscrollBounce = true
	a.scroll(event{x: a.Width + 20, y: tabMid, dy: -1})
	if a.scrolling() || a.doc().row != 0 {
		t.Fatal("a strip that fits should stay put")
	}
}

func TestTabSmoothScrollAndReveal(t *testing.T) {
	a := tabApp(t, 200)
	a.prefs.AdaptivePower = 0
	now := time.Unix(100, 0)
	a.scrollAt(event{x: a.Width + 50, y: tabMid, dy: -1}, now)
	a.scrollAt(event{x: a.Width + 50, y: tabMid, dx: 1}, now)
	a.animateScroll(now)
	a.layoutTabs(200)
	if math.Abs(float64(a.tabRow.offset)-38.4) > 0.001 || a.tabs[0].x != a.Width-38 {
		t.Fatal("smooth movement did not follow the configured factor", a.tabRow.offset)
	}
	a.animateScroll(now.Add(time.Second))
	a.layoutTabs(200)
	if a.scrolling() || a.tabRow.offset != 128 || a.tabs[0].idx == a.Active {
		t.Fatal("manual scrolling snapped back to the active tab")
	}
	a.key(event{ctrl: true, shift: true, key: "Tab"})
	a.layoutTabs(200)
	last := a.tabs[len(a.tabs)-1]
	if last.idx != a.Active || last.x+last.w != a.Width+200 {
		t.Fatal("keyboard navigation did not reveal the last tab")
	}
	a.scrollAt(event{x: a.Width + 50, y: tabMid, dx: -1}, now)
	a.layoutTabs(500)
	a.animateScroll(now.Add(time.Second))
	if a.tabRow.offset != 0 || a.scrolling() {
		t.Fatal("resizing did not clamp the current and pending offsets")
	}
}

func TestTabOverlapAndClipping(t *testing.T) {
	a := tabApp(t, 200)
	left, right := a.tabs[0], a.tabs[1]
	x := (left.x + left.w + right.x) / 2
	if _, ok := a.tabAt(x, tabTop); ok {
		t.Fatal("gap between slanted sides should not pick a tab")
	}
	for _, active := range []int{0, 1} {
		a.activate(active)
		if hit, ok := a.tabAt(x, bar-4); !ok || hit.idx != active {
			t.Fatal("overlap must pick the front tab")
		}
	}
	if _, ok := a.tabAt(a.Width+201, tabMid); ok {
		t.Fatal("clipped tab accepted a click in the window grip")
	}
	a.activate(0)
	a.prefs.ScrollSpeed = 0
	a.scroll(event{x: a.Width + 10, y: tabMid, dy: -1})
	a.layoutTabs(200)
	close := a.tabs[1].closeBox()
	a.mouse(event{kind: evDown, button: 1, x: close.x + 11, y: tabMid})
	if len(a.Tabs) != 4 {
		t.Fatal("closed on press")
	}
	a.mouse(event{kind: evUp, button: 1, x: close.x + 11, y: tabMid})
	if len(a.Tabs) != 3 || a.Tabs[1].Name != "c.go" || a.Active != 0 {
		t.Fatal("scrolling separated the close target from the visible tab")
	}
}

func TestTabMasks(t *testing.T) {
	for _, dpi := range []scale{1, 163.0 / 96, 2} {
		img := tabMasks(dpi, bar)
		w, h := img.Stride, img.Rect.Dy()/3
		partial := false
		for i, alpha := range img.Pix[:w*h] {
			partial = partial || alpha > 0 && alpha < 255
			if alpha != img.Pix[i+w-1-2*(i%w)] {
				t.Fatal("asymmetric tab edges")
			}
		}
		gradient := img.Pix[w*h : 2*w*h]
		if !partial || gradient[w/2] < 250 || gradient[len(gradient)-w/2] > 5 {
			t.Fatal("missing antialiasing or gradient", dpi)
		}
	}
}
