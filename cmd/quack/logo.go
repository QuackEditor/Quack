package main

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"github.com/QuackEditor/Quack/assets/icons/quack"
	"golang.org/x/image/draw"
)

type logoKind int

const (
	iconDuck logoKind = iota
	iconMacDuck
	iconProjectDuck
	iconWelcomeDuck
	iconStartDuck
)

var (
	logoSize  = [...]int{32, 24, projectDuckSize, 72, 116}
	logoDrop  = [...]int{1, 1, 4, 3, 5} // how far the shadow falls
	iconSVG   = icons.SVG
	iconPNG   = icons.PNG
	windowArt = sync.OnceValue(func() image.Image { return decodeIcon(icons.Window) })
)

func decodeIcon(data []byte) image.Image {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		panic(err) // embedded PNG, validated by TestWindowIcon
	}
	return img
}

func scaleIcon(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	if dst.Rect == src.Bounds() {
		draw.Draw(dst, dst.Rect, src, image.Point{}, draw.Src)
	} else {
		draw.BiLinear.Scale(dst, dst.Rect, src, src.Bounds(), draw.Src, nil)
	}
	return dst
}

func appIcon(size int) *image.NRGBA { return scaleIcon(windowArt(), size) }

func (p *painter) prepareIcons(factor scale, welcome bool) <-chan *image.NRGBA {
	ready := make(chan *image.NRGBA, 1)
	go func() {
		icon := appIcon(128)
		if welcome {
			p.welcomeImage(factor.px(logoSize[iconStartDuck]))
		}
		// Reserve a quarter of the atlas for the first batch of uploads.
		// The GL thread releases the scratch space on the first flush.
		p.staging = make([]byte, 0, 256*1024)
		ready <- icon
	}()
	return ready
}

// Keep only the displayed pixels. The light-theme shadow and the color
// tiles use the same scaled image, including after an atlas reset.
func (p *painter) welcomeImage(size int) *image.NRGBA {
	size = min(511, size)
	if p.welcomeDuck == nil || p.welcomeDuck.Rect.Dx() != size {
		p.welcomeDuck = scaleIcon(decodeIcon(icons.Welcome), size)
	}
	return p.welcomeDuck
}

func (p *painter) logoImage(id logoKind) *image.NRGBA {
	size := min(511, p.px(logoSize[id]))
	if id == iconStartDuck || id == iconWelcomeDuck {
		return p.welcomeImage(size)
	}
	return scaleIcon(windowArt(), size)
}

// Save a syntax role, so the logo follows the selected theme.
var logoAccents = [...]struct {
	role, label string
	syntax      ink
}{
	{"", "Quack yellow", 0},
	{"blue", "Blue", syntaxRoles.blue},
	{"teal", "Teal", syntaxRoles.teal},
	{"purple", "Purple", syntaxRoles.purple},
	{"green", "Green", syntaxRoles.green},
	{"gold", "Gold", syntaxRoles.gold},
	{"red", "Red", syntaxRoles.red},
	{"function", "Function", syntaxRoles.function},
}

func logoColorIndex(role string) int {
	for i, accent := range logoAccents {
		if accent.role == role {
			return i
		}
	}
	return 0
}

// Some themes use a neutral for a syntax role or share one color between
// several roles. Show each distinct accent once, falling back to the brand
// artwork without losing the saved role when switching themes.
func (p *palette) logoChoice(i int) int {
	if i == 0 {
		return 0
	}
	colors := p.syntaxColors()
	c := colors[logoAccents[i].syntax]
	r, g, b := c>>16&255, c>>8&255, c&255
	lo, hi := min(r, g, b), max(r, g, b)
	if hi-lo < 24 || hi <= 40 || lo >= 230 || c == p.bg {
		return 0
	}
	for j := 1; j < i; j++ {
		if c == colors[logoAccents[j].syntax] {
			return j
		}
	}
	return i
}

