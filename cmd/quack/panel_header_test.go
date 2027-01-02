package main

import (
	"slices"
	"testing"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestPanelHeaders(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.icons[iconTabClose] = box{x: 999, w: 12, h: 12}
	a.extensions.view = &extensionView{title: "Tests"}
	a.logs.current, a.logs.visible = &outputChannel{label: "Go Tests"}, true
	p := &webPane{area: box{600, a.barHeight() + webBar, 360, 500}, extension: &extensionWeb{title: "Quackie"}}
	a.web.panes[webSide] = p
	_, _, webClose, _ := p.controls()
	check := func(name string, left int, close box, draw func()) {
		t.Helper()
		if close.h != panelHeaderHeight || close.w != close.h {
			t.Fatalf("%s close target %v", name, close)
		}
		a.mx, a.my = close.x+close.w/2, close.y+close.h/2
		a.full()
		a.list = a.list[:0]
		draw()
		r := a.drawRect(box{left, close.y, close.x + close.w - left, close.h})
		mid := a.px(a.my)
		if name == "output" {
			r.h = a.px(close.h)
			mid = r.y + a.px(close.h/2)
		}
		bg := quad{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h), -1, 0, a.top}
		icon := quad{uint16(a.px(a.mx) - 6), uint16(mid - 6), 12, 12, 999, 0, a.fg}
		line := quad{uint16(r.x), uint16(r.y + r.h - 1), uint16(r.w), 1, -1, 0, a.border}
		i, j, k := slices.Index(a.list, bg), slices.Index(a.list, icon), slices.Index(a.list, line)
		if i < 0 || j <= i || k <= j {
			t.Errorf("%s at %v: background, close and divider at %d, %d, %d", name, a.scale, i, j, k)
		}
	}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		check("sidebar", 0, a.viewLayout().close, a.drawView)
		check("webview", p.area.x, webClose, func() { a.drawWeb(webSide) })
		check("output", a.Width, a.problemsClose(), a.drawProblems)
		check("comparison", a.Width, a.revisionClose(), a.drawWorkBar)
	}
}

func TestPanelHeaderSplitHover(t *testing.T) {
	a := problemsApp(t)
	a.logs.current = &outputChannel{label: "Go Tests"}
	a.showOutputPanel(true)
	tab := a.panelTools().terminal
	hovered := func() bool {
		a.list = a.list[:0]
		a.drawPanelTools()
		return slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.toolHover() })
	}
	for _, y := range []int{tab.y + 1, tab.y + 2*splitGrab, tab.y + tab.h/2} {
		x := tab.x + splitGrab
		a.mouse(event{kind: evMouse, x: x + 1, y: y})
		if !hovered() {
			t.Fatal("missing Terminal hover beside the handle", y)
		}
		for _, kind := range []int{evMouse, evDown, evUp} {
			a.mouse(event{kind: kind, button: 1, clicks: 1, x: x, y: y})
			if hovered() || a.overProblemsButton(x, y) || !a.logs.visible {
				t.Fatalf("Terminal reacted under the handle at y=%d, event=%d", y, kind)
			}
		}
	}
}

func TestPanelHeaderUnderlineResize(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	a.italic.glyphs = a.small.glyphs
	a.logs.current, a.logs.visible = &outputChannel{label: "Go Tests"}, true
	for _, tc := range []struct {
		dpi       scale
		thickness int
	}{{1, 2}, {1.25, 3}, {1.5, 3}, {163.0 / 96, 4}, {2, 4}} {
		dpi, thickness := tc.dpi, tc.thickness
		a.scale = dpi
		for height := 160; height < 200; height++ {
			a.resizeProblems(height)
			a.list = a.list[:0]
			a.drawProblems()
			panel := a.drawRect(a.problemsPanel())
			border := quad{uint16(panel.x), uint16(panel.y), uint16(panel.w), 1, -1, 0, a.border}
			if !slices.Contains(a.list, border) {
				t.Fatalf("scale %v, panel height %d: missing one-pixel sidebar-colored top border", dpi, height)
			}
			a.full()
			a.statusUnderline(box{0, a.h - height, 40, statusHeight}, a.blue)
			if git := a.list[len(a.list)-1]; int(git.h) != thickness {
				t.Fatalf("scale %v, panel height %d: Git underline height %d, want %d", dpi, height, git.h, thickness)
			}
			tab := a.panelTools().output
			width := toolIconSpace + a.width(&a.small, "Output")
			r := a.drawRect(box{tab.x + (tab.w-width)/2, tab.y, width, tab.h})
			// The full stroke must remain visible above the one-pixel divider.
			want := quad{uint16(r.x), uint16(r.y + a.px(problemsBar) - 1 - thickness), uint16(r.w), uint16(thickness), -1, 0, a.blue}
			if !slices.Contains(a.list, want) {
				t.Fatalf("scale %v, panel height %d: missing fixed-height Output underline %v", dpi, height, want)
			}
		}
	}
}

