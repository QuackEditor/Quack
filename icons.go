package main

import (
	"image"
	"math"
)

type symbol int

const (
	iconSearch symbol = iota
	iconQuickOpen
	iconRight
	iconDown
	iconUp
	iconFile
	iconDot
	iconClose
	iconMinimize
	iconMaximize
	iconRestore
	iconGear
	iconBack
	iconCheck
	iconPlus
	iconMinus
	iconDeletion
	iconBranch
	iconDuck
	iconBeak
	iconWelcomeDuck
	iconWelcomeBeak
	iconCount
)

func (p *painter) icon(id symbol, x, y int, c ink) {
	b := p.icons[id]
	if b.w == 0 {
		b = p.cacheMask(iconMask(id, p.scale))
		p.icons[id] = b
	}
	p.emit(p.drawX(x)-b.w/2, p.drawY(y)-b.h/2, b.w, b.h, b.x, b.y, c)
}

// Rasterize once at device resolution. A one-pixel coverage ramp along
// each stroke keeps diagonals and circular edges smooth at fractional DPI.
func iconMask(id symbol, dpi scale) *image.Alpha {
	switch id {
	case iconDuck, iconBeak:
		return duckMask(id, dpi.px(34), dpi.px(1))
	case iconWelcomeDuck:
		return duckMask(iconDuck, dpi.px(72), 0)
	case iconWelcomeBeak:
		return duckMask(iconBeak, dpi.px(72), 0)
	}
	size := 2 * dpi.px(10)
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	s := float64(dpi)
	pen := 1.45 * s
	center := float64(size / 2)
	if id == iconFile || id == iconMaximize || id == iconMinimize || id == iconRestore {
		// Align the edges of straight strokes to whole device pixels.
		pen = math.Max(1, math.Round(1.15*s))
		center += math.Mod(pen, 2) / 2
	}
	coord := func(v float64) float64 { return center + math.Round(v*s) }
	cover := func(distance func(x, y float64) float64) {
		for i := range mask.Pix {
			x, y := float64(i%size)+0.5, float64(i/size)+0.5
			a := min(1.0, max(0.0, 0.5-distance(x, y)))
			mask.Pix[i] = max(mask.Pix[i], uint8(255*a+0.5))
		}
	}
	stroke := func(points ...float64) {
		for i := 2; i < len(points); i += 2 {
			x0, y0 := coord(points[i-2]), coord(points[i-1])
			dx, dy := coord(points[i])-x0, coord(points[i+1])-y0
			length2 := dx*dx + dy*dy
			cover(func(x, y float64) float64 {
				x, y = x-x0, y-y0
				t := min(1.0, max(0.0, (x*dx+y*dy)/length2))
				return math.Hypot(x-t*dx, y-t*dy) - pen/2
			})
		}
	}
	switch id {
	case iconSearch:
		c := coord(-1.5)
		cover(func(x, y float64) float64 {
			return math.Abs(math.Hypot(x-c, y-c)-5.25*s) - pen/2
		})
		stroke(2, 2, 6, 6)
	case iconQuickOpen:
		stroke(-6, -4, -2, 0, -6, 4)
		stroke(0, 4, 6, 4)
	case iconRight:
		stroke(-2, -4, 2, 0, -2, 4)
	case iconDown:
		stroke(-4, -2, 0, 2, 4, -2)
	case iconUp:
		stroke(-4, 2, 0, -2, 4, 2)
	case iconFile:
		stroke(-5, -6, 1, -6, 5, -2, 5, 6, -5, 6, -5, -6)
		stroke(1, -6, 1, -2, 5, -2)
		stroke(-2, 0.5, 2, 0.5)
		stroke(-2, 3, 1, 3)
	case iconDot:
		cover(func(x, y float64) float64 { return math.Hypot(x-center, y-center) - 3.5*s })
	case iconClose:
		stroke(-4.5, -4.5, 4.5, 4.5)
		stroke(-4.5, 4.5, 4.5, -4.5)
	case iconMinimize:
		stroke(-5, 3, 5, 3)
	case iconMaximize:
		stroke(-5, -5, 5, -5, 5, 5, -5, 5, -5, -5)
	case iconRestore:
		stroke(-6, -3, 3, -3, 3, 6, -6, 6, -6, -3)
		stroke(-3, -3, -3, -6, 6, -6, 6, 3, 3, 3)
	case iconGear:
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			r := math.Hypot(x, y)
			// Six softly rounded teeth and a small open hub.
			lobe := math.Cos(6 * math.Atan2(x, y))
			rim := (6.4 + 0.9*max(-1.0, min(1.0, 1.35*lobe))) * s
			return min(math.Abs(r-2.25*s), math.Abs(r-rim)) - 0.66*s
		})
	case iconBack:
		stroke(-6, 0, 6, 0)
		stroke(-1, -5, -6, 0, -1, 5)
	case iconCheck:
		stroke(-5, 0, -1, 4, 5, -4)
	case iconBranch:
		stroke(-4, -3, -4, 3)
		stroke(-4, 3, -2, 1, 2, 0, 4, -2, 4, -3)
		for _, point := range [][2]float64{{-4, -5}, {-4, 5}, {4, -5}} {
			x0, y0 := coord(point[0]), coord(point[1])
			cover(func(x, y float64) float64 {
				return math.Abs(math.Hypot(x-x0, y-y0)-1.9*s) - pen/2
			})
		}
	case iconPlus, iconMinus:
		stroke(-5, 0, 5, 0)
		if id == iconPlus {
			stroke(0, -5, 0, 5)
		}
	case iconDeletion:
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			return math.Max(-4*s-x, (x+2*math.Abs(y)-6*s)/math.Sqrt(5))
		})
	}
	return mask
}
