package main

import (
	"bytes"
	"image"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const maxEmojiBytes = 128

// Count cells on one display row without building a column index.
func displayCells(b []byte, tab int) int {
	if asciiOnly(b) {
		return len(b) + (tab-1)*bytes.Count(b, []byte{'\t'})
	}
	n := 0
	for len(b) > 0 {
		l, cells, _ := displayUnit(b)
		if b[0] == '\t' {
			cells = tab
		}
		n += cells
		b = b[l:]
	}
	return n
}

// Keep the ASCII path cheap and count CR and LF separately for the line
// index. The editor handles CRLF as a single navigation step.
func displayUnit(b []byte) (length, cells int, emoji bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	if b[0] < 32 || b[0] < 128 && (len(b) == 1 || b[1] < 128) {
		return 1, 1, false
	}
	r, n := utf8.DecodeRune(b)
	// Avoid a grapheme table lookup for ordinary single-cell text and
	// common CJK ideographs when no mark follows.
	if r < 0x600 || r >= 0x4e00 && r <= 0x9fff {
		next, _ := utf8.DecodeRune(b[n:])
		if n == len(b) || !extendsBase(next) {
			if r >= 0x4e00 {
				return n, 2, false
			}
			return n, 1, false
		}
	}
	cluster, _, width, _ := uniseg.FirstGraphemeCluster(b[:min(maxEmojiBytes, len(b))], -1)
	// Keep text symbols in the code font unless the author requested
	// emoji presentation. Keycaps are two cells even on ASCII digits.
	switch {
	case r < 128:
		emoji = (digit(byte(r)) || r == '#' || r == '*') && (bytes.HasSuffix(cluster, []byte("\u20e3")) || bytes.HasSuffix(cluster, []byte("\ufe0f")))
	case r >= 0x1f000 && r <= 0x1faff || r >= 0x2000 && r <= 0x32ff || r == 0xa9 || r == 0xae:
		emoji = width == 2 && (r >= 0x1f000 || r < 0x3000) || bytes.Contains(cluster, []byte("\ufe0f"))
	}
	if emoji {
		width = 2
	}
	return len(cluster), clamp(width, 1, 2), emoji
}

type emojiKey struct {
	text string
	size int
}
type textRuns struct {
	monoPath            string
	codePx              float64 // physical size of the code font
	fontPx              int     // the same in whole pixels
	monoFont, colorFont runFont
	operators           map[string]glyph
	emojis              map[emojiKey]box
	clusters            map[string]glyph
	fallbacks           []fallbackFont
	triedBlocks         map[[2]int]bool
}

func (r *textRuns) close() {
	r.monoFont.close()
	r.colorFont.close()
	for i := range r.fallbacks {
		r.fallbacks[i].close()
	}
}

// Use four adjacent texels per color pixel. Plain editor windows keep the
// existing single-channel, 1 MiB atlas. The offset selects the color shader.
func (p *painter) drawEmoji(text string, x, baselinePx, width, px int, tint ink) bool {
	if p.emojis == nil {
		return false
	}
	size := min(width, px*5/4)
	key := emojiKey{text, size}
	b, ok := p.emojis[key]
	if !ok {
		if !p.colorFont.tried {
			p.colorFont.open(emojiPath(), float64(px))
		}
		if img := p.colorFont.emoji(text, size); img != nil {
			b = p.cacheRGBA(img)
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
	p.emit(p.drawX(x)+(width-b.w)/2, baselinePx-px/3-b.h/2, b.w, b.h, b.x, b.y, tint)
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
			p.monoFont.open(p.monoPath, p.codePx)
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
	if n, _, emoji := displayUnit([]byte(s[:min(len(s), maxEmojiBytes)])); emoji {
		return n
	}
	return 0
}

func nextUnit(s string) int {
	if len(s) < 2 || s[0] < 128 && s[1] < 128 {
		return min(1, len(s))
	}
	n, _, _ := displayUnit([]byte(s[:min(len(s), maxEmojiBytes)]))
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
// must all advance over the same cluster as keyboard navigation.
func (p *painter) labelUnit(f *face, s string) (int, int) {
	if n := emojiText(s); n > 0 {
		return n, p.logical(f.Metrics().Height.Round()) * 64
	}
	n := nextUnit(s)
	width := 0
	for _, r := range s[:n] {
		g := p.glyph(f, r)
		width += g.advance*64 + g.sub
	}
	return n, width
}

type fallbackFont struct {
	runFont
	path string
	px   int
}

// Query the installed fonts only on a miss, at most once per Unicode block
// and size. Try already opened faces first, especially for large CJK ranges.
func (r *textRuns) fallbackMask(text string, width, px int) (*image.Alpha, int) {
	for i := range r.fallbacks {
		f := &r.fallbacks[i]
		if f.px == px {
			if b, y := f.mask(text, width, px, shapeCluster); b != nil {
				return b, y
			}
		}
	}
	first, _ := utf8.DecodeRuneInString(text)
	key := [2]int{int(first) >> 8, px}
	if r.triedBlocks[key] || len(r.fallbacks) >= 32 {
		return nil, 0
	}
	if r.triedBlocks == nil {
		r.triedBlocks = make(map[[2]int]bool)
	}
	r.triedBlocks[key] = true
	paths := nativeFallbackPaths()
	if paths == nil {
		paths = []string{matchFont("sans-serif:charset=" + strconv.FormatInt(int64(first), 16))}
	}
	for _, path := range paths {
		known := false
		for i := range r.fallbacks {
			f := &r.fallbacks[i]
			if f.px == px && f.path == path {
				known = true
				break
			}
		}
		if known || path == "" {
			continue
		}
		f := fallbackFont{path: path, px: px}
		f.open(path, float64(px))
		if f.face == nil {
			continue
		}
		r.fallbacks = append(r.fallbacks, f)
		if b, y := f.mask(text, width, px, shapeCluster); b != nil {
			return b, y
		}
	}
	return nil, 0
}

func (p *painter) drawCluster(text []byte, cells, x, y int, color ink) bool {
	if p.monoPath == "" {
		return false
	}
	g, ok := p.clusters[string(text)]
	if !ok {
		if !p.monoFont.tried {
			p.monoFont.open(p.monoPath, p.codePx)
		}
		width := p.px(cells * p.cw)
		mask, dy := p.monoFont.mask(string(text), width, p.fontPx, shapeCluster)
		if mask == nil {
			mask, dy = p.fallbackMask(string(text), width, p.fontPx)
		}
		if mask != nil {
			g.at = p.cacheMask(mask)
			g.dy = dy
		}
		if p.clusters == nil {
			p.clusters = make(map[string]glyph)
		}
		if len(p.clusters) >= 4096 {
			clear(p.clusters)
		}
		p.clusters[string(text)] = g
	}
	b := g.at
	if b.w == 0 {
		return false
	}
	p.emit(p.drawX(x), p.drawY(y)+g.dy, b.w, b.h, b.x, b.y, color)
	return true
}
