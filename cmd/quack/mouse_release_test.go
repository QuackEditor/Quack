package main

import "testing"

func TestReleaseSettlesPanelResize(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.win = &window{}
	clickBranch(a)
	waitGraph(t, a)
	send := func(e event) {
		a.trackRelease(e)
		a.mouse(e)
	}
	send(event{kind: evDown, button: 1, x: 60, y: a.graphBar().y})
	// Past the limit the edge stops and the pointer ends up over the files.
	send(event{kind: evMouse, x: 60, y: 0})
	if a.drag != "graphSplit" || a.win.cursor != cursorNS {
		t.Fatal("not resizing", a.drag, a.win.cursor)
	}
	a.paint = false
	send(event{kind: evUp, button: 1, x: 60, y: 0})
	if a.drag != "" || !a.paint {
		t.Fatal("the release was not drawn")
	}
	if _, ok := a.settleRelease(); ok {
		t.Fatal("settled before the first frame")
	}
	a.paint = false // first frame drawn
	e, ok := a.settleRelease()
	if !ok || !a.paint {
		t.Fatal("no second frame")
	}
	a.mouse(e)
	if a.win.cursor == cursorNS || !a.paint {
		t.Fatal("resize pointer stayed after release")
	}
	a.paint = false
	if _, ok := a.settleRelease(); ok || a.paint {
		t.Fatal("kept drawing")
	}
}

func TestReleaseFollowsLatestInput(t *testing.T) {
	a := scrollApp()
	up := event{kind: evUp, button: 1, clicks: 1, x: 10, y: 20}
	a.trackRelease(up)
	a.trackRelease(event{kind: evMouse, x: 30, y: 40})
	a.paint = false
	if e, ok := a.settleRelease(); !ok || e.kind != evMouse || e.button != 0 || e.x != 30 || e.y != 40 {
		t.Fatal("stale pointer", e, ok)
	}
	for _, next := range []event{{kind: evDown, button: 1}, {kind: evKey, key: "Down"}, {kind: evWindow, button: mouseLeave}} {
		a.trackRelease(up)
		a.trackRelease(next)
		a.paint = false
		if _, ok := a.settleRelease(); ok {
			t.Fatal("replayed the pointer after newer input", next.kind)
		}
	}
}
