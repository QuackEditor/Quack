package main

import "testing"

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
