package main

import "math"

// A little perspective model. The eye is always above and to the left
// of the receiver. Draw from muzzle to stock, then the pieces on top.
type attackGun struct {
	base, vanish vec2
	kick, light  float64
}

func (g *attack) weapon() attackGun {
	d := g.sway.sub(vec2{g.w / 2, g.h / 2})
	d.x *= 1100 / g.w
	d.y *= 710 / g.h
	lift := max(0, 1-g.elapsed*3.4)
	// Lower the weapon as the last panels fall. Leave room for the mascot.
	lower := min(1, g.victory*1.6)
	lower *= lower * (3 - 2*lower)
	return attackGun{
		base:   vec2{g.w*.5 + 288 + d.x*.14 + g.kick*14 + lower*145, g.h + 13 + lift*lift*430 + math.Sin(g.elapsed*2.7)*3 + g.kick*10 + lower*115},
		vanish: vec2{g.w*.5 - 221 + d.x*.53 + lower*105, g.h - 410 + d.y*.55},
		kick:   g.kick, light: g.flash / flashTime,
	}
}

func (m attackGun) project(x, y, z float64) vec2 {
	r := 465 / (465 + z - 19*m.kick)
	return m.vanish.add(m.base.add(vec2{x, y - m.kick*z*.045}).sub(m.vanish).mul(r))
}

func (m attackGun) muzzle() vec2 { return m.project(0, 0, 532) }

