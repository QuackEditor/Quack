package main

import (
	"math"
	"os"
	"strconv"
)

func desktopScale(driver string) float64 {
	if scale := envScale("QE_SCALE"); scale > 0 {
		return scale
	}
	if scale := envScale("QC_SCALE"); scale > 0 {
		return scale
	}
	if driver == "x11" {
		if dpi := xftDPI(); dpi >= 72 && dpi <= 384 {
			return dpi / 96
		}
		if scale := envScale("GDK_SCALE"); scale > 0 {
			return scale
		}
	}
	// Compositors with logical window coordinates expose scaling via
	// SDL_GL_GetDrawableSize. Don't apply the same scale a second time.
	return 1
}
func envScale(key string) float64 {
	v, _ := strconv.ParseFloat(os.Getenv(key), 64)
	if v >= 0.75 && v <= 4 {
		return v
	}
	return 0
}

type scale float64

func (s scale) px(n int) int      { return int(math.Round(float64(n) * float64(s))) }
func (s scale) logical(n int) int { return int(math.Round(float64(n) / float64(s))) }
func (s scale) rect(b box) box {
	x, y := s.px(b.x), s.px(b.y)
	return box{x, y, s.px(b.x+b.w) - x, s.px(b.y+b.h) - y}
}
