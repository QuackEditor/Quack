package main

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const tabOverlap = 19 // original default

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
	a.animateTabs(a.tabRow.last.Add(time.Second / 60))
	if a.tabRow.offset <= 128 || a.tabRow.offset >= position(a.tabList().limit()) {
		t.Fatal("keyboard navigation did not scroll toward the last tab", a.tabRow.offset)
	}
	for i := 0; i < 10 && !a.tabRow.last.IsZero(); i++ {
		a.animateTabs(a.tabRow.last.Add(50 * time.Millisecond))
	}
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
	// Away from the selected tab, the right one is in front.
	a.activate(0)
	a.w, a.tabRow.view = a.Width+900, box{}
	a.layoutTabs(900)
	left, right = a.tabs[1], a.tabs[2]
	if hit, ok := a.tabAt((left.x+left.w+right.x)/2, bar-4); !ok || hit.idx != 2 {
		t.Fatal("expected the rightmost tab in front", hit)
	}
	a.w = a.Width + 200
	a.layoutTabs(200)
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
		img := defaults().tabProfile(bar-tabTop).masks(dpi, bar)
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

func TestTabExpansionAndCollapse(t *testing.T) {
	a := tabApp(t, 500)
	r := &a.tabRow
	left, center, right := a.tabs[0], a.tabs[1], a.tabs[2]
	a.removeTab(1, false)
	a.layoutTabs(500)
	if len(a.Tabs) != 3 || a.Tabs[1].Name != "c.go" || a.tabs[2].x != right.x {
		t.Fatal("closing a tab moved its neighbor before the animation")
	}
	step := func(start time.Time, fraction float64) {
		a.animateTabs(start.Add(time.Duration(float64(tabResizeTime) * fraction)))
		a.layoutTabs(500)
	}
	start := r.last
	step(start, 0.5)
	mid := a.tabs[1]
	if mid.idx >= 0 || mid.w <= tabOverlap || mid.w >= center.w || a.tabs[0] != left || a.tabs[2].x != mid.x+mid.w-tabOverlap {
		t.Fatal("neighbor did not follow the closing tab", a.tabs)
	}
	if _, ok := a.tabAt(mid.x+mid.w/2, tabMid); ok {
		t.Fatal("closing tab still accepted clicks")
	}
	step(start, 1)
	if r.transition != nil || !r.last.IsZero() || a.tabs[1].x != center.x {
		t.Fatal("closing did not settle", a.tabs)
	}
	a.reopenTab()
	a.layoutTabs(500)
	if a.Active != 1 || a.activeName() != "b.go" || a.Tabs[2].Name != "c.go" {
		t.Fatal("reopen did not insert after the current tab")
	}
	start = r.last
	step(start, 0.5)
	if abs(a.tabs[1].w-mid.w) > 1 || a.tabs[0] != left || a.tabs[2].x != a.tabs[1].x+a.tabs[1].w-tabOverlap {
		t.Fatal("neighbor did not follow the opening tab", a.tabs)
	}
	if b, ok := a.tabAt(mid.x+mid.w/2, tabMid); !ok || b.idx != 1 {
		t.Fatal("could not select the expanding tab")
	}
	step(start, 1)
	if r.transition != nil || !r.last.IsZero() || a.tabs[1] != center || a.tabs[2] != right {
		t.Fatal("reopen did not restore the strip", a.tabs)
	}
}

func TestTabOpenRevealAndInterrupt(t *testing.T) {
	const space = 200
	a := tabApp(t, space)
	r := &a.tabRow
	a.removeTab(3, false)
	a.activate(2)
	a.layoutTabs(space)
	a.animateTabs(r.last.Add(tabResizeTime))
	a.layoutTabs(space)
	before := r.offset
	a.open("d.go")
	a.layoutTabs(space)
	start := r.last
	a.animateTabs(start.Add(tabResizeTime / 2))
	a.layoutTabs(space)
	part := a.tabs[len(a.tabs)-1]
	if r.offset <= before || r.offset >= before+position(r.titles[3].w-tabOverlap) || part.idx != 3 || part.x+part.w > a.Width+space+1 {
		t.Fatal("opening tab was not revealed smoothly", before, r.offset, part)
	}
	a.removeTab(3, false)
	a.layoutTabs(space)
	if last := a.tabs[len(a.tabs)-1]; last.box != part.box || last.idx >= 0 {
		t.Fatal("interrupted expansion jumped to full size", part, last)
	}
	a.animateTabs(r.last.Add(tabResizeTime))
	a.layoutTabs(space)
	if r.offset != before || r.transition != nil || !r.last.IsZero() {
		t.Fatal("strip did not return to the original position", before, r.offset)
	}
}

