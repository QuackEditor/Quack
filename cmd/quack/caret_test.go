package main

import (
	"math"
	"testing"
	"time"
)

func TestCaretPhases(t *testing.T) {
	start := time.Unix(100, 0)
	for _, smooth := range []bool{false, true} {
		var b caretBlink
		for _, test := range []struct {
			ms         int
			fade, hard float32
		}{
			{0, 0, 0}, {450, 0, 0}, {525, .5, 0}, {600, 1, 1},
			{1050, 1, 1}, {1125, .5, 1}, {1200, 0, 0},
			{3100, 1, 1}, {9600, 0, 0}, {10000, 0, 0}, {10900, 0, 0},
		} {
			now := start.Add(time.Duration(test.ms) * time.Millisecond)
			old := b.fade
			changed := b.advance(now, smooth)
			want := test.hard
			if smooth {
				want = test.fade
			}
			if math.Abs(float64(b.fade-want)) > 0.001 || changed != (old != b.fade) {
				t.Fatalf("smooth=%v at %d ms got %f, want %f", smooth, test.ms, b.fade, want)
			}
			if test.ms >= 10000 && !b.next.IsZero() {
				t.Fatal("idle blink still scheduled")
			}
		}
		b.restart()
		now := start.Add(time.Minute)
		b.advance(now, smooth)
		if b.timeout(8, now) != 8 {
			t.Fatal("blink delayed other work")
		}
		first := 600
		if smooth {
			first = 450
		}
		if b.timeout(1000, now) != first {
			t.Fatal(b.next)
		}
		if !b.advance(now.Add(700*time.Millisecond), smooth) || b.fade != 1 {
			t.Fatal("second cycle")
		}
		b.restart()
		if !b.advance(now.Add(701*time.Millisecond), smooth) || b.fade != 0 {
			t.Fatal("input did not restore caret")
		}
	}
}

func TestCaretWakeups(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		var b caretBlink
		start := time.Unix(1, 0)
		b.advance(start, smooth)
		now := start
		frames := 0
		for i := 0; !b.next.IsZero(); i++ {
			if i > 200 {
				t.Fatal("animation never stopped")
			}
			ms := b.timeout(500, now)
			if ms < 1 {
				t.Fatal("busy loop")
			}
			now = now.Add(time.Duration(ms) * time.Millisecond)
			if b.advance(now, smooth) {
				frames++
			}
		}
		if now.Sub(start) != blinkIdle || b.fade != 0 || b.timeout(500, now) != 500 {
			t.Fatal("idle state", now.Sub(start), b)
		}
		if !smooth && frames != 16 || smooth && (frames <= 16 || frames > 160) {
			t.Fatal("unexpected repaint count", frames)
		}
	}
}

func TestProjectIdleWait(t *testing.T) {
	a := &app{session: &session{}, painter: &painter{}, focused: true}
	if a.wait() < 5000 {
		t.Fatal("idle window still polling")
	}
	now := time.Now()
	a.git.next = now.Add(3 * time.Second)
	if ms := a.wait(); ms <= 500 || ms > 3000 {
		t.Fatal("Git deadline", ms)
	}
	a.syncUI.next = now.Add(time.Second)
	if ms := a.wait(); ms > 1000 {
		t.Fatal("missed sync deadline", ms)
	}
	a.focused = false
	if a.wait() < 5000 {
		t.Fatal("background window polling for focused work")
	}
	a.writing = make(chan error)
	if a.wait() > 500 {
		t.Fatal("could miss checkpoint completion")
	}
	a.writing = nil
	a.paint = true
	if a.wait() != 0 {
		t.Fatal("delayed input redraw")
	}
}

