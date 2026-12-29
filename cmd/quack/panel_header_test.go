package main

import (
	"slices"
	"testing"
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
		bg := quad{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h), -1, 0, a.top}
		icon := quad{uint16(a.px(a.mx) - 6), uint16(a.px(a.my) - 6), 12, 12, 999, 0, a.fg}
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

func TestPanelHeaderUnderlineResize(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	a.logs.current, a.logs.visible = &outputChannel{label: "Go Tests"}, true
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		for height := 160; height < 200; height++ {
			a.resizeProblems(height)
			a.list = a.list[:0]
			a.drawProblems()
			r := a.drawRect(a.panelTools().output)
			// The panel divider covers the bottom device pixel of the fill.
			thickness := a.px(2)
			want := quad{uint16(r.x), uint16(r.y + r.h - thickness), uint16(r.w), uint16(thickness), -1, 0, a.blue}
			if !slices.Contains(a.list, want) {
				t.Fatalf("scale %v, panel height %d: missing fixed-height Output underline %v", dpi, height, want)
			}
		}
	}
}