func TestTabCloseAtRightEdge(t *testing.T) {
	const space = 270
	for _, follow := range []bool{true, false} {
		a := tabApp(t, space)
		a.activate(3)
		r := &a.tabRow
		r.follow = follow
		a.tabList().moveTo(a.tabList().limit())
		a.layoutTabs(space)
		// Track the tab silhouettes and label origins in device pixels.
		type sample struct {
			area  box
			label int
		}
		right := func() [2]sample {
			a.shiftX = a.tabShift()
			last := a.tabs[len(a.tabs)-2:]
			var out [2]sample
			for i, b := range last {
				out[i] = sample{a.drawRect(b.box), a.drawX(b.x + tabLabel)}
			}
			return out
		}
		want := right()
		a.removeTab(1, false)
		a.layoutTabs(space)
		start := r.last
		for elapsed := time.Duration(0); elapsed <= tabResizeTime; elapsed += time.Millisecond {
			a.animateTabs(start.Add(elapsed))
			a.layoutTabs(space)
			if got := right(); got != want || r.offset != position(a.tabList().limit()) {
				t.Fatalf("right tabs moved at %s (follow=%t): got %v want %v", elapsed, follow, got, want)
			}
		}
	}
}

func TestPreviewSwapIsImmediate(t *testing.T) {
	const space = 180
	for _, elapsed := range []time.Duration{tabResizeTime / 3, tabResizeTime} {
		a := tabApp(t, space)
		r := &a.tabRow
		a.closeSavedFrom(2, a.current())
		a.layoutTabs(space)
		a.animateTabs(r.last.Add(tabResizeTime))
		a.layoutTabs(space)
		a.activate(1)
		a.open("c.go")
		a.layoutTabs(space)
		if r.transition == nil {
			t.Fatal("opening the first preview should still animate")
		}
		a.animateTabs(r.last.Add(elapsed))
		a.layoutTabs(space)
		check := func(name string, index int) {
			t.Helper()
			a.open(name)
			a.layoutTabs(space)
			if r.transition != nil || !r.last.IsZero() || a.activeName() != name || a.Active != index || !a.current().Preview {
				t.Fatal("preview was not replaced immediately", name, elapsed)
			}
			if r.offset.pixels(1) != r.revealOffset(index) || r.titles[index].owner != a.current() {
				t.Fatal("preview was not fully visible", name)
			}
		}
		check("d.go", 2)
		a.activate(0)
		check("c.go", 1)
	}
}

func TestPreviewCloseAnimates(t *testing.T) {
	const space = 500
	a := tabApp(t, space)
	r := &a.tabRow
	a.closeSavedFrom(2, a.current())
	a.layoutTabs(space)
	a.animateTabs(r.last.Add(tabResizeTime))
	a.layoutTabs(space)
	a.open("c.go")
	a.layoutTabs(space)
	a.open("d.go") // swaps the preview
	a.layoutTabs(space)
	if !a.current().Preview {
		t.Fatal("no preview to close")
	}
	a.removeTab(a.Active, false)
	a.layoutTabs(space)
	if r.transition == nil || r.last.IsZero() {
		t.Fatal("closing a preview did not animate")
	}
}