func TestPanelContentResize(t *testing.T) {
	a := problemsApp(t)
	overviewGlyphs(a)
	a.icons[iconScrollUp] = box{x: 990, w: 12, h: 12}
	a.showProblemsPanel()
	for _, output := range []bool{false, true} {
		if output {
			a.logs.current = &outputChannel{label: "Go Tests"}
			a.logs.current.add(parseOutput("first\nsecond\nthird\nfourth", nil))
			a.showOutputPanel(true)
		}
		for _, dpi := range []scale{1.25, 1.5, 163.0 / 96, 1.75} {
			a.scale = dpi
			var want []quad
			for height := 160; height < 200; height++ {
				a.resizeProblems(height)
				a.list = a.list[:0]
				a.drawProblems()
				top := uint16(a.px(a.problemsPanel().y))
				var got []quad
				// Include the up arrow but skip the stretching background,
				// variable thumb and rows near the bottom clip.
				for _, q := range a.list[1:] {
					q.y -= top
					if int(q.y) >= a.px(110) {
						continue
					}
					if int(q.y) >= a.px(problemsBar) && int(q.x) >= a.px(a.w-scrollW) && q.u != 990 {
						continue
					}
					got = append(got, q)
				}
				if want == nil {
					want = got
				} else if !slices.Equal(got, want) {
					for j := range min(len(got), len(want)) {
						if got[j] != want[j] {
							t.Logf("quad %d: %+v want %+v (%d vs %d)", j, got[j], want[j], len(got), len(want))
							break
						}
					}
					t.Fatalf("output %v, scale %v, height %d: panel content moved relative to its top", output, dpi, height)
				}
			}
		}
	}
}

func TestPanelDefaultTab(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	a.togglePanel(bottomPanelButton)
	if !a.termVisible() {
		t.Fatal("expected Terminal by default")
	}
	a.showProblemsPanel()
	a.togglePanel(bottomPanelButton)
	a.togglePanel(bottomPanelButton)
	if !a.ProblemsPanel || a.termVisible() {
		t.Fatal("expected to restore Problems")
	}
}

func TestPanelHeaderTabPadding(t *testing.T) {
	a := problemsApp(t)
	a.showProblemsPanel()
	for _, width := range []int{600, 204, 180, 90} {
		a.w = a.Width + width + problemsBar // Allow room for Close.
		tools := a.panelTools()
		p, o := tools.problems, tools.output
		if tools.terminal.x != a.Width || tools.terminal.x+tools.terminal.w != p.x || p.x+p.w != o.x || o.x+o.w > tools.close.x {
			t.Fatal("tabs overlap or leave a gap", tools)
		}
		if width == 90 {
			if p.w != o.w || p.w >= minToolLabelWidth {
				t.Fatal("expected equal icon tabs", tools)
			}
			continue
		}
		if tools.terminal.w < 16 {
			t.Fatal("terminal tab overlaps controls", tools)
		}
		if width == 180 {
			continue
		}
		if tools.problemsTitle != "Problems" {
			t.Fatal("unexpected Problems title", tools)
		}
		left := p.w - toolIconSpace - a.width(&a.small, tools.problemsTitle)
		if tools.problemBadge != "" {
			left -= tabBadgeGap + a.modeBadgeWidth(tools.problemBadge)
		}
		right := o.w - toolIconSpace - a.width(&a.small, "Output")
		if left != right || left%2 != 0 || left < 8 || width == 600 && left != 2*15 {
			t.Fatal("unequal tab padding", left, right)
		}
	}
}

func TestPanelProblemsSummaryWidths(t *testing.T) {
	a := problemsApp(t)
	a.showProblemsPanel()
	bar := a.problemSummaryBar(a.problemsHeader())
	compact := problemLabels{"1", "41"}
	for _, want := range []problemSummary{
		{total: "42 total", counts: compact, files: "in 2 files"},
		{total: "42 total", counts: compact},
		{total: "42", counts: compact},
		{total: "42"},
	} {
		bar.w = problemsBar + problemCountGap + a.width(&a.small, want.total) + a.problemCountsWidth(want.counts)
		if want.files != "" {
			bar.w += problemCountGap + a.width(&a.small, want.files)
		}
		got, button := a.problemSummaryLayout(bar)
		if got != want || button.x+button.w != bar.x+bar.w {
			t.Fatal(bar.w, got, button, want)
		}
	}
}

