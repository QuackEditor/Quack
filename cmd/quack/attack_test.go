package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestAttackYieldsToShortcuts(t *testing.T) {
	a := shortcutApp(t, regularMode, "draft")
	e := event{kind: evKey, ctrl: true, alt: true, shift: true, key: "D"}
	if !a.canAttack(e) {
		t.Fatal("unbound activation")
	}
	for _, s := range []string{e.stroke(), e.stroke() + " A"} {
		a.shortcuts = a.newKeymap(map[string]string{"Command Palette": s})
		if a.canAttack(e) {
			t.Fatalf("intercepts %s", s)
		}
	}
	a.shortcuts = nil
	e.altGr = true
	if a.canAttack(e) {
		t.Fatal("intercepts AltGr")
	}
}

func TestAttackBreaksSupport(t *testing.T) {
	var m fracture
	m.init(100, 100)
	m.remove(box{10, 10, 30, 10})
	m.remove(box{10, 30, 30, 10})
	m.remove(box{10, 20, 10, 10})
	m.support()
	if !m.anchored[12] {
		t.Fatal("last bridge must support the center")
	}
	m.remove(box{30, 20, 10, 10})
	m.support()
	if m.anchored[12] || !m.anchored[0] || m.lost != 800 {
		t.Fatal("cut did not free the island")
	}
}

func TestAttackDemolition(t *testing.T) {
	g := newAttack(1919, 1080)
	g.rng = rand.New(rand.NewPCG(12, 34))
	g.panel(box{0, 0, 180, 60}, true)
	g.glyphs = []quad{{x: 1918, y: 1079, w: 7, h: 14}}
	g.reset()
	g.aim = vec2{33, 12}
	g.trigger = true
	g.advance(.016)
	if !g.panels[0].broken || g.damage.lost == 0 || len(g.bits) == 0 {
		t.Fatal("a quick click should eject the tab")
	}
	g.held = true
	// Sweep across the complete window, including partially visible cells.
	for y := 0.; y < g.h+50; y += 50 {
		for x := 0.; x < g.w+50; x += 50 {
			g.aim = vec2{x, y}
			g.advance(1. / 14)
			if len(g.bits) > maxFragments {
				t.Fatal("unbounded debris")
			}
		}
	}
	if !g.won || g.damage.lost != len(g.damage.mask) {
		t.Fatalf("unfinished demolition %d / %d", g.damage.lost, len(g.damage.mask))
	}
	g.draw()
	for _, v := range g.vertices {
		if math.IsNaN(float64(v.x+v.y)) || math.IsInf(float64(v.x+v.y), 0) {
			t.Fatal("invalid vertex", v)
		}
	}
	g.reset()
	if g.won || g.held || g.panels[0].broken || g.damage.lost != 0 || len(g.bits) != 0 || !g.damage.dirty {
		t.Fatal("reset did not restore the target")
	}
	for _, d := range g.damage.mask {
		if d != 0 {
			t.Fatal("damage survived reset")
		}
	}
}

func TestAttackSound(t *testing.T) {
	var mix attackMix
	var buf [attackRate * 2]float32
	for cue := cock; cue <= quack; cue++ {
		for range 4 {
			mix.play(attackSound{cue, -.6})
		}
		mix.read(buf[:])
		left, right := 0., 0.
		for i := 0; i < len(buf); i += 2 {
			l, r := math.Abs(float64(buf[i])), math.Abs(float64(buf[i+1]))
			if !(l < 1 && r < 1) {
				t.Fatalf("cue %d clipped", cue)
			}
			left += l
			right += r
		}
		if !(left > right && right > 0) {
			t.Fatalf("cue %d stereo levels %v %v", cue, left, right)
		}
		mix.read(buf[:])
		for _, v := range buf {
			if v != 0 {
				t.Fatal("sound replayed when the ring wrapped")
			}
		}
	}
}
