package main

import (
	"math"
	"time"
)

// One instanced quad per shape. Distances are in drawable pixels, so even
// subpixel drifts get a smooth one-pixel edge at any display scale.
const pondVertex = `#version 330 core
layout(location=0) in vec4 shape;
layout(location=1) in vec2 axis;
layout(location=2) in uint tint;
uniform vec2 screen;
out vec2 uv;
flat out vec2 params;
flat out vec4 ink;
void main(){
 vec2 d=(vec2(gl_VertexID & 1,gl_VertexID >> 1)*2.-1.)*(shape.z+2.);
 gl_Position=vec4((shape.xy+d)/screen*vec2(2,-2)+vec2(-1,1),0,1);
 uv=vec2(dot(d,axis),dot(d,vec2(-axis.y,axis.x)));
 params=shape.zw;
 ink=vec4((tint>>16u)&255u,(tint>>8u)&255u,tint&255u,255u-(tint>>24u))/255.;
}`

const pondFragment = `#version 330 core
in vec2 uv;
flat in vec2 params;
flat in vec4 ink;
out vec4 color;
void main(){
 float r=params.x, kind=params.y;
 float d=length(uv)-r;
 if(kind==-1.) d=max(d,uv.x*.44-abs(uv.y)*.9); // pad with a wedge cut out
 if(kind==-2.) d=length(vec2(uv.x,abs(uv.y)+.85*r))-1.31244*r; // petal
 if(kind==-4.) d=length(vec2(max(0.,abs(uv.x)-.69*r),uv.y))-(.26*r+.085*uv.x); // wing
 if(kind==-5.) d=length(vec2(max(0.,abs(uv.x)-.92*r),uv.y))-.08*r; // tail
 if(kind>0.) d=abs(d)-kind*.5; // ripple stroke
 color=vec4(ink.rgb,ink.a*clamp(.5-d,0.,1.));
 if(kind==-3.) color.a*=pow(max(0.,-d/r),2.); // firefly halo
}`

// Keep in sync with pondAttributes in native.go.
type pondShape struct {
	x, y, radius, kind float32
	cos, sin           float32
	color              ink
}

const (
	pondDisk  = 0
	pondPad   = -1
	pondPetal = -2
	pondGlow  = -3
	pondWing  = -4
	pondTail  = -5
)

type pond struct {
	shapes       []pondShape
	scale        float64
	next, until  time.Time
	elapsed      time.Duration
	mouse        pondPointer
	upper, lower pondBank
	corner       [3]pondOffset
	dragon       dragonFlight
	flies        [5]pondFlight
}

const (
	pondStep  = time.Second / 60
	pondIdle  = 15 * time.Second
	pondSpeed = 0.6
)

// Animate only while the launcher is in use. Pause the clock as well as
// the redraws, so focus changes and slow frames don't make the water jump.
func (p *pond) advance(now time.Time, active bool) bool {
	if !active {
		p.next, p.until = time.Time{}, time.Time{}
		return false
	}
	// Start the idle interval on the first active frame, including after
	// a long pause. Keep an expired deadline until there is new activity.
	if p.until.IsZero() {
		p.until = now.Add(pondIdle)
	}
	if !now.Before(p.until) {
		p.next = time.Time{}
		return false
	}
	if p.next.IsZero() {
		p.next = now.Add(pondStep)
		return false
	}
	if now.Before(p.next) {
		return false
	}
	// Advance from the deadline. SDL waits in whole milliseconds and the
	// swap can block on vsync. Skip missed frames instead of accumulating
	// those delays or issuing a burst of catch-up renders.
	steps := 1 + now.Sub(p.next)/pondStep
	p.next = p.next.Add(steps * pondStep)
	delta := min(steps*pondStep, 100*time.Millisecond)
	p.elapsed += delta
	p.mouse.dt = delta.Seconds()
	p.dragon.settling = p.until.Sub(now) < 4*time.Second
	return true
}

func (p *pond) add(x, y, r, kind, angle float64, c ink) {
	if r <= 0 {
		return
	}
	sn, cs := math.Sincos(angle)
	p.shapes = append(p.shapes, pondShape{float32(x * p.scale), float32(y * p.scale), float32(r * p.scale), float32(kind), float32(cs), float32(sn), c})
}