func (m attackGun) draw(g *attack) {
	const (
		steel ink = 0x465269
		dark  ink = 0x1e2638
		black ink = 0x0b1020
		trim  ink = 0x8c9aaf
		gold  ink = 0xffb021
	)
	p := m.project
	paint := func(a, b, c, d vec2, col ink) {
		g.face(a, b, c, d, metalFace, col, vec2{}, vec2{1, 1})
	}
	// Chamfered top edges catch the sky and the orange muzzle flash.
	block := func(x, y, z, w, h, depth float64, col ink) {
		l, r := x-w/2, x+w/2
		far := z + depth
		bevel := min(5, h/4, w/4)
		top := col.mix(0xbfd9fc, 48).mix(0xffc763, uint8(m.light*86))
		side := col.mix(black, 60)
		back := col.mix(black, 119)
		paint(p(l, y, far), p(r, y, far), p(r, y, z), p(l, y, z), top)
		paint(p(l, y, far), p(l, y, z), p(l, y+h, z), p(l, y+h, far), side)
		paint(p(l, y, z), p(r, y, z), p(r, y+h, z), p(l, y+h, z), back)
		paint(p(l, y, far), p(l, y, z), p(l, y+bevel, z), p(l, y+bevel, far), top.mix(0xfff9d1, 58))
		paint(p(l, y, z), p(r, y, z), p(r, y+bevel, z), p(l, y+bevel, z), col)
		g.line(p(l, y, far), p(r, y, far), 1, solidFace, black)
		g.line(p(l, y, z), p(l, y+h, z), 1, solidFace, black)
	}
	side := func(x, y, z, h, depth float64, col ink) {
		paint(p(x, y, z+depth), p(x, y, z), p(x, y+h, z), p(x, y+h, z+depth), col)
	}
	bolt := func(x, y, z float64) {
		q := p(x, y, z)
		g.sprite(q, vec2{10, 12}, -.32, tracerFace, black)
		g.sprite(q, vec2{6, 8}, -.32, tracerFace, trim)
		g.line(q.sub(vec2{1, 2}), q.add(vec2{1, 2}), 1, solidFace, black)
	}
	// Slotted brake, cooling jacket and high front post.
	block(0, -26, 474, 52, 52, 60, black)
	for i := range 3 {
		z := 478 + float64(2-i)*21
		block(0, -29, z, 58, 58, 12, steel)
		side(-30, -15, z, 30, 7, black)
	}
	block(0, -17, 390, 34, 34, 84, black)
	block(0, -19, 416, 38, 38, 38, steel)
	block(0, -34, 368, 68, 70, 37, dark)
	block(0, -82, 377, 12, 52, 13, black)
	block(0, -82, 376, 9, 13, 12, 0xff653b)
	for _, s := range []float64{-1, 1} {
		block(s*26, -90, 375, 9, 58, 16, steel)
	}
	block(0, -44, 211, 91, 93, 158, dark)
	block(0, -46, 215, 95, 34, 136, gold)
	for i := range 7 {
		z := 223 + float64(6-i)*18
		block(0, -54, z, 58, 8, 11, steel)
		side(-48, -34, z, 14, 10, black)
		side(-48, -33, z, 3, 10, 0x90420b)
		side(-46, 5, z, 28, 8, black)
	}
	// Receiver, moving bolt and the belt disappearing into the feed.
	block(0, -55, 0, 128, 141, 222, black)
	block(0, -61, 64, 134, 94, 152, steel)
	side(-67, -41, 76, 53, 128, black)
	side(-67, -36, 84, 38, 109, dark)
	side(-67, -36, 90+m.kick*42, 36, 51, trim)
	side(-67, -33, 92+m.kick*42, 6, 47, 0xd1e4eb)
	block(-72, -36, 94+m.kick*42, 19, 29, 18, black)
	block(-91, -19, 85, 54, 30, 114, dark)
	for i := range 7 {
		t := float64(i) + g.kick
		x, y := -94-t*16, -9+2.55*t*t
		block(x, y, 120, 14, 16, 59, 0xb67427)
		block(x, y-1, 123, 15, 17, 7, 0xf6bf46)
		block(x, y-2, 149, 16, 19, 14, dark)
	}
	block(0, -60, -70, 153, 155, 134, dark)
	block(0, -64, -49, 159, 99, 104, gold)
	side(-80, -47, -48, 66, 95, 0xe68b0c)
	for i := range 3 {
		side(-80, -44, -32+float64(i)*22, 39, 10, black)
	}
	block(0, -69, 55, 120, 16, 151, dark)
	for i := range 9 {
		block(0, -77, 59+float64(8-i)*16, 78, 8, 10, steel)
	}
	// Reflex sight with a tinted lens, inset fasteners and a heat strip.
	block(0, -92, 71, 111, 19, 67, black)
	block(0, -107, 76, 102, 18, 45, steel)
	paint(p(-41, -170, 105), p(41, -170, 105), p(41, -106, 105), p(-41, -106, 105), ink(0x24afc6).opacity(83))
	paint(p(-40, -167, 105), p(-14, -167, 105), p(21, -107, 105), p(-5, -107, 105), ink(0xa6f8ff).opacity(40))
	for _, s := range []float64{-1, 1} {
		block(45*s, -168, 80, 13, 68, 31, dark)
		block(45*s, -171, 77, 14, 17, 33, gold)
		bolt(45*s, -117, 80)
	}
	block(0, -180, 80, 93, 14, 31, steel)
	block(0, -176, 79, 64, 7, 2, black)
	block(0, -175, 78, 32, 3, 2, 0xfcb522)
	g.glow(p(0, -137, 99), 13, 0xff3021)
	g.glow(p(0, -137, 99), 4, 0xfff8b5)
	block(0, -91, 3, 131, 31, 63, dark)
	for _, x := range []float64{-53, 53} {
		block(x, -94, 3, 12, 4, 62, steel)
	}
	for i := range 5 {
		block(0, -92, 13+float64(i)*10, 73, 3, 5, black)
	}
	block(-6, -85, 2, 86, 17, 2, black)
	for i := range 8 {
		c := ink(0x40f5da)
		if float64(i) < g.heat*8 {
			c = 0xff7020
		}
		block(-42+float64(i)*10, -81, 1, 7, 9, 2, c)
	}
	bolt(49, -76, 1)
	// Enamel duck badge on the upper receiver.
	block(-31, -78, -54, 82, 13, 54, black)
	g.face(p(-57, -79, 0), p(0, -79, 0), p(-18, -79, -54), p(-75, -79, -54), duckFace, 0xffffff, vec2{}, vec2{1, 1})
	for i := range 3 {
		block(30+float64(i)*14, -72, -44, 8, 7, 37, dark)
	}
}
