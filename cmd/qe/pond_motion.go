package main

import (
	"math"
	"math/rand"
)

// Offsets are relative to the normal drifting paths, in logical pixels.
type pondOffset struct{ x, y float64 }

type pondBank struct {
	pads   [9]pondOffset
	dots   [7]pondOffset
	flower pondOffset
}

type pondFlight struct {
	pondOffset
	vx, vy float64
}

type pondPointer struct {
	x, y, dx, dy              float64
	dt, driftGain, flightGain float64
	inside                    bool
}

func (m *pondPointer) sample(a *app) {
	inside := a.mx >= 0 && a.my >= 0 && a.mx < a.w && a.my < a.h
	x, y := float64(a.mx), float64(a.my)
	m.dx, m.dy = 0, 0
	if inside && m.inside {
		// Cap the wake from a fast sweep, including re-entry after a pause.
		dx, dy := x-m.x, y-m.y
		k := 1 / max(600*m.dt, math.Hypot(dx, dy))
		m.dx, m.dy = dx*k, dy*k
	}
	m.x, m.y, m.inside = x, y, inside
	m.driftGain = 1 - math.Exp(-7*m.dt)
	m.flightGain = 1 - math.Exp(-13*m.dt)
}

// A pad drifts slightly away from the pointer and along its wake. Ease the
// displacement itself so the plant settles back even after the mouse leaves.
func (d *pondOffset) drift(m *pondPointer, x, y, r float64) (float64, float64) {
	if m.dt > 0 {
		var tx, ty float64
		if m.inside {
			reach := 58 + r
			dx, dy := (x-m.x)/reach, (y-m.y)/reach
			if f := 1 - dx*dx - dy*dy; f > 0 {
				k := f * f * min(1, r/24)
				tx, ty = k*(10*dx+3*m.dx), k*(10*dy+3*m.dy)
			}
		}
		d.x += (tx - d.x) * m.driftGain
		d.y += (ty - d.y) * m.driftGain
	}
	return x + d.x, y + d.y
}

type dragonFlight struct {
	x, y, heading         float64 // position relative to the open water, heading in radians
	speed, turn, boost    float64
	pace, bank, remaining float64
	settling              bool
}

// Pick a new arc every few seconds. Favor changing direction, with occasional
// longer sweeps and near-straight glides.
func (f *dragonFlight) chooseArc() {
	f.remaining = 1.3 + 2.4*rand.Float64()
	f.pace = 16 + 28*rand.Float64()
	f.bank = math.Copysign(.15+.95*rand.Float64(), f.turn)
	if rand.Float64() < .8 {
		f.bank = -f.bank
	}
}

func (f *dragonFlight) glide(m *pondPointer, w, air, s, t float64) (x, y, angle float64) {
	if f.speed == 0 {
		f.x, f.y = .6+.09*math.Sin(t), .5+.14*math.Cos(t)
		f.heading, f.speed = t, 30
	}
	x, y = f.x*w, f.y*air
	if m.dt == 0 || s <= 0 {
		return x, y, f.heading
	}

	// Speed up the whole maneuver so an escape still follows a smooth arc.
	var near, dodge float64
	if m.inside && !f.settling {
		dx, dy := (x-m.x)/s, (y-m.y)/s
		near = max(0, min(1, (120-math.Hypot(dx, dy))/95))
		sn, cs := math.Sincos(f.heading)
		dodge = near * max(-1, min(1, (cs*dy-sn*dx)/32))
	}
	f.boost += (near - f.boost) * m.driftGain
	step := m.dt * (1 + 4.5*f.boost)
	f.remaining -= step
	if f.remaining <= 0 {
		f.chooseArc()
	}
	bank, pace := f.bank+dodge, f.pace
	// Turn back toward open water before reaching an edge. A wide turn
	// can carry the dragonfly past it for a moment.
	if f.x < .20 || f.x > .85 || f.y < .21 || f.y > .79 || f.settling {
		dx := max(-80*s, min(80*s, .54*w-x))
		dy := .5*air - y
		pace = 34
		if f.settling {
			// Level out over the water and slow down before the idle pause.
			dx = math.Copysign(32*s, math.Cos(f.heading))
			if f.x < .16 || f.x > .87 {
				dx = math.Copysign(dx, .5-f.x)
			}
			pace = min(45, 13+.65*math.Abs(dy)/s)
		}
		bank = 2.5 * math.Remainder(math.Atan2(dy, dx)-f.heading, 2*math.Pi)
	}
	f.turn += (max(-1.85, min(1.85, bank)) - f.turn) * (1 - math.Exp(-5*step))
	f.speed += (pace - f.speed) * (1 - math.Exp(-2*step))
	// Advance along the middle heading of the arc, then face its tangent.
	turn := f.turn * step
	sn, cs := math.Sincos(f.heading + turn*.5)
	dist := f.speed * s * step
	f.x += cs * dist / w
	f.y += sn * dist / air
	f.heading += turn
	return f.x * w, f.y * air, f.heading
}