func (p *pond) flower(d *pondOffset, x, y, r, angle float64, bloom [3]ink) {
	// Move the whole bloom from its center so the petals stay together.
	x, y = d.drift(&p.mouse, x, y-r, r)
	y += r
	// Five petals fan out from a common stem.
	for _, i := range [...]int{-2, 2, -1, 1, 0} {
		a := angle + float64(i)*.56
		sn, cs := math.Sincos(a)
		length := r * (1 - .09*float64(abs(i)))
		p.add(x+cs*length, y+sn*length, length, pondPetal, a, bloom[abs(i)])
	}
}

// A bank is anchored to the edge of the window, with the opposite bank
// reflected through the center. Individual pads and blooms share the current.
func (p *pond) bank(bank *pondBank, x, y, s, t float64, leaf [4]ink, bloom [3]ink) {
	if s == 0 {
		return
	}
	turn := 0.
	if s < 0 {
		turn = math.Pi
	}
	for i, pad := range [...]struct {
		x, y, r, angle float64
		tone           int
	}{
		{7, 74, 77, 2.7, 0}, {154, 12, 72, -.7, 1}, {282, -26, 90, .15, 0},
		{228, 15, 58, 1.26, 2}, {54, 25, 89, .65, 3}, {334, 16, 32, -.54, 1},
		{387, 8, 24, 1.1, 2}, {432, 20, 8, 2, 3}, {22, 164, 10, -.3, 2},
	} {
		f := float64(i) * 2.4
		dx := pad.x + 5*math.Sin(t*.32+f)
		dy := pad.y + 4*math.Cos(t*.41+f)
		r := math.Abs(s) * pad.r
		px, py := bank.pads[i].drift(&p.mouse, x+s*dx, y+s*dy, r)
		p.add(px, py, r, pondPad, pad.angle+turn+.085*math.Sin(t*.29+f), leaf[pad.tone])
	}
	for i, pt := range [...][2]float64{{65, 139}, {83, 130}, {55, 150}, {312, 73}, {327, 71}, {419, 9}, {446, 30}} {
		j := float64(i)
		r := math.Abs(s) * float64(3+i%3)
		px, py := bank.dots[i].drift(&p.mouse, x+s*(pt[0]+4*math.Sin(.4*t+j)), y+s*(pt[1]+3*math.Cos(.48*t+j)), r)
		p.add(px, py, r, pondDisk, 0, leaf[1+i%3])
	}
	// Keep the flowers upright even on the opposite bank.
	p.flower(&bank.flower, x+s*(167+6*math.Sin(t*.32)), y+s*(77+4*math.Cos(t*.41))+math.Abs(s)*32, math.Abs(s)*34, -math.Pi/2+.1*math.Sin(t*.48), bloom)
}

func (p *pond) ripples(x, y, inner, outer, t float64, c ink) {
	for i := 0; i < 3; i++ {
		u := math.Mod(t/9+float64(i)/3, 1)
		r := inner + u*(outer-inner)
		alpha := math.Min(1, u*7) * (1 - u)
		p.add(x, y, r, max(1, min(3, p.scale*.9)), 0, c.opacity(uint8(192*alpha)))
	}
}

// Each wing swings around its root rather than scaling the whole insect.
func (p *pond) dragonfly(w, air, s, t float64, body, wings ink) {
	s = min(s, air/112)
	x, y, angle := p.dragon.glide(&p.mouse, w, air, s, t)
	sn, cs := math.Sincos(angle)
	p.add(x-15*s*cs, y-15*s*sn, 16*s, pondTail, angle, body)
	// All four wings share the same stroke, mirrored across the body.
	flutter := .5 + .5*math.Sin(2*math.Pi*1.25*t)
	for _, pair := range [...]float64{-1, 1} {
		r := s * (14 - pair - 1.6*flutter)
		for _, side := range [...]float64{-1, 1} {
			a := angle + side*(1.59+pair*.36+.14*flutter)
			dy, dx := math.Sincos(a)
			p.add(x+dx*(r+4*s), y+dy*(r+4*s), r, pondWing, a, wings)
		}
	}
	p.add(x, y, 3.8*s, pondDisk, 0, body)
	p.add(x+8*s*cs, y+8*s*sn, 3.1*s, pondDisk, 0, body)
}

func (p *pond) firefly(id int, lane flightLane, x, y, s, t float64, halo, core ink) {
	if s <= 0 {
		return
	}
	x += s * (32*math.Sin(t*.36) + 11*math.Cos(t*1.1))
	y += s * (22*math.Sin(.63*t) + 7*math.Sin(1.38*t))
	x, y = p.flies[id].evade(&p.mouse, lane, x, y, 8*s)
	glow := .5 + .5*math.Sin(t*1.73)
	p.add(x, y, (12+9*glow)*s, pondGlow, 0, halo.opacity(uint8(65+125*glow)))
	p.add(x, y, (1.6+1.15*glow)*s, pondDisk, 0, core.opacity(uint8(145+110*glow)))
}

