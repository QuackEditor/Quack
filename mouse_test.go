package main

import "testing"

func TestFastHoverTransitions(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	code, treeTrack, editorTrack := a.codeX()+80, a.Width-6, a.w-6
	// Each move is a single event after the last frame was presented.
	move := func(x, y, cursor int, repaint bool) {
		t.Helper()
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != cursor || a.paint != repaint {
			t.Fatalf("at (%d,%d) cursor=%d repaint=%v, want %d %v", x, y, a.win.cursor, a.paint, cursor, repaint)
		}
	}
	y := bar + 18
	for _, show := range []bool{true, false} {
		a.prefs.Minimap = show
		move(50, y, cursorHand, true)
		move(code, y, cursorText, true)
		move(code+20, y+5, cursorText, false)
		move(treeTrack, y, cursorArrow, true)
		move(code, y, cursorText, true)
		move(editorTrack, y, cursorArrow, true)
		move(code, y, cursorText, true)
		if show {
			move(a.codeRight()+8, y, cursorHand, true)
			move(editorTrack, y, cursorArrow, true)
			move(a.codeRight()+8, y, cursorHand, true)
		}
	}
	move(a.Width-1, y, cursorWE, true)
	a.entries = a.entries[:1]
	move(treeTrack, y, cursorHand, true)
	a.search.text = "test"
	a.results = make([]result, 100)
	move(treeTrack, y, cursorArrow, true)
	move(code, y, cursorText, true)
}

func TestScrollDragCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	for _, tc := range []struct {
		x, icon int
		drag    string
	}{
		{a.Width - 6, cursorArrow, "sideScroll"},
		{a.w - 6, cursorArrow, "scroll"},
		{a.codeRight() + 8, cursorHand, "minimap"},
	} {
		a.mouse(event{kind: evMouse, x: tc.x, y: bar + 6})
		a.mouse(event{kind: evDown, x: tc.x, y: bar + 6, button: 1})
		if a.drag != tc.drag || a.win.cursor != tc.icon {
			t.Fatal("missed scrollbar", tc.drag)
		}
		for _, x := range []int{50, a.Width, a.w - 6, a.codeRight() + 10, a.codeX() + 60} {
			a.mouse(event{kind: evMouse, x: x, y: bar + 40})
			if a.win.cursor != tc.icon {
				t.Fatal("cursor changed during drag", tc.drag, x)
			}
		}
		a.mouse(event{kind: evUp, x: a.mx, y: a.my, button: 3})
		if a.drag != tc.drag {
			t.Fatal("unrelated release ended drag", tc.drag)
		}
		a.paint = false
		a.mouse(event{kind: evUp, x: a.mx, y: a.my, button: 1})
		if a.drag != "" || !a.paint || a.win.cursor != cursorText {
			t.Fatal("stale scrollbar highlight or cursor", tc.drag)
		}
	}
}

func TestSettingsScrollDragCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	a.settings = &settingsPage{height: 800, menu: box{80, bar + 20, 200, 90}, fonts: make([]fontChoice, 20)}
	for _, open := range []bool{false, true} {
		a.settings.open = open
		x, y := a.w-6, bar+6
		if open {
			x, y = 274, bar+26
		}
		a.mouse(event{kind: evMouse, x: x, y: y})
		grabbed := a.win.cursor
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		e := event{kind: evMouse, x: a.w - 1, y: y + 40, resizeCursor: cursorWE}
		a.mouse(e)
		if a.drag == "" || a.win.cursor != grabbed {
			t.Fatal("settings scrollbar lost cursor", open)
		}
		e.kind, e.button = evUp, 1
		a.mouse(e)
		if a.drag != "" || a.win.cursor != cursorWE {
			t.Fatal("missed resize cursor on release", open)
		}
	}
}
