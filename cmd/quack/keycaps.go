package main

import "strings"

// Shortcuts drawn as the keys of a keyboard, with a plus between keys that
// are held together and a wider gap between two strokes.
const (
	keyH      = 24
	keyRadius = 5
	plusGap   = 16
	strokeGap = 12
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

func (p *painter) keyWidth(key string) int { return max(keyH, p.width(&p.small, key)+14) }

func (p *painter) shortcutWidth(label string) int {
	return p.layoutShortcut(0, label, func(int, string, bool) {})
}

// Call put for each key and for the plain text between keys. Return the end.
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
					put(x+(plusGap-p.width(&p.small, "+"))/2, "+", false)
					x += plusGap
				}
				put(x, key, true)
				x += p.keyWidth(key)
			}
		}
	}
	return x
}

// Too many keys for the room become one key with the whole text.
func (p *painter) drawShortcut(x, mid, room int, label string, tint ink, pressed bool) {
	if p.shortcutWidth(label) > room {
		p.keyFace(x, mid, p.fitName(&p.small, label, room-14), tint, pressed)
		return
	}
	p.layoutShortcut(x, label, func(x int, s string, key bool) {
		if key {
			p.keyFace(x, mid, s, tint, pressed)
		} else {
			p.note(x, mid+4, s, p.dim)
		}
	})
}

// A raised key: a lit top above a darker front edge. Pressing lowers it.
func (p *painter) keyFace(x, mid int, key string, tint ink, pressed bool) {
	b := box{x, mid - keyH/2, p.keyWidth(key), keyH}
	base := p.bg.mix(tint, 26)
	p.rounded(b, keyRadius, base.mix(0, 110))
	top := b
	top.h -= 3
	if pressed {
		top.y += 2
	}
	d, r := p.bordered(top, keyRadius, 1, p.bg.mix(tint, 66), base)
	p.lightPixels(d, r, ink(0xffffff).opacity(40))
	p.note(x+(b.w-p.width(&p.small, key))/2, top.y+top.h/2+4, key, tint)
}

// The outline of a key that isn't there yet.
func (p *painter) ghostKey(x, mid int, label string, fg ink) {
	w := p.keyWidth(label)
	p.outlined(box{x, mid - keyH/2, w, keyH}, keyRadius, p.bg.mix(fg, 70), p.bg)
	p.note(x+(w-p.width(&p.small, label))/2, mid+4, label, fg)
}