func TestPanelProblemsSummary(t *testing.T) {
	a := problemsApp(t)
	a.logs.current = &outputChannel{label: "Go Tests"}
	a.showOutputPanel(true)
	tools := a.panelTools()
	b := tools.problems
	if tools.problemsTitle != "Problems" || tools.problemBadge != "42" || tools.pick.w == 0 || tools.output.x+tools.output.w > tools.pick.x || tools.copy.y != b.y {
		t.Fatal("output header lost the tab or channel controls", tools)
	}
	clickAt(a, b.x+b.w-tools.tabPad-1, b.y+b.h/2)
	tools = a.panelTools()
	bar := a.problemSummaryBar(a.problemsHeader())
	if bar.h != problemsBar || bar.y != b.y+b.h || a.problemsList().top() != bar.y+bar.h+1 || a.problemAt(bar.x+40, bar.y+10) != -1 {
		t.Fatal("summary must be above the scrollable rows", tools, bar)
	}
	want := problemSummary{total: "42 total", counts: problemLabels{"1 error", "41 warnings"}, files: "in 2 files"}
	if tools.summary != want {
		t.Fatal(tools.summary)
	}
	wantX := bar.x + problemCountGap + a.width(&a.small, want.total) + a.problemCountsWidth(want.counts) + problemCountGap + a.width(&a.small, "in 2 files") + 4
	if tools.copy.x != wantX || tools.copy.y != bar.y || a.overProblemsButton(bar.x+bar.w-1, bar.y+1) {
		t.Fatal("copy should follow the file count", tools.copy, wantX)
	}
	a.icons[iconDuplicate] = box{x: 990, w: 12, h: 12}
	a.mx = bar.x + bar.w - 2
	for _, y := range []int{bar.y - 1, bar.y, bar.y + bar.h - 1, bar.y + bar.h} {
		a.my = y
		a.list = a.list[:0]
		a.drawProblemSummary(bar, tools)
		visible := slices.ContainsFunc(a.list, func(q quad) bool { return q.u == 990 })
		if visible != bar.has(a.mx, y) {
			t.Fatal("unexpected summary copy visibility", y, visible)
		}
	}
	a.focused = true
	a.mx, a.my = tools.copy.x+2, tools.copy.y+2
	if _, hint := a.extensionToolHint(); hint != "Copy all" {
		t.Fatal("missing summary copy hint", hint)
	}
	a.drawProblems()
	for _, want := range []struct {
		b box
		c ink
	}{{a.problemsPanel(), a.bg}, {bar, a.pane}} {
		r := a.drawRect(want.b)
		if !slices.Contains(a.list, quad{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h), -1, 0, want.c}) {
			t.Fatal("wrong problems background", want)
		}
	}
	a.prefs.EnableLSP = false
	if empty := a.panelTools(); empty.problemsTitle != "Problems" || empty.problemBadge != "" || empty.copy.w != 0 || a.problemsList().top() != b.y+b.h {
		t.Fatal("stale problem summary", empty)
	}

}

func TestTerminalTabBackground(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{visible: true, send: make(chan tb.Request, 4)}
	tab := &termPane{}
	section := &termSection{tabs: []*termPane{tab}, active: tab}
	for _, current := range []*termSection{nil, section} {
		if current != nil {
			a.term.current, a.term.sections = current, []*termSection{current}
		}
		a.list = a.list[:0]
		a.drawTerminals(a.problemsPanel(), 15)
		r := a.drawRect(a.terminalBar())
		want := quad{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h), -1, 0, a.pane}
		if !slices.Contains(a.list, want) {
			t.Fatalf("terminal tab row should match the file tree (empty=%v)", current == nil)
		}
	}
}

func TestTerminalTabCloseHover(t *testing.T) {
	a := problemsApp(t)
	tab := &termPane{frame: tb.Frame{Title: "/work/quackeditor/quack"}}
	section := &termSection{tabs: []*termPane{tab}, active: tab}
	a.term = &terminalPanel{visible: true, current: section, sections: []*termSection{section}, send: make(chan tb.Request, 4)}
	for _, dpi := range []scale{1, 1.25, 1.5, 2} {
		a.scale = dpi
		draw := func() { a.list = a.list[:0]; a.drawTerminals(a.problemsPanel(), a.panelTools().tabPad) }
		draw()
		b := tab.close
		if b.h != panelHeaderHeight || b.w != b.h || b.y != tab.header.y || b.x+b.w != tab.header.x+tab.header.w {
			t.Fatal("close button must occupy the last square of the tab", tab.header, b)
		}
		a.mx, a.my = b.x+b.w-1, b.y+1
		draw()
		r := a.drawRect(b)
		want := quad{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h), -1, 0, a.toolHover()}
		if !slices.Contains(a.list, want) {
			t.Fatalf("missing full square hover at %v", dpi)
		}
	}
}
