package main

import "math"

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
	lead, boost float64
	bend, slope float64
}

// Follow an oval above the controls. Dodge by banking inside or outside the
// usual arc, so even a pointer landing on the insect can't snap it sideways.
func (f *dragonFlight) glide(m *pondPointer, w, air, s, t float64) (x, y, angle float64) {
	const cruise, widen = .5, .3
	cx, cy := w*.617, air*.5
	// Reserve room for the wings even at the widest turn.
	ry := min(42*s, (cy-34*s)/(1+widen))
	rx := min(92*s, 2.7*ry)
	if m.dt > 0 {
		var boost, steer float64
		if m.inside && s > 0 {
			// Measure from the previous frame, before advancing the orbit.
			sn, cs := math.Sincos(cruise*(t-pondSpeed*m.dt) + f.lead)
			dx, dy := m.x-cx, m.y-cy
			d := math.Hypot(dx-rx*(1+f.bend)*sn, dy+ry*(1+f.bend)*cs)
			near := max(0, min(1, (120-d/s)/95))
			// Ease off a little on the tight ends of the oval.
			boost = near * 1.4 * (1 + cs*cs)
			// A pointer outside the orbit makes the dragonfly cut inside.
			side := 1 - math.Hypot(dx/rx, dy/ry)
			steer = near * max(-.4, min(widen, 1.6*side))
		}
		f.boost += (boost - f.boost) * m.driftGain
		extra := (f.boost + .17*pondSpeed*math.Cos(.73*t)) * m.dt
		f.lead += extra

		// A critically damped spring over the angle travelled keeps the
		// radius and its slope continuous through changes in speed.
		step := cruise*pondSpeed*m.dt + extra
		const k = 2.1
		diff := f.bend - steer
		v := f.slope + k*diff
		decay := math.Exp(-k * step)
		f.bend = steer + (diff+step*v)*decay
		f.slope = (f.slope - step*k*v) * decay
	}
	// The body follows the tangent, including the radial part of a dodge.
	sn, cs := math.Sincos(cruise*t + f.lead)
	r := 1 + f.bend
	angle = math.Atan2(ry*(r*sn-f.slope*cs), rx*(r*cs+f.slope*sn))
	return cx + rx*r*sn, cy - ry*r*cs, angle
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
