package main

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const maxEmojiBytes = 128

// Plain text symbols stay in the code font unless the author explicitly
// requested emoji presentation. Recognize modifiers, flags and ZWJ sequences
// as one unit, including keycaps whose first character is ASCII.
func emojiLen(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	if b[0] < 0x80 {
		if len(b) < 4 || b[1] < 0xe0 || !(digit(b[0]) || b[0] == '#' || b[0] == '*') {
			return 0
		}
	} else if b[0] != 0xf0 && b[0] != 0xe2 && b[0] != 0xe3 && b[0] != 0xc2 && b[0] != 0xef {
		return 0
	}
	r, _ := utf8.DecodeRune(b)
	if r >= 128 && !(r >= 0x1f000 && r <= 0x1faff || r >= 0x2000 && r <= 0x32ff || r == 0xa9 || r == 0xae) {
		return 0
	}
	cluster, _, width, _ := uniseg.FirstGraphemeCluster(b[:min(maxEmojiBytes, len(b))], -1)
	if r < 128 {
		if bytes.HasSuffix(cluster, []byte("\u20e3")) || bytes.HasSuffix(cluster, []byte("\ufe0f")) {
			return len(cluster)
		}
		return 0
	}
	if width == 2 && (r >= 0x1f000 || r < 0x3000) || bytes.Contains(cluster, []byte("\ufe0f")) {
		return len(cluster)
	}
	return 0
}

type emojiKey struct {
	text string
	size int
}
type textRuns struct {
	monoPath            string
	fontPx              int
	monoFont, colorFont runFont
	operators           map[string]glyph
	emojis              map[emojiKey]box
}

func (r *textRuns) close() {
	r.monoFont.close()
	r.colorFont.close()
}

// Use four adjacent texels per color pixel. Plain editor windows keep the
// existing single-channel, 1 MiB atlas. The offset selects the color shader.
func (p *painter) drawEmoji(text string, x, baseline, width, px int, tint ink) bool {
	if p.emojis == nil {
		return false
	}
	size := min(width, px*5/4)
	key := emojiKey{text, size}
	b, ok := p.emojis[key]
	if !ok {
		if !p.colorFont.tried {
			p.colorFont.open(emojiPath(), px)
		}
		if img := p.colorFont.emoji(text, size); img != nil {
			p.penX = (p.penX + 3) &^ 3
			b = p.cachePixels(img.Stride, img.Rect.Dy(), img.Pix)
			b.x, b.w = 1024+b.x/4, b.w/4
		}
		if len(p.emojis) >= 4096 {
			clear(p.emojis)
		}
		key.text = strings.Clone(text)
		p.emojis[key] = b
	}
	if b.w == 0 {
		return false
	}
	p.emit(p.drawX(x)+(width-b.w)/2, p.drawY(baseline)-px/3-b.h/2, b.w, b.h, b.x, b.y, tint)
	return true
}

func operatorLen(b []byte) int {
	const ops = "=<>!+-*/&|~:^%?.#@\\$"
	if len(b) < 2 || strings.IndexByte(ops, b[0]) < 0 || strings.IndexByte(ops, b[1]) < 0 {
		return 0
	}
	n := 2
	for n < min(8, len(b)) && strings.IndexByte(ops, b[n]) >= 0 {
		n++
	}
	return n
}

func (p *painter) drawOperator(op []byte, x, y int, color ink) bool {
	if p.monoPath == "" {
		return false
	}
	g, ok := p.operators[string(op)]
	if !ok {
		if !p.monoFont.tried {
			p.monoFont.open(p.monoPath, p.fontPx)
		}
		if mask, dy := p.monoFont.operator(string(op), p.px(len(op)*p.cw), p.fontPx); mask != nil {
			g.at = p.cacheMask(mask)
			g.dy = dy
		}
		// Also cache misses in fonts with no substitutions.
		if len(p.operators) >= 4096 {
			clear(p.operators)
		}
		p.operators[string(op)] = g
	}
	b := g.at
	if b.w == 0 {
		return false
	}
	p.emit(p.drawX(x), p.drawY(y)+g.dy, b.w, b.h, b.x, b.y, color)
	return true
}

func emojiText(s string) int {
	if len(s) == 0 || s[0] < 128 && (len(s) < 4 || s[1] < 0xe0) {
		return 0
	}
	return emojiLen([]byte(s[:min(len(s), maxEmojiBytes)]))
}

func nextUnit(s string) int {
	if n := emojiText(s); n > 0 {
		return n
	}
	_, n := utf8.DecodeRuneInString(s)
	return n
}

func previousUnit(s string) int {
	if len(s) == 0 || s[len(s)-1] < 128 {
		return min(1, len(s))
	}
	// Field contents have no page index. Only the final cluster matters.
	s = s[max(0, len(s)-maxEmojiBytes):]
	for len(s) > 0 {
		n := nextUnit(s)
		if n == len(s) {
			return n
		}
		s = s[n:]
	}
	return 0
}

// Labels use a proportional face. Hit testing, clipping and measurement
// must all advance over an entire emoji just as drawing does.
func (p *painter) labelUnit(f *face, s string) (int, int) {
	if n := emojiText(s); n > 0 {
		return n, p.logical(f.Metrics().Height.Round())
	}
	r, n := utf8.DecodeRuneInString(s)
	return n, p.glyph(f, r).advance
}
