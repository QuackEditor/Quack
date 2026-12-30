package main

import (
	"math"
	"os"
	"strconv"
)

func desktopScale(driver string, contentScale float64) (factor scale, followMonitor bool) {
	if v := scaleOverride(); v > 0 {
		return scale(v), false
	}
	// DPI-aware Windows reports both window and drawable sizes in pixels.
	if driver == "windows" {
		if contentScale <= 0 {
			contentScale = 1
		}
		return scale(contentScale), true
	}
	if driver == "x11" {
		if dpi := xftDPI(); dpi >= 72 && dpi <= 384 {
			return scale(dpi / 96), false
		}
		if v := envScale("GDK_SCALE"); v > 0 {
			return scale(v), false
		}
	}
	// Compositors with logical window coordinates expose scaling via
	// SDL_GetWindowSizeInPixels. Don't apply the same scale a second time.
	return 1, false
}

// The Scale setting replaces the desktop's scale. An override in the
// environment still wins for that launch.
func windowScale(driver string, contentScale float64, percent int, area box) (factor scale, followMonitor bool) {
	if percent > 0 && scaleOverride() == 0 {
		return (scale(percent) / 100).fit(area), false
	}
	return desktopScale(driver, contentScale)
}

// Keep the smallest window inside the display. A scale saved on a large
// monitor could otherwise leave no room for the controls that change it.
func (s scale) fit(area box) scale {
	if area.w <= 0 || area.h <= 0 {
		return s
	}
	return min(s, max(minScale/100.0, scale(min(area.w*100/540, area.h*100/300))/100))
}

func scaleOverride() float64 {
	for _, key := range []string{"QUACK_SCALE", "QE_SCALE", "QC_SCALE"} {
		if v := envScale(key); v > 0 {
			return v
		}
	}
	return 0
}

const minScale, maxScale, scaleStep = 75, 400, 25

// The desktop's own scale is one of the steps. It returns 0, which keeps
// following the desktop.
func stepScale(percent, auto int, up bool) int {
	if percent == 0 {
		percent = auto
	}
	next := (percent - 1) / scaleStep * scaleStep
	if up {
		next = (percent/scaleStep + 1) * scaleStep
	}
	next = clamp(next, minScale, maxScale)
	if up && percent < auto && auto <= next || !up && next <= auto && auto < percent {
		return 0
	}
	return next
}

func envScale(key string) float64 {
	v, _ := strconv.ParseFloat(os.Getenv(key), 64)
	if v >= 0.75 && v <= 4 {
		return v
	}
	return 0
}

type scale float64

func (s scale) percent() int      { return int(math.Round(float64(s) * 100)) }
func (s scale) px(n int) int      { return int(math.Round(float64(n) * float64(s))) }
func (s scale) logical(n int) int { return int(math.Round(float64(n) / float64(s))) }
func (s scale) rect(b box) box {
	x, y := s.px(b.x), s.px(b.y)
	return box{x, y, s.px(b.x+b.w) - x, s.px(b.y+b.h) - y}
}

// Keep fractional layout units so repeated restores at non-integer DPI
// reproduce the exact SDL window size.
type windowGeometry struct {
	X, Y          int // SDL desktop coordinates, including negative monitor origins
	Width, Height float64
	Maximized     bool
}

func (s windowGeometry) valid() bool { return s.Width > 0 && s.Height > 0 }

// Size the welcome screen independently of the last project's saved frame.
func welcomeBounds(factor scale, area box) box {
	frame := windowGeometry{}.bounds(factor, area)
	w, h := min(frame.w, factor.px(860)), min(frame.h, factor.px(620))
	return box{frame.x + (frame.w-w)/2, frame.y + (frame.h-h)/2, w, h}
}

func (s windowGeometry) bounds(factor scale, area box) box {
	if area.w <= 0 || area.h <= 0 {
		return box{0, 0, factor.px(1190), factor.px(790)}
	}
	if !s.valid() {
		w, h := min(factor.px(1190), area.w*92/100), min(factor.px(790), area.h*90/100)
		return box{area.x + (area.w-w)/2, area.y + (area.h-h)/2, w, h}
	}
	dimension := func(n float64, minimum, available int) int {
		scaled := math.Round(n * float64(factor))
		return int(min(float64(available), max(scaled, float64(factor.px(minimum)))))
	}
	w, h := dimension(s.Width, 540, area.w), dimension(s.Height, 300, area.h)
	return box{clamp(s.X, area.x, area.x+area.w-w), clamp(s.Y, area.y, area.y+area.h-h), w, h}
}