func (a *app) logo(id logoKind, x, y int) {
	i := logoColorIndex(a.prefs.LogoColor)
	if s := a.settings; s != nil && s.logoHover != 0 {
		i = int(s.logoHover - firstLogoColor)
	}
	a.coloredLogo(id, x, y, a.logoChoice(i))
}

func (p *painter) coloredLogo(id logoKind, x, y, index int) {
	if index != 0 {
		p.tintLogo(id, x, y, p.syntaxColors()[logoAccents[index].syntax])
		return
	}
	if p.lightBackground() {
		drop := logoDrop[id]
		p.icon(iconDuckShadow+symbol(id), x+drop, y+drop, p.teal.mix(p.fg, 140))
	}
	// Use the color glyph path for the gradients. A 1024-byte atlas row
	// holds 256 RGBA pixels, so split high-DPI artwork into vertical strips.
	size := min(511, p.px(logoSize[id]))
	tiles := &p.logos[id]
	if tiles[0].w == 0 {
		img := p.logoImage(id)
		// Avoid resetting the atlas between the two halves of one image.
		if size > 256 && p.nextY+2*size+1 > 1024 {
			p.splitFrame = true
			p.flush(false)
			p.resetAtlas()
		}
		for i, start := 0, 0; start < size; i, start = i+1, start+256 {
			b := image.Rect(start, 0, min(size, start+256), size)
			tile := img
			if b.Dx() != size {
				tile = image.NewNRGBA(image.Rect(0, 0, b.Dx(), size))
				draw.Draw(tile, tile.Rect, img, b.Min, draw.Src)
			}
			tiles[i] = p.cacheRGBA(tile)
		}
	}
	left, top := p.drawX(x)-size/2, p.drawY(y)-size/2
	for _, b := range tiles {
		if b.w != 0 {
			p.emit(left, top, b.w, b.h, b.x, b.y, 0)
			left += b.w
		}
	}
}

// Tint only the artwork. A silhouette behind it would fill the eye and wing
// instead of letting the surface under the duck show through.
func (p *painter) tintLogo(id logoKind, x, y int, color ink) {
	tiles := &p.logoTints[id]
	var masks [3]*image.Alpha
	for i, c := range [...]ink{color, 0xffffff, 0} {
		if tiles[i].w == 0 {
			if masks[0] == nil {
				masks = logoMasks(p.logoImage(id))
			}
			tiles[i] = p.cacheMask(masks[i])
		}
		b := tiles[i]
		p.emit(p.drawX(x)-b.w/2, p.drawY(y)-b.h/2, b.w, b.h, b.x, b.y, c)
	}
}

func logoMasks(img *image.NRGBA) [3]*image.Alpha {
	shape, light, shade := image.NewAlpha(img.Rect), image.NewAlpha(img.Rect), image.NewAlpha(img.Rect)
	// The green channel tracks the yellow-to-orange gradient of the duck.
	for i := range shape.Pix {
		g, alpha := int(img.Pix[i*4+1]), int(img.Pix[i*4+3])
		shape.Pix[i] = byte(alpha)
		light.Pix[i] = byte(max(0, g-205) * 2 * alpha / 255)
		shade.Pix[i] = byte(max(0, 205-g) * alpha / 255)
	}
	return [3]*image.Alpha{shape, light, shade}
}

// A solid silhouette gives the eye and wing contrast on light water
// and light themes.
func logoShadow(img *image.NRGBA) *image.Alpha {
	size := img.Rect.Dx()
	mask := image.NewAlpha(img.Rect)
	draw.Draw(mask, mask.Rect, img, image.Point{}, draw.Src)
	for y := 0; y < size; y++ {
		row := mask.Pix[y*mask.Stride:][:size]
		// Fill the enclosed holes in the body, leaving the detached bill alone.
		start := size / 3
		first, last := bytes.IndexByte(row[start:], 255), bytes.LastIndexByte(row[start:], 255)
		if first >= 0 {
			for i := start + first; i < start+last; i++ {
				row[i] = 255
			}
		}
	}
	return mask
}
