package main

import (
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"time"
)

// Keep the egg out of command discovery. A real binding (including the
// first half of a chord) and the shortcut recorder always win.
func (a *app) canAttack(e event) bool {
	if e.altGr || a.drag != "" || a.arrow.button != 0 || a.keys.stroke != "" || a.macros.replay != nil ||
		a.quit || a.closeProject || a.picker != nil && a.picker.auth != nil {
		return false
	}
	if k := a.shortcutRecorder(); k != nil && k.recording != 0 {
		return false
	}
	m, key := a.keymap(), e.stroke()
	_, bound := m.keys[key]
	return !bound && !m.starts[key]
}

// Only the project key handler enters this loop. No persistent app state,
// polling, textures, shader compilation or audio work in a normal session.
func (a *app) playAttack(stop <-chan os.Signal) {
	win := a.win
	if win.mouseDown() {
		return
	}
	a.setSymbolModifier(event{})
	a.drawScene()
	if win.pixelW <= 0 || win.pixelH <= 0 {
		a.flush(true)
		return
	}
	g := newAttack(win.pixelW, win.pixelH)
	g.glyphs = make([]quad, 0, len(a.list))
	for _, q := range a.list {
		if q.u >= 0 && q.w > 1 && q.h > 1 && float64(q.w) < 38*g.scale && float64(q.h) < 44*g.scale {
			g.glyphs = append(g.glyphs, q)
		}
	}
	if !a.zen && a.settings == nil {
		for _, t := range a.tabs {
			g.panel(a.scale.rect(t.box), true)
		}
		for y := a.barHeight(); y < a.h; y += 84 {
			g.panel(a.scale.rect(box{0, y, a.Width, min(84, a.h-y)}), false)
		}
	}
	a.flush(true)
	a.paint = true
	view, err := win.captureAttack(g)
	if err != nil {
		a.notify(iconWarning, err.Error())
		return
	}
	defer view.close(win)
	audio := startAttackAudio()
	defer audio.close()
	g.audio = audio.events
	g.reset()
	clock := scrollClock{interval: win.scrollClock.interval}
	if clock.interval <= 0 {
		clock.interval = time.Second / 60
	}
	last := time.Now()
	var nextPoll time.Time
	for {
		select {
		case sig := <-stop:
			a.quitFor(sig)
			return
		default:
		}
		now := time.Now()
		if clock.ready(now, true) {
			// Keep checkpoints, terminals and worker completions alive even
			// though the only image used here is the original GL snapshot.
			if !now.Before(nextPoll) {
				a.tick()
				nextPoll = now.Add(time.Second / 30)
				if a.quit || a.closeProject || a.syncUI.peer != nil || a.syncUI.writing {
					return
				}
			}
			g.advance(min(.08, now.Sub(last).Seconds()))
			last = now
			g.draw()
			view.present(win, g)
		}
		wait := clock.timeout(16, time.Now())
		for range 64 {
			e, ok := a.nextEvent(wait)
			if !ok {
				break
			}
			wait = 0
			switch e.kind {
			case evQuit, evRaise:
				a.queued = slices.Insert(a.queued, 0, e)
				return
			case evWindow:
				switch e.button {
				case focusLost, windowHidden, windowMini, windowClose, windowResized, windowMoved:
					a.queued = slices.Insert(a.queued, 0, e)
					return
				case mouseLeave:
					g.held = false
					a.released = event{}
				}
			case evKey:
				if e.key == "Escape" {
					return
				}
				if !e.repeat && !e.ctrl && !e.alt && e.key == "R" {
					g.reset()
				}
			case evMouse, evDown, evUp:
				g.aim = vec2{float64(a.px(e.x)+e.xOffsetPx) / g.scale, float64(a.px(e.y)+e.yOffsetPx) / g.scale}
				a.released = event{kind: evMouse, x: e.x, y: e.y, xOffsetPx: e.xOffsetPx, yOffsetPx: e.yOffsetPx, settled: true}
				if e.button == 1 && e.kind != evMouse {
					g.held = e.kind == evDown
					if g.held {
						g.trigger = true // even a click shorter than one frame
					}
				}
			}
		}
	}
}

type vec2 struct{ x, y float64 }

func (p vec2) add(v vec2) vec2    { return vec2{p.x + v.x, p.y + v.y} }
func (p vec2) sub(v vec2) vec2    { return vec2{p.x - v.x, p.y - v.y} }
func (p vec2) mul(k float64) vec2 { return vec2{p.x * k, p.y * k} }
func (p vec2) perp() vec2         { return vec2{-p.y, p.x} }
func (p vec2) length() float64    { return math.Hypot(p.x, p.y) }
func polar(angle, r float64) vec2 {
	s, c := math.Sincos(angle)
	return vec2{c * r, s * r}
}

