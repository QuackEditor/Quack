package main

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/vector"
)

//go:embed share/icons/hicolor/scalable/apps/qe.svg
var iconSVG string

//go:embed share/icons/hicolor/48x48/apps/qe.png
var iconPNG string

const (
	duckYellow ink = 0xffd44d
	duckOrange ink = 0xff8635
)

// SDL needs RGBA pixels and the toolbar uses alpha masks. Rasterize the
// two paths from qe.svg directly at each device resolution.
func duckMask(id symbol, size, pad int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	r := vector.NewRasterizer(size, size)
	p := func(v float32) float32 { return float32(pad) + v*float32(size-2*pad)/64 }
	shadow := id == iconStartShadow || id == iconWelcomeShadow
	if id == iconBeak || shadow {
		r.MoveTo(p(1), p(26))
		r.LineTo(p(18), p(28))
		r.LineTo(p(18), p(32))
		r.LineTo(p(6), p(35))
		r.QuadTo(p(1), p(33), p(1), p(26))
		r.ClosePath()
	}
	if id != iconBeak {
		r.MoveTo(p(11), p(22))
		r.CubeTo(p(13), p(13), p(20), p(9), p(28), p(8))
		r.LineTo(p(24), p(2))
		r.QuadTo(p(32), p(2), p(37), p(8))
		r.LineTo(p(38), p(4))
		r.CubeTo(p(51), p(8), p(59), p(20), p(58), p(33))
		r.QuadTo(p(58), p(42), p(51), p(49))
		r.LineTo(p(59), p(60))
		r.LineTo(p(43), p(60))
		r.LineTo(p(38), p(55))
		r.QuadTo(p(17), p(58), p(10), p(38))
		r.LineTo(p(22), p(34))
		r.LineTo(p(22), p(26))
		r.ClosePath()
	}
	// A solid shadow also gives the eye and wing contrast on light backgrounds.
	if id != iconBeak && !shadow {
		// Opposite winding reproduces the SVG's even-odd eye and wing.
		const k = 3.8 * 0.55228475
		r.MoveTo(p(21.2), p(20))
		r.CubeTo(p(21.2), p(20+k), p(25-k), p(23.8), p(25), p(23.8))
		r.CubeTo(p(25+k), p(23.8), p(28.8), p(20+k), p(28.8), p(20))
		r.CubeTo(p(28.8), p(20-k), p(25+k), p(16.2), p(25), p(16.2))
		r.CubeTo(p(25-k), p(16.2), p(21.2), p(20-k), p(21.2), p(20))
		r.ClosePath()
		r.MoveTo(p(29), p(36))
		r.LineTo(p(34), p(44))
		r.QuadTo(p(47), p(45), p(47), p(28))
		r.QuadTo(p(41), p(37), p(29), p(36))
		r.ClosePath()
	}
	r.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return mask
}

func appIcon(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for _, layer := range []struct {
		id   symbol
		fill ink
	}{{iconDuck, duckYellow}, {iconBeak, duckOrange}} {
		c := layer.fill
		fill := image.NewUniform(color.NRGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255})
		draw.DrawMask(img, img.Bounds(), fill, image.Point{}, duckMask(layer.id, size, 0), image.Point{}, draw.Over)
	}
	return img
}
