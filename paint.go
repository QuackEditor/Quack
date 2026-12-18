package main

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"image"
	"image/draw"
	"os"
	"path/filepath"
)

type ink uint32

const (
	bg        ink = 0x17191f
	pane      ink = 0x121419
	top       ink = 0x101217
	border    ink = 0x282c35
	hover     ink = 0x202530
	active    ink = 0x263345
	current   ink = 0x1e222b
	selection ink = 0x344c6d
	fg        ink = 0xdadfe9
	dim       ink = 0x909aaf
	muted     ink = 0x737f96
	blue      ink = 0x85bcfa
	teal      ink = 0x72d6cf
	purple    ink = 0xc6a0fa
	green     ink = 0xaddb9a
	gold      ink = 0xf5c580
	red       ink = 0xff8795
)

type box struct{ x, y, w, h int }

func (b box) has(x, y int) bool { return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h }

type quad struct {
	x, y, w, h, u, v float32
	color            ink
}
type glyph struct {
	at                box
	left, dy, advance int
}
type face struct {
	font.Face
	glyphs map[rune]glyph
}
type painter struct {
	win *window
	scale
	w, h              int
	clip              box
	penX, penY, nextY int
	code, ui, small   face
	cw, lh            int
	list              []quad
}

func chooseFont(paths ...string) *opentype.Font {
	for _, path := range paths {
		if path == "" {
			continue
		}
		if data, e := os.ReadFile(path); e == nil {
			if f, e := opentype.Parse(data); e == nil {
				return f
			}
		}
	}
	f, _ := opentype.Parse(gomono.TTF)
	return f
}
func newFace(f *opentype.Font, px int) face {
	v, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	return face{v, make(map[rune]glyph)}
}
func (p *painter) fonts(size int) {
	if p.code.Face != nil {
		p.code.Close()
		p.ui.Close()
		p.small.Close()
	}
	home, _ := os.UserHomeDir()
	mono := chooseFont(os.Getenv("QC_FONT"), filepath.Join(home, ".local/share/fonts/JetBrainsMono-Regular.ttf"), "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf")
	sans := chooseFont("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf")
	p.scale = p.win.pixelScale
	p.code = newFace(mono, p.px(size))
	p.ui = newFace(sans, p.px(14))
	p.small = newFace(sans, p.px(12))
	a, _ := p.code.GlyphAdvance('M')
	p.cw = max(1, p.logical(a.Round()))
	p.lh = size*3/2 + 1
	p.resetAtlas()
}
func (p *painter) resetAtlas() {
	p.penX = 0
	p.penY = 0
	p.nextY = 0
	clear(p.code.glyphs)
	clear(p.ui.glyphs)
	clear(p.small.glyphs)
}
func (p *painter) glyph(f *face, r rune) glyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	dr, mask, pt, adv, ok := f.Glyph(fixed.Point26_6{}, r)
	if !ok {
		dr, mask, pt, adv, _ = f.Glyph(fixed.Point26_6{}, '�')
	}
	w, h := dr.Dx(), dr.Dy()
	if p.penX+w > 1024 {
		p.penX = 0
		p.penY = p.nextY
	}
	if p.penY+h > 1024 {
		p.flush()
		p.resetAtlas()
	}
	g := glyph{box{p.penX, p.penY, w, h}, dr.Min.X, dr.Min.Y, p.logical(adv.Round())}
	if w*h > 0 {
		b := image.NewAlpha(image.Rect(0, 0, w, h))
		draw.Draw(b, b.Bounds(), mask, pt, draw.Src)
		upload(p.penX, p.penY, w, h, b.Pix)
		p.penX += w + 1
		p.nextY = max(p.nextY, p.penY+h+1)
	}
	f.glyphs[r] = g
	return g
}
func (p *painter) emit(x, y, w, h, u, v int, c ink) {
	b := p.rect(p.clip)
	if x < b.x {
		if u >= 0 {
			u += b.x - x
		}
		w -= b.x - x
		x = b.x
	}
	if y < b.y {
		v += b.y - y
		h -= b.y - y
		y = b.y
	}
	w = min(w, b.x+b.w-x)
	h = min(h, b.y+b.h-y)
	if w <= 0 || h <= 0 {
		return
	}
	p.list = append(p.list, quad{float32(x), float32(y), float32(w), float32(h), float32(u), float32(v), c})
}
func (p *painter) fill(x, y, w, h int, c ink) {
	b := p.rect(box{x, y, w, h})
	p.emit(b.x, b.y, b.w, b.h, -1, 0, c)
}
func (p *painter) char(f *face, r rune, x, y int, c ink) int {
	g := p.glyph(f, r)
	b := g.at
	if b.w != 0 {
		p.emit(p.px(x)+g.left, p.px(y)+g.dy, b.w, b.h, b.x, b.y, c)
	}
	return g.advance
}
func (p *painter) label(f *face, x, baseline int, s string, c ink) int {
	for _, r := range s {
		if x >= p.clip.x+p.clip.w {
			break
		}
		x += p.char(f, r, x, baseline, c)
	}
	return x
}
func (p *painter) text(x, y int, s string, c ink) int { return p.label(&p.ui, x, y, s, c) }
func (p *painter) note(x, y int, s string, c ink) int { return p.label(&p.small, x, y, s, c) }
func (p *painter) width(f *face, s string) int {
	n := 0
	for _, r := range s {
		n += p.glyph(f, r).advance
	}
	return n
}
func (p *painter) flush() { p.win.batch(p.list); p.list = p.list[:0] }
func (p *painter) full()  { p.clip = box{0, 0, p.w, p.h} }
func (p *painter) cross(x, y int, c ink) {
	for i := -4; i <= 4; i++ {
		p.fill(x+i, y+i, 2, 1, c)
		p.fill(x+i, y-i, 2, 1, c)
	}
}
func (p *painter) dot(x, y int, c ink) { p.fill(x-3, y-2, 7, 5, c); p.fill(x-2, y-3, 5, 7, c) }
func (p *painter) arrow(x, y int, down bool, c ink) {
	for i := 0; i <= 4; i++ {
		if down {
			p.fill(x-4+i, y-2+i, 2, 1, c)
			p.fill(x+4-i, y-2+i, 2, 1, c)
		} else {
			p.fill(x-2+i, y-4+i, 2, 1, c)
			p.fill(x-2+i, y+4-i, 2, 1, c)
		}
	}
}
func (p *painter) magnifier(x, y int, c ink) {
	for i := -5; i <= 5; i++ {
		for j := -5; j <= 5; j++ {
			if n := i*i + j*j; n >= 16 && n <= 27 {
				p.fill(x+i, y+j, 1, 1, c)
			}
		}
	}
	for i := 3; i <= 7; i++ {
		p.fill(x+i, y+i, 2, 1, c)
	}
}