type attack struct {
	w, h, scale                                             float64
	aim, sway, impact, shake                                vec2
	held, trigger, won                                      bool
	elapsed, cooldown, kick, heat, flash, pressure, victory float64
	duck, duckV                                             vec2
	damage                                                  fracture
	panels                                                  []attackPanel
	glyphs                                                  []quad
	bits                                                    []fragment
	vertices                                                []attackVertex
	audio                                                   chan<- attackSound
	rng                                                     *rand.Rand
}

func newAttack(w, h int) *attack {
	s := min(float64(w)/1100, float64(h)/710)
	g := &attack{w: float64(w) / s, h: float64(h) / s, scale: s, rng: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))}
	// Reserve the peak draw list once per round of play. A fragment
	// uses up to three quads, plus room for the gun and flashes.
	g.bits = make([]fragment, 0, maxFragments)
	g.vertices = make([]attackVertex, 0, 4096+18*maxFragments)
	g.damage.init(g.w, g.h)
	g.aim = vec2{g.w / 2, g.h / 2}
	return g
}

func (g *attack) random(low, high float64) float64 {
	return low + (high-low)*g.rng.Float64()
}

func (g *attack) reset() {
	g.held, g.trigger, g.won = false, false, false
	g.elapsed, g.cooldown, g.kick, g.heat, g.flash, g.pressure, g.victory = 0, 0, 0, 0, 0, 0, 0
	g.sway, g.shake = g.aim, vec2{}
	g.bits = g.bits[:0]
	g.damage.reset()
	for i := range g.panels {
		g.panels[i].broken = false
	}
	g.sound(cock, g.w*.65)
}

func (g *attack) advance(dt float64) {
	g.elapsed += dt
	g.sway = g.sway.add(g.aim.sub(g.sway).mul(1 - math.Exp(-12*dt)))
	g.kick *= math.Exp(-23 * dt)
	g.shake = g.shake.mul(math.Exp(-35 * dt))
	g.flash = max(0, g.flash-dt)
	g.heat = max(0, g.heat-dt*.72)
	g.cooldown -= dt
	if g.won {
		g.victory += dt
		g.duckV.y += 1500 * dt
		g.duck = g.duck.add(g.duckV.mul(dt))
		if g.duck.y >= g.h-77 {
			g.duck.y = g.h - 77
			g.duckV.y *= -.48
			g.duckV.x *= .75
			if g.duckV.y < -100 {
				g.sound(quack, g.duck.x)
				g.sparks(g.duck.add(vec2{0, 46}), false)
			} else {
				g.duckV = vec2{}
			}
		}
		if g.duck.x < 62 || g.duck.x > g.w-62 {
			g.duckV.x *= -1
			g.duck.x = max(62, min(g.w-62, g.duck.x))
		}
	}
	g.moveBits(dt)
	if !g.held && !g.trigger {
		g.cooldown = max(0, g.cooldown)
		g.pressure = 0
	} else if g.cooldown <= 0 {
		g.trigger = false
		g.cooldown = max(0, g.cooldown+1.0/14)
		g.fire()
	}
}

const flashTime = .061

func (g *attack) fire() {
	g.heat = min(1, g.heat+.13)
	if g.aim.sub(g.impact).length() > 55 {
		g.pressure = 0
	}
	spread := min(48, g.pressure) + g.heat*9
	g.impact = g.aim.add(polar(g.random(0, 2*math.Pi), g.random(.15, 1)*spread))
	g.impact.x = max(0, min(g.w, g.impact.x))
	g.impact.y = max(0, min(g.h, g.impact.y))
	g.pressure = min(60, g.pressure+5)
	g.flash, g.kick = flashTime, 1
	g.shake = vec2{g.random(-3, 3), g.random(2, 5)}
	g.sound(shot, g.w*.56)
	g.eject()
	if g.won && g.aim.sub(g.duck).length() < 70 {
		g.duckV = vec2{g.random(-390, 390), -840}
		g.sound(quack, g.duck.x)
		return
	}
	r := g.random(27, 39) + min(24, g.pressure*.55)
	lost := g.damage.lost
	if !g.won {
		g.breakSurface(g.impact, r)
	}
	size := g.damage.lost - lost
	g.sparks(g.impact, size > 0)
	switch {
	case size > 2100:
		g.shake = g.shake.mul(2)
		g.sound(collapse, g.impact.x)
	case size > 0:
		g.sound(shatter, g.impact.x)
	case g.rng.IntN(3) == 0:
		g.sound(ricochet, g.impact.x)
	}
	if !g.won && g.damage.lost*100 >= len(g.damage.mask)*76 {
		g.won = true
		g.held = false
		g.duck, g.duckV = vec2{g.w * .36, -75}, vec2{}
		g.demolish()
		g.sound(collapse, g.w*.5)
		for range 8 {
			g.sparks(vec2{g.random(0, g.w), g.random(0, g.h)}, true)
		}
		g.shake = vec2{6, 12}
	}
}
