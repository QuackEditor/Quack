package main

import (
	"fmt"
	"math"
	"time"
)

// Match Ombrine's overlay timing. The helper reports the last scroller
// in frame pixels and its visible fractions before presenting the frame.
const (
	webScrollHold = 700 * time.Millisecond
	webScrollFade = 300 * time.Millisecond
)

type webIndicator struct {
	rect                 box
	vertical, horizontal [2]float64
	fade                 time.Time
	alpha                float32
}

func (s *webIndicator) read(data string, now time.Time) {
	var next webIndicator
	r, v, h := &next.rect, &next.vertical, &next.horizontal
	if _, err := fmt.Sscan(data, &r.x, &r.y, &r.w, &r.h, &v[0], &v[1], &h[0], &h[1]); err != nil || r.w <= 0 || r.h <= 0 {
		return
	}
	next.fade, next.alpha = now.Add(webScrollHold), 1
	*s = next
}

func (v *webViews) advanceIndicators(now time.Time) {
	v.fadeAt, v.fading = time.Time{}, false
	for _, p := range v.panes {
		if p == nil || p.indicator.fade.IsZero() {
			continue
		}
		s := &p.indicator
		if now.Before(s.fade) {
			if v.fadeAt.IsZero() || s.fade.Before(v.fadeAt) {
				v.fadeAt = s.fade
			}
			continue
		}
		v.repaint = true
		if elapsed := now.Sub(s.fade); elapsed < webScrollFade {
			v.fading = true
			s.alpha = 1 - float32(elapsed)/float32(webScrollFade)
		} else {
			*s = webIndicator{}
		}
	}
}

// Coordinates are relative to the pane. Preserve the endpoints when
// imposing a minimum length, including on downsampled large viewports.
func (p *webPane) thumb(axis, thickness int) [4]float32 {
	s := p.indicator
	if s.alpha == 0 || p.texW != p.viewport.w || p.texH != p.viewport.h {
		return [4]float32{}
	}
	r := s.rect
	start, length, edge, limit, cross, view, across, f := r.y, r.h, r.x+r.w, p.pixels.h, p.pixels.w, p.texH, p.texW, s.vertical
	if axis == 1 {
		start, length, edge, limit, cross, view, across, f = r.x, r.w, r.y+r.h, p.pixels.w, p.pixels.h, p.texW, p.texH, s.horizontal
	}
	if !(f[0] >= 0 && f[0] < f[1] && f[1] <= 1) || view <= 0 || across <= 0 {
		return [4]float32{}
	}
	inset := thickness / 2
	side := edge*cross/across - inset - thickness
	if side < 0 || side+thickness > cross {
		return [4]float32{}
	}
	track := length*limit/view - 2*inset
	if track < thickness {
		return [4]float32{}
	}
	span := f[1] - f[0]
	size := min(track, max(6*thickness, int(math.Round(float64(track)*span))))
	pos := start*limit/view + inset
	if span < 1 {
		pos += int(math.Round(float64(track-size) * f[0] / (1 - span)))
	}
	end := min(limit, pos+size)
	pos = max(0, pos)
	if end-pos < thickness {
		return [4]float32{}
	}
	return [4]float32{float32(side), float32(pos), float32(end - pos), s.alpha}
}
