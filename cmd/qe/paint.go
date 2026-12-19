package main

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"unicode/utf8"
)

type ink uint32

// The high byte stores transparency, so plain RGB colors stay opaque.
func (c ink) opacity(alpha uint8) ink { return c | ink(255-alpha)<<24 }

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
	*palette
	textRuns
	win *window
	scale
	w, h                       int
	clip                       box
	shiftX, shiftY             scrollShift
	penX, penY, nextY          int
	code, ui, small, heading   face
	files, italic, dialogTitle face
	fileBaseline, fileLine     int
	monoName                   string
	icons                      [iconCount]box
	disks                      [24]box
	lights                     map[lightProfile]box
	tabMask, selectionMask     box
	panelShadow                box
	cw, lh                     int
	list                       []quad
	blink                      caretBlink
	hasCaret, splitFrame       bool
}

func chooseFont(paths ...string) (*opentype.Font, string) {
	for _, path := range paths {
		if path == builtInMono {
			break
		}
		if path == "" {
			continue
		}
		if data, e := os.ReadFile(path); e == nil {
			if f, e := opentype.Parse(data); e == nil {
				return f, path
			}
		}
	}
	f, _ := opentype.Parse(gomono.TTF)
	return f, ""
}
func newFace(f *opentype.Font, px int) face {
	v, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	return face{v, make(map[rune]glyph)}
}

const dejavuMonoPath = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"
const firaCodePath = "/usr/share/fonts/truetype/firacode/FiraCode-Regular.ttf"

func jetBrainsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/fonts/JetBrainsMono-Regular.ttf")
}

func (a *app) fonts() {
	p := a.painter
	size := a.Font
	if a.settings != nil {
		size = a.prefs.FontSize
	}
	if p.code.Face != nil {
		p.code.Close()
		p.ui.Close()
		p.files.Close()
		p.small.Close()
		p.heading.Close()
		if p.dialogTitle.Face != nil {
			p.dialogTitle.Close()
			p.dialogTitle = face{}
		}
	}
	p.textRuns.close()
	mono, path := chooseFont(a.prefs.FontFile, os.Getenv("QE_FONT"), os.Getenv("QC_FONT"), jetBrainsPath(), firaCodePath, dejavuMonoPath)
	p.monoName, _ = mono.Name(nil, sfnt.NameIDFamily)
	sans, _ := chooseFont("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf")
	p.scale = p.win.pixelScale
	p.textRuns = textRuns{monoPath: path, fontPx: p.px(size), operators: make(map[string]glyph), emojis: make(map[emojiKey]box)}
	p.code = newFace(mono, p.px(size))
	p.ui = newFace(sans, p.px(14))
	p.files = newFace(sans, p.px(a.prefs.FontSize))
	a.tabRow.titles = nil
	m := p.files.Metrics()
	p.fileLine = p.logical((m.Ascent + m.Descent).Ceil())
	p.fileBaseline = p.logical((m.Ascent - m.Descent).Round()) / 2
	// Reuse the file face and advances so pinning never moves adjacent tabs.
	p.italic = face{p.files.Face, make(map[rune]glyph)}
	p.small = newFace(sans, p.px(12))
	p.heading = newFace(sans, p.px(25))
	advance, _ := p.code.GlyphAdvance('M')
	p.cw = max(1, p.logical(advance.Round()))
	p.lh = size*a.prefs.LineHeight/100 + 1
	p.resetAtlas()
}
func (p *painter) resetAtlas() {
	p.penX = 0
	p.penY = 0
	p.nextY = 0
	clear(p.code.glyphs)
	clear(p.ui.glyphs)
	clear(p.files.glyphs)
	clear(p.italic.glyphs)
	clear(p.small.glyphs)
	clear(p.heading.glyphs)
	clear(p.dialogTitle.glyphs)
	clear(p.operators)
	clear(p.emojis)
	clear(p.icons[:])
	clear(p.disks[:])
	clear(p.lights)
	p.tabMask = box{}
	p.selectionMask = box{}
	p.panelShadow = box{}
}
func (p *painter) glyph(f *face, r rune) glyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	dr, mask, pt, adv, ok := f.Glyph(fixed.Point26_6{}, r)
	if !ok {
		dr, mask, pt, adv, _ = f.Glyph(fixed.Point26_6{}, '�')
	}
	g := glyph{left: dr.Min.X, dy: dr.Min.Y, advance: p.logical(adv.Round())}
	if !dr.Empty() {
		b := image.NewAlpha(image.Rect(0, 0, dr.Dx(), dr.Dy()))
		draw.Draw(b, b.Bounds(), mask, pt, draw.Src)
		if f == &p.italic {
			b = slant(b)
			g.left -= dr.Max.Y / 5
		}
		g.at = p.cacheMask(b)
	}
	f.glyphs[r] = g
	return g
}