func TestCompilerIdle(t *testing.T) {
	var c compilerIdle
	start := time.Unix(100, 0)
	for _, wait := range []int{0, 1, 16, 32, 80} {
		if c.timeout(wait, start) != wait || !c.due.IsZero() {
			t.Fatalf("active wait %d armed cleanup", wait)
		}
	}
	if ms := c.timeout(30000, start); ms != int(compilerQuiet/time.Millisecond) {
		t.Fatal("long idle wait missed cleanup deadline", ms)
	}
	if c.timeout(500, start) != 500 || c.finish(500, true, start.Add(500*time.Millisecond)) {
		t.Fatal("shortened application deadline or cleaned up early")
	}
	// Input or an explicit SDL wake wins even at the exact deadline.
	now := start.Add(compilerQuiet)
	if c.finish(500, false, now) || !c.due.IsZero() {
		t.Fatal("input did not restart quiet interval")
	}
	c.timeout(500, now)
	now = now.Add(compilerQuiet)
	if c.finish(16, true, now) || c.timeout(16, now) != 16 {
		t.Fatal("cleanup during animation")
	}
	wait := c.timeout(30000, now)
	if wait != idleWaitMS || !c.finish(wait, true, now.Add(time.Second)) {
		t.Fatal("missed first quiet timeout")
	}
	if c.timeout(30000, now) != 30000 || c.finish(500, true, now.Add(time.Minute)) {
		t.Fatal("cleanup repeated in the same context")
	}
}

func TestCaretPixelCoverage(t *testing.T) {
	for _, dpi := range []scale{1, 1.25, 1.5, 1.7, 2} {
		p := painter{palette: &themes[0], scale: dpi, lh: 23, clip: box{0, 0, 300, 200}}
		p.caretLine(15, 27, p.lh)
		total := 0.0
		x := dpi.px(15)
		for _, q := range p.list {
			if q.u != -3 || int(q.x) != x || int(q.y) != dpi.px(27) || int(q.h) != dpi.px(50)-dpi.px(27) {
				t.Fatal("geometry", dpi, q)
			}
			total += float64(q.w) * float64(255-(q.color>>24)) / 255
			x += int(q.w)
		}
		if !p.hasCaret || math.Abs(total-1.5*float64(dpi)) > 0.002 {
			t.Fatal("width", dpi, total)
		}
		p.drawCaret(32, 58, p.lh, false)
		if a := p.inputArea; a.x != dpi.px(15) || a.y != dpi.px(27) || a.h != dpi.px(50)-dpi.px(27) {
			t.Fatal("input method must follow the primary caret", dpi, a)
		}
		p.hasCaret = false
		p.caretLine(-50, 27, p.lh)
		p.caretLine(15, 210, p.lh)
		if p.hasCaret {
			t.Fatal("offscreen caret should not schedule animation")
		}
	}
}

func TestCaretAnimationPaused(t *testing.T) {
	a := scrollApp()
	a.focus, a.focused = "code", true
	now := time.Unix(100, 0)
	a.paintFrame(now)
	if !a.blink.next.IsZero() {
		t.Fatal("animated without a visible caret")
	}
	a.hasCaret = true
	a.paintFrame(now)
	if a.blink.next.IsZero() {
		t.Fatal("missing initial deadline")
	}
	a.wheel.pos = &a.doc().row
	a.paintFrame(now.Add(time.Second))
	if !a.blink.next.IsZero() {
		t.Fatal("animated during scrolling")
	}
	a.stopScroll()
	a.drag = "select"
	a.paintFrame(now.Add(2 * time.Second))
	if !a.blink.next.IsZero() {
		t.Fatal("animated during selection")
	}
	a.drag = ""
	a.focused = false
	a.paintFrame(now.Add(3 * time.Second))
	if !a.blink.next.IsZero() {
		t.Fatal("animated while unfocused")
	}
}

func TestKeyboardInputRestoresCaret(t *testing.T) {
	a := scrollApp()
	a.root = t.TempDir()
	a.focus, a.focused = "code", false
	a.blink.fade = 1
	a.keyboardInput()
	if !a.caretFocused() || !a.paint {
		t.Fatal("caret stayed hidden after a missed focus event")
	}
	if a.blink.advance(time.Unix(100, 0), false); a.blink.fade != 0 {
		t.Fatal("caret did not restart visible")
	}
}
