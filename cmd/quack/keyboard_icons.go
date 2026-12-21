package main

import (
	"image"

	"golang.org/x/image/vector"
)

var keyboardModeIcons = map[string]symbol{
	regularMode: iconRegular,
	vimMode:     iconVim,
	emacsMode:   iconEmacs,
}

// The monochrome regular.svg, vim.svg and emacs.svg paths use a 24×24
// viewBox. Wind cutouts opposite their outlines for vector's nonzero fill.
func keyboardMask(id symbol, size int) *image.Alpha {
	// Keep a transparent pixel around the tips of the Vim diamond.
	r := vector.NewRasterizer(size+2, size+2)
	p := func(v float32) float32 { return 1 + v*float32(size)/24 }
	move := func(x, y float32) { r.MoveTo(p(x), p(y)) }
	line := func(x, y float32) { r.LineTo(p(x), p(y)) }
	curve := func(x1, y1, x2, y2, x, y float32) {
		r.CubeTo(p(x1), p(y1), p(x2), p(y2), p(x), p(y))
	}
	const k = 0.55228475 // cubic control point offset for a quarter circle
	switch id {
	case iconRegular:
		move(4, 4)
		line(20, 4)
		curve(20+3*k, 4, 23, 7-3*k, 23, 7)
		line(23, 17)
		curve(23, 17+3*k, 20+3*k, 20, 20, 20)
		line(4, 20)
		curve(4-3*k, 20, 1, 17+3*k, 1, 17)
		line(1, 7)
		curve(1, 7-3*k, 4-3*k, 4, 4, 4)
		r.ClosePath()

		key := func(x, y, w, radius float32) {
			right, bottom := x+w, y+2.5
			move(x+radius, y)
			r.QuadTo(p(x), p(y), p(x), p(y+radius))
			line(x, bottom-radius)
			r.QuadTo(p(x), p(bottom), p(x+radius), p(bottom))
			line(right-radius, bottom)
			r.QuadTo(p(right), p(bottom), p(right), p(bottom-radius))
			line(right, y+radius)
			r.QuadTo(p(right), p(y), p(right-radius), p(y))
			r.ClosePath()
		}
		for col := 0; col < 5; col++ {
			x := 3.25 + float32(col)*3.75
			key(x, 6.75, 2.5, .5)
			key(x, 10.75, 2.5, .5)
		}
		key(6, 14.75, 12, .75)
	case iconVim:
		move(11.25, .95)
		curve(11.664, .535, 12.336, .535, 12.75, .95)
		line(17, 5.2)
		line(21, 5.2)
		curve(21+.8*k, 5.2, 21.8, 6-.8*k, 21.8, 6)
		line(21.8, 8.75)
		curve(21.8, 8.75+.8*k, 21+.8*k, 9.55, 21, 9.55)
		line(23.05, 11.25)
		curve(23.465, 11.664, 23.465, 12.336, 23.05, 12.75)
		line(12.75, 23.05)
		curve(12.336, 23.465, 11.664, 23.465, 11.25, 23.05)
		line(7.85, 19.65)
		line(6.2, 19.65)
		curve(6.2-.8*k, 19.65, 5.4, 18.85+.8*k, 5.4, 18.85)
		line(5.4, 17.2)
		line(.95, 12.75)
		curve(.535, 12.336, .535, 11.664, .95, 11.25)
		line(3, 9.55)
		curve(3-.8*k, 9.55, 2.2, 8.75+.8*k, 2.2, 8.75)
		line(2.2, 6)
		curve(2.2, 6-.8*k, 3-.8*k, 5.2, 3, 5.2)
		line(7, 5.2)
		r.ClosePath()

		move(3.5, 6.45)
		line(3.5, 8.4)
		line(6.65, 8.4)
		line(6.65, 18.4)
		line(9.25, 18.4)
		line(19.15, 8.4)
		line(20.5, 8.4)
		line(20.5, 6.45)
		line(13.45, 6.45)
		line(13.45, 8.4)
		line(15.2, 8.4)
		line(9.55, 14.2)
		line(9.55, 8.4)
		line(11, 8.4)
		line(11, 6.45)
		r.ClosePath()
	case iconEmacs:
		const d = 10.25 * k
		move(22.25, 12)
		curve(22.25, 12-d, 12+d, 1.75, 12, 1.75)
		curve(12-d, 1.75, 1.75, 12-d, 1.75, 12)
		curve(1.75, 12+d, 12-d, 22.25, 12, 22.25)
		curve(12+d, 22.25, 22.25, 12+d, 22.25, 12)
		r.ClosePath()

		move(13.95, 4.95)
		curve(16.48, 4, 18.3, 4.95, 18.3, 6.39)
		curve(18.3, 10.02, 10.21, 5.85, 10.21, 8.04)
		curve(10.21, 9.04, 12.36, 10.89, 15.24, 12.73)
		curve(11.56, 12.49, 7.97, 12.78, 7.97, 14.2)
		curve(7.97, 15.58, 12.21, 17.11, 15.69, 17.11)
		curve(16.88, 17.11, 17.23, 16.74, 17.06, 15.77)
		curve(19.04, 16.79, 18.42, 19.09, 15.85, 19.09)
		curve(10.99, 19.09, 4.52, 16.56, 4.52, 13.98)
		curve(4.52, 11.83, 7.84, 10.94, 11.55, 11.54)
		curve(8.63, 9.91, 6.22, 7.94, 6.22, 6.57)
		curve(6.22, 3.76, 15.93, 7.59, 15.93, 6.12)
		curve(15.93, 5.67, 14.98, 5.27, 13.95, 5.05)
		r.ClosePath()
	}
	mask := image.NewAlpha(r.Bounds())
	r.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return mask
}
