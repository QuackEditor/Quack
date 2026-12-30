package main

import (
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestOutputDropdownAnchor(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	p := &a.logs
	p.visible = true
	ext := &installedExtension{Manifest: &extbridge.Manifest{Name: "Go Tests", Views: map[string]extbridge.View{"tests": {Icon: "flask"}}}}
	p.channel(ext, ext.Name).clear()
	p.channel(ext, "Log")
	if p.current.icon != iconFlask {
		t.Fatal("clearing output lost its view icon")
	}
	a.resizeProblems(200)
	b := a.panelTools().pick
	var panel box
	for _, x := range []int{b.x, b.x + b.w - 1} {
		a.pressPanelTools(event{button: 1, x: x, y: b.y})
		if m := a.treeMenu; m.actions[0].icon != iconFlask || m.actions[1].icon != iconOutput {
			t.Fatal("expected view and log icons in dropdown")
		}
		l := a.treeMenuLayout()
		if l.panel.y <= b.y+b.h || l.panel.x+l.panel.w != b.x+b.w || panel.w != 0 && panel != l.panel {
			t.Fatalf("button %+v, popup %+v, previous %+v", b, l.panel, panel)
		}
		panel = l.panel
		a.treeMenuKey(event{key: "Escape"})
	}
	a.pressPanelTools(event{button: 1, x: b.x, y: b.y})
	r := a.treeMenuLayout().rows[1]
	for _, kind := range []int{evDown, evUp} {
		a.treeMenuMouse(event{kind: kind, button: 1, x: r.x + 1, y: r.y + 1})
	}
	if a.treeMenu != nil || p.current != p.channels[1] {
		t.Fatal("channel selection")
	}
}

func TestDropdownFlipAndScroll(t *testing.T) {
	a := scrollApp()
	a.h = 340
	b := box{10, 270, 100, 26}
	chosen := -1
	items := make([]menuAction, 16)
	for i := range items {
		items[i] = menuAction{label: "Item", run: func() { chosen = i }}
	}
	a.showDropdown(func() box { return b }, 15, items...)
	l := a.treeMenuLayout()
	if l.panel.y+l.panel.h >= b.y || l.track.w == 0 || !l.list.has(l.rows[15].x, l.rows[15].y+l.rows[15].h-1) {
		t.Fatalf("last item not visible above button: %+v", l)
	}
	b.y = 70
	if a.treeMenuLayout().panel.y <= b.y+b.h {
		t.Fatal("popup did not follow control")
	}
	a.treeMenuKey(event{key: "Down"})
	a.treeMenuKey(event{key: "Return"})
	if chosen != 0 || a.treeMenu != nil {
		t.Fatal("keyboard wrap and selection")
	}
}
