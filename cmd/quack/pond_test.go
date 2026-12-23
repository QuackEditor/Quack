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
	idle := p.until
	if p.advance(idle, true) || p.advance(idle.Add(time.Second), true) || !p.next.IsZero() {
		t.Fatal("idle animation still running")
	}
}

func TestPondResumesAfterLongAbsence(t *testing.T) {
	now := time.Unix(42, 0)
	a := scrollApp()
	a.welcome = &welcomeScreen{}
	p := &a.welcome.pond
	p.advance(now, true)
	p.advance(now.Add(pondStep), true)
	a.welcomeEvent(event{kind: evWindow, button: windowMini})
	p.advance(now.Add(time.Second), false)
	// SDL reports a visible, focused window again without a restore event.
	back := now.Add(time.Hour)
	if p.advance(back, true) || p.elapsed != pondStep || !p.until.Equal(back.Add(pondIdle)) {
		t.Fatal("returning to welcome should start a fresh activity interval without jumping")
	}
	if !p.advance(back.Add(pondStep), true) || p.elapsed != 2*pondStep {
		t.Fatal("pond stayed frozen after returning to welcome")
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
	now := time.Now()
	p.until = now.Add(pondIdle)
	p.advance(now, true)
	if n := testing.AllocsPerRun(100, func() {
		now = now.Add(pondStep)
		a.mx, a.my = (a.mx+13)%a.w, 80
		p.advance(now, true)
		p.scene(a, a.welcomeLayout())
	}); n != 0 {
		t.Fatal("steady-state frame allocated", n)
	}
}

func TestFireflyChase(t *testing.T) {
	a := scrollApp()
	a.welcome = &welcomeScreen{projects: make([]recentProject, recentLimit)}
	a.w, a.h, a.scale, a.palette = 860, 620, 1.7, &themes[0]
	p, l := &a.welcome.pond, a.welcomeLayout()
	now := time.Now()
	p.until = now.Add(pondIdle)
	p.advance(now, true)
	p.scene(a, l)
	// Target the previous frame's center, even when the insect reaches a wall.
	var flies []int
	for i, shape := range p.shapes {
		if shape.kind == pondGlow {
			flies = append(flies, i)
		}
	}
	if len(flies) != 5 {
		t.Fatal("expected five fireflies")
	}
	for _, i := range flies {
		for frame := 0; frame < 100; frame++ {
			shape := p.shapes[i]
			a.mx, a.my = a.scale.logical(int(shape.x)), a.scale.logical(int(shape.y))
			now = now.Add(pondStep)
			p.advance(now, true)
			p.scene(a, l)
			shape = p.shapes[i]
			x, y := float64(shape.x)/1.7, float64(shape.y)/1.7
			if x < 0 || x > 860 || y < 0 || y > 620 || y > float64(l.divider.y) && y < float64(l.list.y+l.list.h) {
				t.Fatal("insect out of bounds", i, frame, x, y)
			}
			if math.Hypot(x-float64(a.mx), y-float64(a.my)) < 15 {
				t.Fatal("firefly caught", i, frame, x, y, a.mx, a.my)
			}
		}
	}
}

func TestDragonflyArcs(t *testing.T) {
	for _, size := range [][2]int{{540, 300}, {860, 620}} {
		a := scrollApp()
		a.welcome = &welcomeScreen{projects: make([]recentProject, recentLimit)}
		a.w, a.h, a.scale, a.palette = size[0], size[1], 1.7, &themes[0]
		p, l := &a.welcome.pond, a.welcomeLayout()
		a.mx, a.my = -1, -1
		p.scene(a, l)
		i := 0
		for i < len(p.shapes) && p.shapes[i].kind != pondTail {
			i++
		}
		if i == len(p.shapes) {
			t.Fatal("missing dragonfly")
		}
		// Start with two known opposite banks, then let the dragonfly
		// choose its own path through a pursuit and a pointer sweep.
		const glide, pursuit, sweep = 2 * 60, 4 * 60, 2 * 60
		p.dragon.pace, p.dragon.bank, p.dragon.remaining = 25, -.9, 2
		var cruise, chase, left, right float64
		for frame := 0; frame < glide+pursuit+sweep; frame++ {
			body := p.shapes[i+5]
			switch {
			case frame >= glide+pursuit:
				a.mx, a.my = (frame-glide-pursuit)*a.w/sweep, l.divider.y/2
			case frame >= glide:
				a.mx, a.my = a.scale.logical(int(body.x)), max(0, a.scale.logical(int(body.y)))
			case frame == glide/2:
				p.dragon.bank = .9
			}
			tail := p.shapes[i]
			p.elapsed += pondStep
			p.mouse.dt = pondStep.Seconds()
			p.scene(a, l)
			next, head := p.shapes[i+5], p.shapes[i+6]
			dx, dy := float64(next.x-body.x), float64(next.y-body.y)
			hx, hy := float64(head.x-next.x), float64(head.y-next.y)
			dist := math.Hypot(dx, dy)
			if dist == 0 || dx*hx+dy*hy < .98*dist*math.Hypot(hx, hy) {
				t.Fatal("dragonfly slid sideways or backwards", size, frame, dx, dy, hx, hy)
			}
			heading := p.shapes[i]
			dot := float64(tail.cos*heading.cos + tail.sin*heading.sin)
			if dot < .95 {
				t.Fatal("dragonfly snapped around", size, frame, dot)
			}
			if frame < glide {
				turn := math.Atan2(float64(tail.cos*heading.sin-tail.sin*heading.cos), dot)
				left += max(0, -turn)
				right += max(0, turn)
				cruise += dist
			} else if frame < glide+pursuit {
				chase += dist
			}
		}
		if left < .4 || right < .4 || chase/pursuit < 3*cruise/glide {
			t.Fatal("expected both turns and faster flight during pursuit", size, left, right, chase, cruise)
		}
	}
}

func TestDragonflyReturns(t *testing.T) {
	for _, y := range []float64{-.12, 1.12} {
		for _, x := range []float64{.3, .7} {
			now := time.Unix(42, 0)
			p := pond{until: now.Add(4 * time.Second)}
			f := &p.dragon
			f.x, f.y, f.speed = x, y, 34
			f.heading = math.Copysign(math.Pi/2, y-.5)
			p.advance(now, true)
			// Start beyond the edge flying outwards, with a pointer in
			// the way. The power-saving pause must leave the insect visible.
			for now = now.Add(pondStep); p.advance(now, true); now = now.Add(pondStep) {
				p.mouse.inside, p.mouse.x, p.mouse.y = true, x*540, 25
				p.mouse.driftGain = 1 - math.Exp(-7*p.mouse.dt)
				f.glide(&p.mouse, 540, 50, .44, p.elapsed.Seconds()*pondSpeed)
			}
			if f.y < .28 || f.y > .72 || f.x < .1 || f.x > .9 {
				t.Fatal("dragonfly did not return before idle", x, y, f.x, f.y)
			}
		}
	}
}

func TestPondFlightResponse(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.mx, a.my = 860, 620, 480, 85
	m := pondPointer{dt: pondStep.Seconds()}
	lane := flightLane{189, 0, 688, 180}
	var f pondFlight
	step := func() (float64, float64) {
		m.sample(a)
		return f.evade(&m, lane, 545, 85, 34)
	}
	x, y := step()
	if x <= 545 || x > 555 {
		t.Fatal("expected acceleration before contact", x)
	}
	// A stationary cursor near an edge should not cause a back-and-forth turn.
	for i := 0; i < 180; i++ {
		x, y = step()
	}
	if nextX, nextY := step(); math.Hypot(nextX-x, nextY-y) > .1 {
		t.Fatal("unsteady escape", x, y, nextX, nextY)
	}
	a.mx, a.my = -1, -1
	for i := 0; i < 240; i++ {
		x, y = step()
	}
	if math.Hypot(x-545, y-85) > .1 {
		t.Fatal("did not return to normal flight", x, y)
	}
}

func TestPondPointerDrift(t *testing.T) {
	a := scrollApp()
	a.welcome = &welcomeScreen{}
	a.w, a.h, a.scale, a.palette = 860, 620, 1, &themes[0]
	p, l := &a.welcome.pond, a.welcomeLayout()
	a.mx, a.my = 135, 56
	for frame := 0; frame < 30; frame++ {
		p.mouse.dt = pondStep.Seconds()
		p.scene(a, l)
	}
	for _, d := range []pondOffset{p.upper.pads[1], p.upper.flower} {
		if shift := math.Hypot(d.x, d.y); shift < 1 || shift > 5 {
			t.Fatal("expected a gentle local nudge", d)
		}
	}
	if p.lower != (pondBank{}) {
		t.Fatal("pointer moved the opposite bank")
	}
	before := p.upper
	p.scene(a, l)
	if p.upper != before {
		t.Fatal("repaint advanced the drift without an animation tick")
	}
	a.welcomeEvent(event{kind: evWindow, button: mouseLeave})
	for frame := 0; frame < 60; frame++ {
		p.mouse.dt = pondStep.Seconds()
		p.scene(a, l)
	}
	if d := p.upper.flower; math.Hypot(d.x, d.y) > .01 {
		t.Fatal("flower didn't settle after pointer left", d)
	}
}

func TestWelcomeDuckShadow(t *testing.T) {
	if !themeFor("Daylight").lightBackground() || themeFor("Monokai").lightBackground() {
		t.Fatal("only light backgrounds need a shadow")
	}
	for _, id := range []symbol{iconStartShadow, iconWelcomeShadow} {
		mask := (&painter{scale: 1.7}).iconMask(id)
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