func (p *palette) lightBackground() bool {
	return 299*(p.bg>>16&255)+587*(p.bg>>8&255)+114*(p.bg&255) > 160000
}

func (p *pond) scene(a *app, l welcomeLayout) ink {
	p.shapes = p.shapes[:0]
	p.scale = float64(a.scale)
	if p.mouse.dt > 0 {
		p.mouse.sample(a)
	}
	w, h := float64(a.w), float64(a.h)
	x, y := l.duckCenter()
	t := p.elapsed.Seconds() * pondSpeed
	s := min(w/860, h/620)

	// Shade the pads from the editor background to the theme's primary accent.
	leaf := [4]ink{a.bg.mix(a.blue, 72), a.bg.mix(a.blue, 130), a.bg.mix(a.blue, 192), a.blue}
	highlight := a.fg
	wings := a.teal.mix(a.fg, 196)
	halo, core := a.gitChanged, a.gitChanged.mix(a.fg, 92)
	if a.lightBackground() {
		highlight = a.bg
		wings = a.teal.mix(a.bg, 100)
		halo, core = a.match, a.match.mix(a.gold, 155)
	}
	bloom := [3]ink{a.red.mix(highlight, 154), a.red.mix(highlight, 83), a.red}

	// Leave room for Recent, including long project histories. The dragonfly
	// can briefly bank past this boundary behind the foreground controls.
	air := min(h*.31, float64(y-40))
	depth := float64(a.h - l.remote.y - l.remote.h - 8)
	right := depth
	left := 0.
	top := min(s, max(0, float64(y-55)/180))
	if a.frameStyle() == macFrame {
		// Leave room for native traffic lights, including the drifting edge.
		left = float64(a.titleInset()) + 76*top
	}
	limit := float64(x - 7)
	if l.list.w > 0 {
		air = min(air, float64(l.divider.y))
		right = min(right, float64(a.h-l.list.y-l.list.h-3))
		limit = min(limit, float64(l.divider.x-x-9))
		if air < 107*top {
			top = min(top, (float64(l.divider.x)-left-8)/455)
		}
	}
	inner := 61.
	if l.compact {
		inner = 39
	}
	p.ripples(float64(x), float64(y), inner, min(limit, inner+110*s), t, a.teal)
	p.bank(&p.upper, left, 0, max(0, top), t, leaf, bloom)
	// Let the lower bank dip below the edge as the list grows. Move the
	// second bloom to the free space under the buttons on crowded screens.
	bottom := min(s, max(0, depth/163))
	if bottom > 0 {
		p.bank(&p.lower, w, h+max(0, 163*bottom-right), -bottom, t+4, leaf, bloom)
		px, py := p.corner[0].drift(&p.mouse, 23*bottom, h-22*bottom, 62*bottom)
		p.add(px, py, 62*bottom, pondPad, -.6+.1*math.Sin(.35*t), leaf[2])
		px, py = p.corner[1].drift(&p.mouse, (84+4*math.Cos(.4*t))*bottom, h+23*bottom, 65*bottom)
		p.add(px, py, 65*bottom, pondPad, 2, leaf[1])
		if right < 100*bottom {
			p.flower(&p.corner[2], (79+5*math.Cos(.28*t))*bottom, h-(33+4*math.Sin(.37*t))*bottom, 29*bottom, -1.7+.13*math.Sin(.3*t), bloom)
		}
	}
	p.dragonfly(w, air, s, t, a.teal, wings)
	p.firefly(0, flightLane{w * .22, 0, w * .8, air}, .42*w, .66*air, min(s, air/130), t, halo, core)
	p.firefly(1, flightLane{0, float64(a.barHeight()), w, air}, .85*w, .58*air, min(s, (air-76)/105), t+7, halo, core)
	below := flightLane{0, h - right, w, h}
	p.firefly(2, below, .14*w, h-.64*depth, bottom, t+3, halo, core)
	p.firefly(3, below, .35*w, h-.32*depth, bottom, t+15, halo, core)
	p.firefly(4, below, .69*w, h-.57*right, min(s, right/140), t+11, halo, core)
	// Redrawing the controls between ticks must not advance any motion.
	p.mouse.dt = 0
	return a.bg
}
