package main

import (
	"slices"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestOutputChannelButtons(t *testing.T) {
	a := problemsApp(t)
	p := &a.logs
	ext := &installedExtension{Manifest: &extbridge.Manifest{Name: "Build"}}
	first := p.channel(ext, "Build")
	a.showOutputPanel(true)
	if tools := a.panelTools(); tools.prev.w != 0 || tools.next.w != 0 {
		t.Fatal("single channel has navigation buttons")
	}
	second := p.channel(ext, "Longer channel")
	last := p.channel(ext, "Log")
	tools := a.panelTools()
	if tools.pick.x+tools.pick.w != tools.prev.x || tools.prev.x+tools.prev.w != tools.next.x ||
		tools.next.x+tools.next.w != tools.clear.x || tools.clear.x+tools.clear.w != tools.copy.x || tools.copy.x+tools.copy.w != a.w {
		t.Fatal("expected right-aligned picker, arrows, clear and copy", tools)
	}
	for _, step := range []struct {
		button box
		want   *outputChannel
	}{
		{tools.prev, last}, {tools.next, first}, {tools.next, second}, {tools.prev, first},
	} {
		b := step.button
		x, y := b.x+b.w/2, b.y+b.h/2
		if !a.overProblemsButton(x, y) {
			t.Fatal("missing button", b)
		}
		clickAt(a, x, y)
		if p.current != step.want || a.treeMenu != nil {
			t.Fatal("wrong output channel", p.current.label)
		}
	}
	a.w = a.Width + 4*problemsBar
	if t1 := a.panelTools(); t1.prev.w != 0 || t1.next.w != 0 || t1.pick.w == 0 {
		t.Fatal("narrow toolbar", t1)
	}
}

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

func TestOutputDropdownOpeningFrames(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	a.scale = 163.0 / 96
	a.logs.visible = true
	ext := &installedExtension{Manifest: &extbridge.Manifest{Name: "Go Tests"}}
	a.logs.channel(ext, ext.Name)
	a.logs.channel(ext, "Log")
	a.resizeProblems(180)
	b := a.panelTools().pick
	e := event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y + b.h/2}
	a.pressPanelTools(e)
	frame := func() []quad {
		a.list = a.list[:0]
		a.drawPanelTools()
		a.drawTreeMenu()
		return slices.Clone(a.list)
	}
	first := frame()
	e.kind = evUp
	a.trackRelease(e)
	a.treeMenuMouse(e)
	if !slices.Equal(first, frame()) {
		t.Fatal("dropdown changed on button release")
	}
	a.paint = false
	motion, ok := a.settleRelease()
	if !ok {
		t.Fatal("missing pointer replay")
	}
	a.treeMenuMouse(motion)
	if !slices.Equal(first, frame()) || a.treeMenu.selected != -1 {
		t.Fatal("dropdown changed after replay over its button")
	}
	r := a.treeMenuLayout().rows[1]
	a.treeMenuMouse(event{kind: evMouse, x: r.x + 1, y: r.y + 1})
	if a.treeMenu.selected != 1 || !slices.ContainsFunc(frame(), func(q quad) bool { return q.color == a.blue && q.u >= 0 && int(q.y) >= a.px(r.y) }) {
		t.Fatal("hovered channel missing accent icon")
	}
}
