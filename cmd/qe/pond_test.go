package main

import (
	"math"
	"testing"
	"time"
	"unsafe"
)

func TestPondClock(t *testing.T) {
	now := time.Unix(42, 0)
	p := pond{until: now.Add(pondIdle)}
	if p.advance(now, true) || p.advance(now.Add(pondStep-1), true) || !p.advance(now.Add(pondStep), true) {
		t.Fatal("unexpected frame cadence")
	}
	if p.advance(now.Add(time.Second), false) || !p.next.IsZero() {
		t.Fatal("inactive pond scheduled a redraw")
	}
	if p.advance(now.Add(time.Second*2), true) || p.elapsed != pondStep {
		t.Fatal("animation jumped on resume")
	}
	p.hidden = true
	if p.advance(now.Add(time.Second*3), true) || !p.next.IsZero() {
		t.Fatal("hidden pond still running")
	}
	p.hidden = false
	p.advance(now.Add(time.Second*4), true)
	if p.advance(p.until, true) || !p.next.IsZero() {
		t.Fatal("idle animation still running")
	}
}

func TestPondScene(t *testing.T) {
	if unsafe.Sizeof(pondShape{}) != 28 {
		t.Fatal("instance size disagrees with OpenGL attributes")
	}
	a := scrollApp()
	a.welcome = &welcomeScreen{}
	p := &a.welcome.pond
	for _, size := range [][2]int{{540, 300}, {860, 620}, {1190, 790}} {
		a.w, a.h, a.scale = size[0], size[1], 1.7
		for _, count := range []int{0, 2, recentLimit} {
			a.welcome.projects = make([]recentProject, count)
			l := a.welcomeLayout()
			_, y := l.duckCenter()
			for i := range themes {
				a.palette = &themes[i]
				for tick := 0; tick < 60; tick++ {
					p.elapsed = time.Duration(tick) * time.Second
					if water := p.scene(a, l); water != a.bg {
						t.Fatalf("%s water = #%06x, want #%06x", a.palette.name, water, a.bg)
					}
					wings, rings := 0, 0
					var upper, lower bool

					for _, shape := range p.shapes {
						if !(shape.radius > 0) || math.IsNaN(float64(shape.x+shape.y)) {
							t.Fatal("invalid pond geometry", size, count, shape)
						}
						switch {
						case shape.kind == pondPetal:
							upper = upper || shape.y < float32(a.px(y))
							lower = lower || shape.y > float32(a.px(l.remote.y+l.remote.h))
						case shape.kind == pondWing:
							wings++
							if count > 0 && shape.y+shape.radius > float32(float64(l.divider.y)*1.7) {
								t.Fatal("dragonfly crossed into Recent", size, count, shape)
							}
						case shape.kind > 0:
							rings++
						}
					}
					if !upper || !lower || wings != 4 || rings != 3 {
						t.Fatal("missing scene details", size, count, a.palette.name, wings, rings)
					}
				}
			}
		}
	}
}

func TestPondUsesOnlyThemeColors(t *testing.T) {
	a := scrollApp()
	a.welcome = &welcomeScreen{}
	a.w, a.h, a.scale = 860, 620, 1
	p := &a.welcome.pond
	// Blending a single-color palette must reproduce that exact color,
	// including on the light-background path. Allow animated opacity.
	for _, c := range []ink{0x203040, 0xf0e0d0} {
		a.palette = &palette{bg: c, fg: c, blue: c, teal: c, red: c, gold: c, gitChanged: c, match: c}
		p.scene(a, a.welcomeLayout())
		for _, shape := range p.shapes {
			if got := shape.color & 0xffffff; got != c {
				t.Fatalf("shape %v used #%06x outside palette #%06x", shape.kind, got, c)
			}
		}
	}
}

func TestPondFrameAllocations(t *testing.T) {
	a := scrollApp()
	a.welcome = &welcomeScreen{projects: make([]recentProject, recentLimit)}
	a.w, a.h, a.scale, a.palette = 860, 620, 1.7, &themes[0]
	p := &a.welcome.pond
	if n := testing.AllocsPerRun(100, func() {
		p.elapsed += pondStep
		p.scene(a, a.welcomeLayout())
	}); n != 0 {
		t.Fatal("steady-state frame allocated", n)
	}
}

func TestWelcomeDuckShadow(t *testing.T) {
	if !themeFor("Daylight").lightBackground() || themeFor("Monokai").lightBackground() {
		t.Fatal("only light backgrounds need a shadow")
	}
	for _, id := range []symbol{iconStartShadow, iconWelcomeShadow} {
		mask := iconMask(id, 1.7)
		size := mask.Rect.Dx()
		for _, pt := range [][2]int{{25, 20}, {37, 40}, {10, 30}} {
			if mask.AlphaAt(pt[0]*size/64, pt[1]*size/64).A != 255 {
				t.Fatal("shadow missing from eye, wing or beak", id, pt)
			}
		}
		if mask.AlphaAt(size/8, size/4).A != 0 {
			t.Fatal("shadow extends beyond silhouette")
		}
	}
}

func TestPondFramePacing(t *testing.T) {
	// Model SDL waking on whole milliseconds and a swap that consumes
	// part of each frame. Rounding must not compound across frames.
	start := time.Unix(60, 0)
	p := pond{until: start.Add(pondIdle)}
	now := start
	p.advance(now, true)
	for i := 0; i < 600; i++ {
		now = now.Add(4 * time.Millisecond)
		wait := p.next.Sub(now)
		now = now.Add((wait + time.Millisecond - 1) / time.Millisecond * time.Millisecond)
		if !p.advance(now, true) {
			t.Fatal("missed frame", i)
		}
	}
	if now.Sub(start) != 10*time.Second {
		t.Fatal("60 Hz clock drifted", now.Sub(start))
	}
	now = now.Add(time.Second)
	if !p.advance(now, true) || p.advance(now, true) || !now.Before(p.next) {
		t.Fatal("expected a single redraw after a stall")
	}
}

func TestDragonflyWingStroke(t *testing.T) {
	p := pond{scale: 1}
	// The angle between the two wings on each side must stay constant
	// through a full stroke, even as the insect turns in flight.
	for frame := 0; frame < 100; frame++ {
		p.shapes = p.shapes[:0]
		p.dragonfly(860, 180, 1, float64(frame)*pondStep.Seconds()*pondSpeed, 0, 0)
		var wings []pondShape
		for _, shape := range p.shapes {
			if shape.kind == pondWing {
				wings = append(wings, shape)
			}
		}
		if len(wings) != 4 {
			t.Fatal("missing wings")
		}
		for i := 0; i < 2; i++ {
			front, back := wings[i], wings[i+2]
			dot := float64(front.cos*back.cos + front.sin*back.sin)
			if math.Abs(dot-math.Cos(.72)) > 1e-5 {
				t.Fatal("wing pairs out of phase", frame)
			}
		}
	}
}