type flightLane struct{ left, top, right, bottom float64 }

// Steer away from the cursor, then coast back to the insect's normal path.
// The lanes leave the buttons and recent projects clear even during a chase.
func (f *pondFlight) evade(m *pondPointer, lane flightLane, homeX, homeY, radius float64) (float64, float64) {
	left, right := lane.left+radius, lane.right-radius
	top, bottom := lane.top+radius, lane.bottom-radius
	x := max(left, min(right, homeX+f.x))
	y := max(top, min(bottom, homeY+f.y))
	if m.dt == 0 {
		return x, y
	}
	clearance := radius + 12
	reach := clearance + 90
	dx, dy := x-m.x, y-m.y
	vx, vy := -1.65*f.x, -1.65*f.y
	if m.inside && dx*dx+dy*dy < reach*reach {
		d := math.Hypot(dx, dy)
		nx, ny := dx/max(d, 1), dy/max(d, 1)
		if d < 1 {
			nx = math.Copysign(1, f.vx)
		}
		// Steer along the edges to give a cornered insect room to turn.
		edgeX := max(0, 1-min(x-left, right-x)/65)
		edgeY := max(0, 1-min(y-top, bottom-y)/45)
		nx += edgeY * math.Copysign(math.Abs(ny), dx)
		ny += edgeX * math.Copysign(1.8, (top+bottom)/2-m.y)
		nx += edgeX * math.Copysign(2, (left+right)/2-x)
		speed := 860 * min(1, (reach-d)/90) / max(1, math.Hypot(nx, ny))
		vx, vy = vx+speed*nx, vy+speed*ny
	}
	f.vx += (vx - f.vx) * m.flightGain
	f.vy += (vy - f.vy) * m.flightGain
	x = max(left, min(right, x+f.vx*m.dt))
	y = max(top, min(bottom, y+f.vy*m.dt))
	// A mouse can cross the entire avoidance zone between frames. Separate
	// immediately in that case, sliding along an edge if necessary.
	dx, dy = x-m.x, y-m.y
	if m.inside && dx*dx+dy*dy < clearance*clearance {
		k := clearance / max(.001, math.Hypot(dx, dy))
		y = max(top, min(bottom, m.y+dy*k))
		span := math.Sqrt(max(0, clearance*clearance-(y-m.y)*(y-m.y)))
		x = m.x + math.Copysign(span, dx)
		if x < left || x > right {
			x = max(left, min(right, x))
			rise := math.Sqrt(max(0, clearance*clearance-(x-m.x)*(x-m.x)))
			y = m.y + math.Copysign(rise, (top+bottom)/2-m.y)
			if y < top || y > bottom {
				y = max(top, min(bottom, m.y))
				x = m.x - math.Copysign(clearance, dx)
			}
		}
	}
	f.x, f.y = x-homeX, y-homeY
	return x, y
}