// Shear the preview glyph once on its way into the atlas. Split coverage
// between adjacent pixels for fractional offsets at small sizes.
func slant(src *image.Alpha) *image.Alpha {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	out := image.NewAlpha(image.Rect(0, 0, w+(h+4)/5, h))
	for y := 0; y < h; y++ {
		shift := h - 1 - y
		i := y*out.Stride + shift/5
		f := shift % 5
		prev := 0
		for _, alpha := range src.Pix[y*src.Stride:][:w] {
			out.Pix[i] = uint8((prev*f + int(alpha)*(5-f) + 2) / 5)
			i++
			prev = int(alpha)
		}
		out.Pix[i] = uint8((prev*f + 2) / 5)
	}
	return out
}

// The optional inverse disk supplies antialiased inside corners without
// painting over the active line or other backgrounds.
func diskMask(r int, withInverse bool) *image.Alpha {
	w := 2 * r
	if withInverse {
		w *= 2
	}
	img := image.NewAlpha(image.Rect(0, 0, w, 2*r))
	for y := 0; y < 2*r; y++ {
		for x := 0; x < 2*r; x++ {
			d := math.Hypot(float64(x-r)+0.5, float64(y-r)+0.5)
			alpha := uint8(255 * min(1.0, max(0.0, float64(r)+0.5-d)))
			img.Pix[y*w+x] = alpha
			if withInverse {
				img.Pix[y*w+x+2*r] = 255 - alpha
			}
		}
	}
	return img
}

func (p *painter) cacheMask(b *image.Alpha) box {
	return p.cachePixels(b.Rect.Dx(), b.Rect.Dy(), b.Pix)
}

func (p *painter) cachePixels(w, h int, pixels []byte) box {
	if p.penX+w > 1024 {
		p.penX = 0
		p.penY = p.nextY
	}
	if p.penY+h > 1024 {
		p.splitFrame = true
		p.flush()
		p.resetAtlas()
	}
	at := box{p.penX, p.penY, w, h}
	upload(at.x, at.y, w, h, pixels)
	p.penX += w + 1
	p.nextY = max(p.nextY, p.penY+h+1)
	return at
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

// Snap each point in unscrolled content coordinates, then translate by a
// shared integer displacement. Rounding after scrolling would change the
// gaps between adjacent glyphs and baselines on fractional-DPI displays.
// The clip in emit stays in window coordinates.
func (p *painter) drawX(x int) int { return p.px(x+p.shiftX.logical) - p.shiftX.physical }
func (p *painter) drawY(y int) int { return p.px(y+p.shiftY.logical) - p.shiftY.physical }
func (p *painter) drawRect(b box) box {
	x, y := p.drawX(b.x), p.drawY(b.y)
	return box{x, y, p.drawX(b.x+b.w) - x, p.drawY(b.y+b.h) - y}
}
func (p *painter) fill(x, y, w, h int, c ink) {
	b := p.drawRect(box{x, y, w, h})
	p.emit(b.x, b.y, b.w, b.h, -1, 0, c)
}
func (p *painter) char(f *face, r rune, x, y int, c ink) int {
	g := p.glyph(f, r)
	b := g.at
	if b.w != 0 {
		p.emit(p.drawX(x)+g.left, p.drawY(y)+g.dy, b.w, b.h, b.x, b.y, c)
	}
	return g.advance
}
func (p *painter) label(f *face, x, baseline int, s string, c ink) int {
	for len(s) > 0 && x < p.clip.x+p.clip.w {
		r, l := utf8.DecodeRuneInString(s)
		if n := emojiText(s); n > 0 {
			px := f.Metrics().Height.Round()
			if !p.drawEmoji(s[:n], x, baseline, px, px, c) {
				p.char(f, r, x, baseline, c)
			}
			x += p.logical(px)
			s = s[n:]
		} else {
			x += p.char(f, r, x, baseline, c)
			s = s[l:]
		}
	}
	return x
}
func (p *painter) text(x, y int, s string, c ink) int { return p.label(&p.ui, x, y, s, c) }
func (p *painter) note(x, y int, s string, c ink) int { return p.label(&p.small, x, y, s, c) }
func (p *painter) width(f *face, s string) int {
	n := 0
	for len(s) > 0 {
		l, w := p.labelUnit(f, s)
		n += w
		s = s[l:]
	}
	return n
}
func (p *painter) flush() { p.win.batch(p.list, p.blink.fade); p.list = p.list[:0] }
func (p *painter) full()  { p.clip = box{0, 0, p.w, p.h} }
