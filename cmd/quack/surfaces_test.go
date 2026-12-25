package main

import "testing"

func TestWindowCorners(t *testing.T) {
	// A fractional-scale drawable can be a pixel smaller than the logical
	// layout. Each quadrant must still reach its exact physical corner.
	const w, h = 1193, 791
	for _, dpi := range []scale{0.75, 1, 1.25, 1.5, 2, 4} {
		p := painter{scale: dpi, win: &window{pixelW: w, pixelH: h}}
		r := dpi.px(windowRadius)
		p.disks[windowRadius] = box{33, 71, 2 * r, 2 * r}
		p.windowCorners()
		if len(p.list) != 4 {
			t.Fatalf("got %d corner masks", len(p.list))
		}
		for i, q := range p.list {
			x, y := i%2, i/2
			if int(q.x) != x*(w-r) || int(q.y) != y*(h-r) || int(q.w) != r || int(q.h) != r ||
				int(q.u) != 33+x*r || int(q.v) != 71+y*r {
				t.Fatalf("corner %d at %gx: %+v", i, dpi, q)
			}
		}
	}
}

func TestSurfaceMasks(t *testing.T) {
	for _, dpi := range []scale{0.75, 1, 1.25, 163.0 / 96, 2, 4} {
		k := lightProfile{dpi.px(7), dpi.px(32)}
		m := lightMask(k, dpi)
		w, h := m.Rect.Dx(), m.Rect.Dy()
		if m.AlphaAt(0, 0).A != 0 || m.AlphaAt(w/2, 0).A <= m.AlphaAt(w/2, h/2).A || m.AlphaAt(w/2, h-1).A != 0 {
			t.Fatalf("missing rounded edge or highlight at %gx", dpi)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w/2; x++ {
				a := m.AlphaAt(x, y)
				if a != m.AlphaAt(w-1-x, y) || x >= k.radius && a != m.AlphaAt(w/2, y) {
					t.Fatalf("uneven lighting at %d,%d at %gx", x, y, dpi)
				}
			}
		}
		s := shadowMask(dpi)
		mid := s.Rect.Dx() / 2
		for i := 1; i < mid; i++ {
			if s.AlphaAt(i, mid).A < s.AlphaAt(i-1, mid).A || s.AlphaAt(i, mid) != s.AlphaAt(mid, i) {
				t.Fatalf("uneven shadow at %d at %gx", i, dpi)
			}
		}
	}
}

func TestSurfaceTiling(t *testing.T) {
	// Preload atlas coordinates so this test can run without an OpenGL context.
	p := painter{scale: 1.25, clip: box{4, 5, 400, 60}}
	k := lightProfile{p.px(6), p.px(32)}
	m := lightMask(k, p.scale)
	p.lights = map[lightProfile]box{k: {3, 5, m.Rect.Dx(), m.Rect.Dy()}}
	p.panelShadow = box{1, 1, 160, 160}
	for _, b := range []box{{8, 8, 20, 32}, {8, 8, 351, 32}, {0, 0, 420, 32}} {
		p.list = p.list[:0]
		p.light(b, 6, 0xffffff)
		clip, d := p.rect(p.clip), p.drawRect(b)
		coverage := make([]int, d.w)
		for _, q := range p.list {
			for x := int(q.x); x < int(q.x+q.w); x++ {
				coverage[x-d.x]++
			}
		}
		for i, n := range coverage {
			if n > 1 || (n == 1) != clip.has(d.x+i, d.y+d.h/2) {
				t.Fatalf("gap or overlap at column %d in %+v", i, b)
			}
		}
	}
	p.resetAtlas()
	if len(p.lights) != 0 || p.panelShadow != (box{}) {
		t.Fatal("stale surface masks after atlas reset")
	}
}

func TestOutlineIsEven(t *testing.T) {
	for _, dpi := range []scale{1, 1.1, 1.25, 1.5, 163.0 / 96, 1.75, 2, 2.25, 3} {
		p := painter{palette: &palette{top: 2}, scale: dpi, w: 1000, h: 1000, sizedDisks: make(map[int]box)}
		p.clip = box{0, 0, 1000, 1000}
		for size := 1; size < 90; size++ {
			p.sizedDisks[size] = box{w: size, h: size}
		}
		bounds := func(c ink) (x, y, right, bottom int) {
			x, y = 9999, 9999
			for _, q := range p.list {
				if q.color == c {
					x, y = min(x, int(q.x)), min(y, int(q.y))
					right, bottom = max(right, int(q.x+q.w)), max(bottom, int(q.y+q.h))
				}
			}
			return
		}
		pen := max(1, p.px(1))
		for at := 5; at < 40; at++ {
			p.list = nil
			p.outlined(box{at, at + 3, 200 + at, 47}, 6, 1, 2)
			x, y, right, bottom := bounds(1)
			l, u, r, b := bounds(2)
			if l-x != pen || u-y != pen || right-r != pen || bottom-b != pen {
				t.Fatal("uneven outline", dpi, at, l-x, u-y, right-r, bottom-b)
			}
			// A focused input: its glow, border and inside.
			p.list = nil
			edge := ink(0x99ff0000)
			field := box{at, at + 3, 200 + at, 47}
			p.lights = map[lightProfile]box{}
			d := p.drawRect(field).inset(pen)
			h := min(d.h, p.px(56))
			p.lights[lightProfile{min(p.px(8)-pen, h/2), h}] = box{w: 200, h: h}
			p.well(field, 8, edge, true)
			gx, gy, gr, gb := bounds(edge.opacity(38))
			x, y, right, bottom = bounds(edge)
			l, u, r, b = bounds(2)
			if l-x != pen || u-y != pen || right-r != pen || bottom-b != pen {
				t.Fatal("uneven input", dpi, at, l-x, u-y, right-r, bottom-b)
			}
			if n := p.px(2); x-gx != n || y-gy != n || gr-right != n || gb-bottom != n {
				t.Fatal("uneven glow", dpi, at, x-gx, y-gy, gr-right, gb-bottom)
			}
		}
	}
}
