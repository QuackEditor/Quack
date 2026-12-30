package main

import "math"

// Interleaved position, texture coordinates, material and tint for attackDraw.
type attackVertex struct {
	x, y, u, v, material float32
	color                ink
}

const (
	solidFace = iota
	editorFace
	pieceFace
	glowFace
	tracerFace
	duckFace
	smokeFace
	brassFace
	metalFace
)

func (g *attack) face(a, b, c, d vec2, kind float32, tint ink, lo, hi vec2) {
	v0 := attackVertex{float32(a.x), float32(a.y), float32(lo.x), float32(lo.y), kind, tint}
	v1 := attackVertex{float32(b.x), float32(b.y), float32(hi.x), float32(lo.y), kind, tint}
	v2 := attackVertex{float32(c.x), float32(c.y), float32(hi.x), float32(hi.y), kind, tint}
	v3 := attackVertex{float32(d.x), float32(d.y), float32(lo.x), float32(hi.y), kind, tint}
	g.vertices = append(g.vertices, v0, v1, v2, v0, v2, v3)
}

func (g *attack) sprite(at, size vec2, angle float64, material float32, c ink) {
	ax := polar(angle, .5)
	x, y := ax.mul(size.x), ax.perp().mul(size.y)
	g.face(at.sub(x).sub(y), at.add(x).sub(y), at.add(x).add(y), at.sub(x).add(y), material, c, vec2{}, vec2{1, 1})
}

func (g *attack) glow(at vec2, r float64, c ink) {
	g.sprite(at, vec2{r * 2, r * 2}, 0, glowFace, c)
}

func (g *attack) line(a, b vec2, width float64, material float32, c ink) {
	d := b.sub(a)
	n := d.perp().mul(.5 * width / max(.001, d.length()))
	g.face(a.sub(n), b.sub(n), b.add(n), a.add(n), material, c, vec2{}, vec2{1, 1})
}

type fragment struct {
	kind                      float32
	pos, v, size, source      vec2
	angle, spin, life, ground float64
	tint                      ink
	bounces                   int
}

const maxFragments = 1800

func (g *attack) addBit(f fragment) {
	if len(g.bits) >= maxFragments {
		g.bits = g.bits[:copy(g.bits, g.bits[256:])]
	}
	f.ground = g.h - g.random(0, 6+22*float64(g.damage.lost)/float64(len(g.damage.mask)))
	g.bits = append(g.bits, f)
}

func (g *attack) shard(at, size vec2, spin float64) {
	d := at.sub(g.impact)
	dir := d.mul(1 / max(1, d.length()))
	velocity := dir.mul(g.random(110, 410)).add(vec2{g.random(-130, 130), g.random(-360, -90)})
	g.addBit(fragment{kind: pieceFace, pos: at, v: velocity, size: size, source: at, spin: g.random(-spin, spin), life: g.random(14, 26)})
}

func (g *attack) eject() {
	gun := g.weapon()
	g.addBit(fragment{kind: brassFace, pos: gun.project(38, -7, 121), v: vec2{g.random(240, 470), g.random(-630, -390)}, size: vec2{26, 9}, life: 18, spin: g.random(12, 28)})
	g.addBit(fragment{kind: smokeFace, pos: gun.muzzle(), v: vec2{g.random(-50, 30), -100}, size: vec2{47, 47}, life: .55})
}

func (g *attack) sparks(at vec2, hit bool) {
	count := 9
	if hit {
		count = 23
		for range 11 {
			w := g.random(4, 17)
			g.shard(at.add(polar(g.random(0, 6.28), g.random(5, 30))), vec2{w, w * g.random(.4, 1)}, 14)
		}
	}
	for i := range count {
		v := polar(g.random(0, 6.28), g.random(170, 990))
		c := ink(0xff9a34)
		if i%3 == 0 {
			c = 0xffeea6
		}
		if !hit {
			c = 0x9feaff
		}
		g.addBit(fragment{kind: tracerFace, pos: at, v: v, life: g.random(.14, .55), size: vec2{g.random(1.6, 4), 0}, tint: c})
	}
	for range 3 {
		w := g.random(74, 135)
		g.addBit(fragment{kind: smokeFace, pos: at, v: vec2{g.random(-100, 100), g.random(-150, -30)}, size: vec2{w, w}, life: .72, angle: g.random(-3, 3)})
	}
}

func (g *attack) moveBits(dt float64) {
	alive := g.bits[:0]
	for _, f := range g.bits {
		f.life -= dt
		if f.life <= 0 || f.pos.x < -160 || f.pos.x > g.w+160 {
			continue
		}
		if f.kind == smokeFace {
			f.size = f.size.mul(1 + dt*1.35)
		} else if f.bounces < 3 {
			f.v.y += 1520 * dt
			f.angle += f.spin * dt
			if f.pos.y >= f.ground && f.v.y > 0 {
				f.pos.y = f.ground
				f.v.x *= .63
				f.v.y *= -.36
				f.spin *= -.5
				f.bounces++
				if f.bounces == 3 {
					f.v = vec2{}
					if f.kind == brassFace || f.size.x > 75 {
						f.angle = 0
					}
				}
			}
		}
		f.pos = f.pos.add(f.v.mul(dt))
		alive = append(alive, f)
	}
	g.bits = alive
}