// Expanding and shrinking tabs must not fade the ends of the strip.
func TestTabFadesHoldDuringTransition(t *testing.T) {
	const space = 200
	a := tabApp(t, space)
	r := &a.tabRow
	settle := func() {
		a.layoutTabs(space)
		if !r.last.IsZero() {
			a.animateTabs(r.last.Add(tabResizeTime))
			a.layoutTabs(space)
		}
	}
	a.removeTab(3, false)
	a.activate(2)
	settle()
	steady := func(change func()) {
		t.Helper()
		change()
		a.layoutTabs(space)
		start, first := r.last, a.tabsHidden(space)
		for _, part := range []float64{0.2, 0.5, 0.9} {
			a.animateTabs(start.Add(time.Duration(float64(tabResizeTime) * part)))
			a.layoutTabs(space)
			if got := a.tabsHidden(space); r.transition == nil || got != first {
				t.Fatal("fade changed during the animation", part, first, got)
			}
		}
		a.animateTabs(start.Add(tabResizeTime))
		a.layoutTabs(space)
		for side, hidden := range a.tabsHidden(space) {
			if first[side] > 0 && hidden != first[side] {
				t.Fatal("fade jumped when the animation ended", side, first, hidden)
			}
		}
	}
	steady(func() { a.open("d.go") })
	steady(func() { a.removeTab(3, false) })
	steady(func() { a.removeTab(0, false) })
}

// A closing tab only shrinks. Its colors must not fall back to a dim tab's.
func TestClosingTabKeepsItsLook(t *testing.T) {
	a := tabApp(t, 500)
	a.palette = &themes[0]
	prepareStatusPainter(a)
	a.files, a.italic = a.small, a.small
	a.tabMask = box{w: a.px(112), h: 3 * a.px(40)}
	a.clip = box{0, 0, 2000, 500}
	for _, active := range []bool{true, false} {
		a.activate(1)
		a.layoutTabs(500)
		index := 1
		if !active {
			index = 2
		}
		colors := func(b tabArea, hover bool) (seen []ink) {
			a.list = nil
			a.drawTab(b, hover)
			for _, q := range a.list {
				if !slices.Contains(seen, q.color) {
					seen = append(seen, q.color)
				}
			}
			return seen
		}
		a.mx, a.my = -1, -1
		before := colors(a.tabs[index], !active)
		a.removeTab(index, false)
		a.layoutTabs(500)
		if a.tabs[index].idx >= 0 {
			t.Fatal("tab is not closing", a.tabs)
		}
		if after := colors(a.tabs[index], false); !slices.Equal(before, after) {
			t.Fatal("closing tab changed color", active, before, after)
		}
		a.animateTabs(a.tabRow.last.Add(tabResizeTime))
		a.layoutTabs(500)
	}
}

func TestCloseReturnsToLastUsedTab(t *testing.T) {
	a := tabApp(t, 500)
	names := func(want ...string) {
		t.Helper()
		for _, name := range want {
			if a.activeName() != name || a.doc() == nil {
				t.Fatal("expected", name, "got", a.activeName())
			}
			press(a, "W", ctrl)
		}
	}
	for _, i := range []int{1, 3, 0, 2} { // b d a c
		a.switchTab(i)
	}
	// Closing a tab in the background keeps the selected one.
	a.removeTab(0, false)
	if a.activeName() != "c.go" {
		t.Fatal("closing another tab moved the selection", a.activeName())
	}
	names("c.go")
	a.lastUsedTab()
	if a.activeName() != "b.go" {
		t.Fatal("wrong previous tab", a.activeName())
	}
	names("b.go", "d.go")
	if len(a.Tabs) != 0 || a.current() != nil {
		t.Fatal("tabs left", len(a.Tabs))
	}
}

// Tabs from a session without an order fall back to a neighbor.
func TestCloseWithoutOrder(t *testing.T) {
	a := tabApp(t, 500)
	a.switchTab(3)
	for _, tab := range a.Tabs {
		tab.Used = 0
	}
	press(a, "W", ctrl)
	if a.activeName() != "c.go" {
		t.Fatal("expected the neighbor", a.activeName())
	}
}

