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

func TestScrollbarReleaseOutsideTrack(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	for _, tc := range []struct {
		x    int
		drag string
	}{{a.Width - 6, "sideScroll"}, {a.w - 6, "scroll"}} {
		a.mouse(event{kind: evDown, x: tc.x, y: bar + 6, button: 1})
		if a.drag != tc.drag {
			t.Fatal("missed scrollbar", tc.drag)
		}
		a.mouse(event{kind: evMouse, x: a.codeX() + 60, y: bar + 40})
		a.paint = false
		a.mouse(event{kind: evUp, x: a.mx, y: a.my, button: 1})
		if a.drag != "" || !a.paint {
			t.Fatal("stale scrollbar highlight", tc.drag)
		}
	}
}