func (g *attack) drawBit(f fragment) {
	p := f.pos.add(g.shake)
	alpha := uint8(min(1, f.life*6) * 255)
	switch f.kind {
	case pieceFace:
		ax := polar(f.angle, .5)
		x, y := ax.mul(f.size.x), ax.perp().mul(f.size.y)
		lo, hi := f.source.sub(f.size.mul(.5)), f.source.add(f.size.mul(.5))
		lo.x, lo.y, hi.x, hi.y = lo.x/g.w, lo.y/g.h, hi.x/g.w, hi.y/g.h
		a, b, c, d := p.sub(x).sub(y), p.add(x).sub(y), p.add(x).add(y), p.sub(x).add(y)
		g.line(d, c, 3, solidFace, ink(0x03050d).opacity(alpha))
		g.face(a, b, c, d, pieceFace, ink(0xffffff).opacity(alpha), lo, hi)
		g.line(a, b, 1.3, solidFace, ink(0xbcd8ff).opacity(alpha/2))
	case tracerFace:
		g.line(p, p.sub(f.v.mul(.041)), f.size.x, tracerFace, f.tint.opacity(alpha))
		g.glow(p, 8, f.tint.opacity(alpha/2))
	case smokeFace:
		g.sprite(p, f.size, f.angle, smokeFace, ink(0xa6a6b0).opacity(uint8(f.life*88)))
	case brassFace:
		g.sprite(p, f.size, f.angle, brassFace, ink(0xffffff).opacity(alpha))
	}
}

func (g *attack) draw() {
	g.vertices = g.vertices[:0]
	// Extend the frozen image past the edges during the short recoil impulse.
	s := g.shake
	g.face(vec2{-12, -12}, vec2{g.w + 12, -12}, vec2{g.w + 12, g.h + 12}, vec2{-12, g.h + 12}, editorFace, 0xffffff,
		vec2{(-12 - s.x) / g.w, (-12 - s.y) / g.h}, vec2{1 + (12-s.x)/g.w, 1 + (12-s.y)/g.h})
	for _, f := range g.bits {
		g.drawBit(f)
	}
	if g.won {
		g.glow(g.duck, 160, ink(0xffb320).opacity(100))
		for i := range 7 {
			a := float64(i) * 2.399
			p := g.duck.add(polar(a+g.victory*.35, 80+16*math.Sin(a*4)))
			r := 4 + 3*math.Sin(a+g.victory*5)
			g.sprite(p, vec2{3, r * 3}, 0, tracerFace, 0xffdc69)
			g.sprite(p, vec2{r * 2, 3}, 0, tracerFace, 0xffdc69)
		}
		g.sprite(g.duck, vec2{121, 121}, g.duckV.x*.001+math.Sin(g.victory*3)*.06, duckFace, 0xffffff)
	}
	gun := g.weapon()
	if g.flash > 0 {
		t := g.flash / flashTime
		p, q := gun.muzzle(), g.impact.add(s)
		g.glow(q, 136, ink(0xff6623).opacity(uint8(170*t)))
		g.glow(q, 59, ink(0xffdd85).opacity(uint8(250*t)))
		d := q.sub(p)
		g.line(p.add(d.mul(1-t)), q, 8, tracerFace, ink(0xff8a30).opacity(uint8(180*t)))
		g.line(p.add(d.mul(1-t)), q, 2, tracerFace, ink(0xfff2c0).opacity(uint8(255*t)))
	}
	gun.draw(g)
	if g.flash > 0 {
		t := g.flash / flashTime
		p := gun.muzzle()
		g.glow(p, 180, ink(0xff6d19).opacity(uint8(175*t)))
		g.glow(p, 86, ink(0xffcd46).opacity(uint8(238*t)))
		for i := range 10 {
			a := float64(i)*.628 + math.Sin(g.elapsed*23)*.3
			q := p.add(polar(a, (50+39*math.Sin(a*4+g.elapsed*51))*t))
			g.line(p.sub(q.sub(p).mul(.18)), q, 21*t, tracerFace, 0xffbd36)
			g.line(p, q, 10*t, tracerFace, 0xfff6b6)
		}
		g.glow(p, 41*t, 0xffffff)
	}
	if g.flash > 0 && !g.won {
		for i := range 4 {
			d := polar((float64(i)+.5)*math.Pi/2, 1)
			g.line(g.aim.add(d.mul(17)), g.aim.add(d.mul(23+g.kick*5)), 2, solidFace, ink(0xffffff).opacity(uint8(245*g.flash/flashTime)))
		}
	}
	for i := range 4 {
		axis := polar(float64(i)*math.Pi/2, 1)
		p := g.aim.add(axis.mul(8 + g.kick*6))
		g.line(p.sub(axis), p.add(axis.mul(11)), 5, solidFace, 0x101223)
		g.line(p, p.add(axis.mul(10)), 2, solidFace, 0xffdf50)
	}
	g.glow(g.aim, 4, 0xffffff)
}
