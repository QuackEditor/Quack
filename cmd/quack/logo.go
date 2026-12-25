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

// Use the color glyph path for the gradients. A 1024-byte atlas row
// holds 256 RGBA pixels, so split high-DPI artwork into vertical strips.
func (p *painter) logo(id logoKind, x, y int) {
	if p.lightBackground() {
		drop := logoDrop[id]
		p.icon(iconDuckShadow+symbol(id), x+drop, y+drop, p.teal.mix(p.fg, 140))
	}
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
