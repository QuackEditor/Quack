package main

import "strings"

// Shortcuts drawn as the keys of a keyboard. Keys that are held together sit
// side by side, with a wider gap between two strokes. Every shortcut on screen
// is drawn here, so a change to keyFace or these sizes shows everywhere.
const (
	keyRow    = 32 // the height of a menu row, with room for keys
	keyH      = 18 // the top of a key
	keyRadius = 4
	keyGap    = 3
	strokeGap = 16
	orKeys    = " or " // between alternatives in a label
)

// Split "Ctrl++" into Ctrl and +.
func strokeKeys(stroke string) []string {
	var keys []string
	for {
		i := strings.IndexByte(stroke, '+')
		if i <= 0 || i == len(stroke)-1 {
			return append(keys, stroke)
		}
		keys, stroke = append(keys, stroke[:i]), stroke[i+1:]
	}
}

func (p *painter) keyWidth(key string) int { return max(27, p.width(&p.small, key)+20) }

func (p *painter) shortcutWidth(label string) int {
	return p.layoutShortcut(0, label, func(int, string, bool) {})
}

// Call put for each key and for the "or" between alternatives. Return the end.
func (p *painter) layoutShortcut(x int, label string, put func(x int, s string, key bool)) int {
	if label == "" {
		return x
	}
	for i, shortcut := range strings.Split(label, orKeys) {
		if i > 0 {
			put(x+8, "or", false)
			x += p.width(&p.small, "or") + 16
		}
		for j, stroke := range strings.Fields(shortcut) {
			if j > 0 {
				x += strokeGap
			}
			for n, key := range strokeKeys(stroke) {
				if n > 0 {
					x += keyGap
				}
				put(x, key, true)
				x += p.keyWidth(key)
			}
		}
	}
	return x
}

// Draw the keys against the right edge, as in a list. Return their width.
func (p *painter) shortcutAtRight(right, mid, room int, label string, tint ink, over, pressed bool) int {
	if label == "" {
		return 0
	}
	w := p.shortcutWidth(label)
	if w > room {
		w = p.keyWidth(p.shortKey(label, room))
	}
	p.drawShortcut(right-w, mid, room, label, tint, over, pressed)
	return w
}

// Too many keys for the room become one key with the whole text.
func (p *painter) shortKey(label string, room int) string {
	return p.fitName(&p.small, label, room-20)
}

func (p *painter) drawShortcut(x, mid, room int, label string, tint ink, over, pressed bool) {
	if p.shortcutWidth(label) > room {
		p.keyFace(x, mid, p.shortKey(label, room), tint, over, pressed)
		return
	}
	p.layoutShortcut(x, label, func(x int, s string, key bool) {
		if key {
			p.keyFace(x, mid, s, tint, over, pressed)
		} else {
			p.note(x, mid+4, s, p.dim)
		}
	})
}

// A key seen from above: a cap whose sides slope down to a wider base, with
// more of the front showing. The label's line is the middle of the cap.
func (p *painter) keyFace(x, mid int, key string, tint ink, over, pressed bool) {
	w := p.keyWidth(key)
	base := box{x, mid - keyH/2 - 2, w, keyH + 6}
	shadow := base
	shadow.y++
	p.rounded(shadow, keyRadius+2, ink(0).opacity(30))
	lift := uint8(26)
	if over {
		lift = 40
	}
	edge, side, front := p.bg.mix(0, 60), p.bg.mix(tint, 17), p.bg.mix(tint, 17).mix(0, 45)
	face, rim := p.bg.mix(tint, lift), p.bg.mix(tint, lift+14)
	if p.lightBackground() { // a light theme has white keys
		edge, side, front = p.bg.mix(p.fg, 48), p.bg.mix(tint, 12), p.bg.mix(p.fg, 28)
		face, rim = ink(0xffffff).mix(tint, (lift-26)/2), p.bg.mix(tint, 26)
	}
	// The sides end above the front, which is in shade.
	d, r := p.bordered(base, keyRadius+2, 1, edge, front)
	d.h -= p.px(3)
	p.roundedPixels(d, r, side)
	p.lightPixels(d, r, ink(0xffffff).opacity(10))
	top := box{x + 3, mid - keyH/2, w - 6, keyH}
	if pressed {
		top.y += 2
	}
	d, r = p.bordered(top, keyRadius, 1, rim, face)
	p.lightPixels(d, r, ink(0xffffff).opacity(18))
	p.note(x+(w-p.width(&p.small, key))/2, top.y+top.h/2+4, key, face.mix(tint, 190))
}

// The outline of a key that isn't there yet.
func (p *painter) ghostKey(x, mid int, label string, fg ink) {
	w := p.keyWidth(label)
	p.outlined(box{x, mid - keyH/2 - 1, w, keyH + 2}, keyRadius, p.bg.mix(fg, 70), p.bg)
	p.note(x+(w-p.width(&p.small, label))/2, mid+4, label, fg)
}
