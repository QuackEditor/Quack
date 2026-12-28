package main

import (
	"math"
	"time"
)

const (
	blinkHalf = 600 * time.Millisecond
	blinkFade = 150 * time.Millisecond
	blinkStep = time.Second / 60
	blinkIdle = 10 * time.Second
)

// All text cursors share a clock. A zero deadline means the caret is
// steady, including after the idle cutoff. No animation timer is needed.
type caretBlink struct {
	start, next time.Time
	fade        float32 // 0 is fully visible, the GL uniform's initial value
}

func (b *caretBlink) restart() {
	b.start = time.Time{}
	b.next = time.Time{}
}

func (b *caretBlink) advance(now time.Time, smooth bool) bool {
	if b.start.IsZero() {
		b.start, b.next = now, now
	}
	if b.next.IsZero() || now.Before(b.next) {
		return false
	}

	old := b.fade
	elapsed := now.Sub(b.start)
	if elapsed >= blinkIdle {
		b.fade, b.next = 0, time.Time{}
		return old != 0
	}

	phase := elapsed % blinkHalf
	b.fade = 0
	b.next = now.Add(blinkHalf - phase)
	if smooth {
		from := phase - (blinkHalf - blinkFade)
		if from < 0 {
			b.next = now.Add(-from)
		} else {
			// A half cosine eases both ends. Sample by elapsed time so a
			// delayed frame never stretches the cycle or causes catch-up.
			b.fade = float32(0.5 - 0.5*math.Cos(math.Pi*float64(from)/float64(blinkFade)))
			b.next = now.Add(min(blinkStep, blinkHalf-phase))
		}
	}
	if elapsed/blinkHalf%2 == 1 {
		b.fade = 1 - b.fade
	}
	if stop := b.start.Add(blinkIdle); b.next.After(stop) {
		b.next = stop
	}
	return old != b.fade
}

func (b *caretBlink) timeout(ms int, now time.Time) int {
	if b.next.IsZero() {
		return ms
	}
	remaining := b.next.Sub(now)
	return min(ms, max(0, int((remaining+time.Millisecond-1)/time.Millisecond)))
}

// The last complete frame is still in the GPU buffer. Blink-only frames
// change one uniform without doing any layout, tokenizing or uploads.
// An atlas rollover needs the normal path because it submitted multiple
// batches, and only the last of those can be replayed.
func (a *app) paintFrame(now time.Time) {
	if a.prefs.customKeys() {
		a.syncKeyboard()
	}
	changed := false
	if a.drag != "" || a.arrow.pos != nil || a.scrolling() || !a.caretFocused() || (a.focus != "code" && a.form() == nil) {
		changed = a.blink.fade != 0
		a.blink = caretBlink{}
	} else if a.hasCaret || a.paint {
		changed = a.blink.advance(now, a.prefs.SmoothCaretBlink)
	}
	webFrame := a.web.repaint
	a.web.repaint = false
	if a.paint || (changed || webFrame) && a.splitFrame || webFrame && a.web.state == "error" {
		a.render()
	} else if changed && a.hasCaret || webFrame {
		a.replayFrame()
	}
}

// At 1x, draw one solid pixel and one half-covered pixel. At fractional
// scales the outer pixel carries only the remaining physical coverage.
func (p *painter) caretLine(x, y, h int) {
	p.drawCaret(x, y, h, true)
}

func (p *painter) drawCaret(x, y, h int, primary bool) {
	left, top := p.drawX(x), p.drawY(y)
	height := p.drawY(y+h) - top
	width := 1.5 * float64(p.scale)
	whole := int(width)
	before := len(p.list)
	p.emit(left, top, whole, height, -3, 0, p.blue)
	if edge := uint8(math.Round((width - float64(whole)) * 255)); edge != 0 {
		p.emit(left+whole, top, 1, height, -3, 0, p.blue.opacity(edge))
	}
	if len(p.list) > before {
		p.hasCaret = true
		if primary {
			p.inputArea = box{left, top, whole, height}
		}
	}
}