// While a commit fills the editor, no file tab is selected, so the last active
// one must not cover the tab on its right.
func TestUnselectedTabStaysBehind(t *testing.T) {
	a := tabApp(t, 900)
	prepareStatusPainter(a)
	a.tabMask = box{w: 112, h: 3 * bar}
	a.win = &window{layoutScale: 1, pixelScale: 1}
	a.w, a.h, a.tabRow.view = a.Width+1300, 600, box{}
	a.layoutTabs(900)
	order := func() (first, second int) {
		a.list = nil
		a.tabBar()
		find := func(b box) int {
			return slices.IndexFunc(a.list, func(q quad) bool { return int(q.x) == a.px(b.x) && int(q.y) == a.px(b.y) })
		}
		return find(a.tabs[0].box), find(a.tabs[1].box)
	}
	if first, second := order(); first < second {
		t.Fatal("expected the selected tab in front", first, second)
	}
	a.review = &gitReview{}
	if first, second := order(); first < 0 || first > second {
		t.Fatal("an unselected tab covers its right neighbor", first, second)
	}
	x := (a.tabs[0].x + a.tabs[0].w + a.tabs[1].x) / 2
	if hit, ok := a.tabAt(x, bar-4); !ok || hit.idx != 1 {
		t.Fatal("expected to pick the tab in front", hit)
	}
}

func TestTabProblemSquiggles(t *testing.T) {
	a := problemsApp(t)
	a.tabMask = box{w: 112, h: 3 * bar}
	a.squiggleMask = box{500, 500, 256, 3}
	a.italic = a.files
	a.icons[iconTabClose] = box{w: 12, h: 12}
	a.git.branch = "main"
	a.git.paths = map[string]gitMark{"demo.ts": {kind: gitUntracked}}
	a.Tabs = []*tab{{Name: "demo.ts"}, {Name: "a/first.ts", Preview: true}, {Name: "first.ts"}}
	a.Active = 0
	a.layoutTabs(600)
	for i, want := range []ink{a.red, a.gitChanged, 0} {
		a.list = nil
		b := a.tabs[i]
		a.drawTab(b, false)
		title := a.tabRow.titles[i]
		x := b.x + title.inset
		var wave quad
		for _, q := range a.list {
			if q.u == 500 {
				wave = q
			}
		}
		if wave.color != want || want != 0 && (int(wave.x) != x || int(wave.w) != a.width(&a.files, title.label)) {
			t.Fatalf("tab %s: wrong underline %+v", title.path, wave)
		}
	}
}

func TestTabProfiles(t *testing.T) {
	for _, height := range []int{bar - tabTop, 48} {
		h := float64(height)
		prefs := defaults()
		original := prefs.tabProfile(height)
		if original.run != 10 || original.radius != 6 || original.overlap != tabOverlap || original.pad != 0 {
			t.Fatal("default changed", original)
		}
		prefs.TabSlantAngle, prefs.TabCurveRadius = 0, 0
		square := prefs.tabProfile(height)
		if square.inset(0, h) != 0 || square.inset(h, h) != 0 || square.overlap != 0 {
			t.Fatal("square tabs", square)
		}
		prefs.TabSlantAngle = 45
		steep := prefs.tabProfile(height)
		if math.Abs(steep.inset(0, h)-h) > 1e-10 || steep.inset(h, h) != 0 {
			t.Fatal("45 degree slope", steep)
		}
		prefs.TabCurveRadius = 100
		full := prefs.tabProfile(height)
		line := func(y float64) float64 { return full.radius/2 + full.run*(1-y/h) }
		if full.inset(h/2, h) != line(h/2) || full.inset(h/2-1, h) <= line(h/2-1) || full.inset(h/2+1, h) >= line(h/2+1) {
			t.Fatal("curves should meet at half height", full)
		}
	}
}

func TestTabShapeHitTargets(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := tabApp(t, 600)
	a.settings = &settingsPage{}
	for _, value := range []float64{45, 0} {
		p := a.prefs
		p.TabSlantAngle, p.TabCurveRadius = value, 100*value/45
		a.applyPreferences(p)
		a.layoutTabs(600)
		for _, area := range a.tabs {
			close := a.tabClose(area.box)
			hit, ok := a.tabAt(close.x+close.w/2, close.y+close.h/2)
			if close.w == 0 || !ok || hit.idx != area.idx {
				t.Fatal("close button outside tab", value, area, hit)
			}
		}
		first := a.tabs[0]
		if _, ok := a.tabAt(first.x, first.y); ok != (value == 0) {
			t.Fatal("unexpected hit on top corner", value)
		}
	}
}
