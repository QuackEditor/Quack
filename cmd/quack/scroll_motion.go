package main

import (
	"math"
	"time"
)

// The session holds a bounded row/column. Only rendering and pointer hit
// testing see the temporary displacement past the edge. All distances in
// the animation are logical pixels, independent of the font or display DPI.
type wheelMotion struct {
	pos           *position
	stride        int
	target, limit float64
	pull, stretch float64
	velocity      float64
	stepped       bool
	input, last   time.Time
}

func (m *wheelMotion) distance(pos *position, stride int) float64 {
	offset := float64(*pos) * float64(stride)
	if m.pos == pos {
		offset += m.stretch
	}
	return offset
}

func (m *wheelMotion) pixels(pos *position, stride int) int {
	return int(math.Round(m.distance(pos, stride)))
}

// Layout and hit testing work in logical pixels. Snap the exact offset
// independently to the display grid, once for the whole scrolling surface.
type scrollShift struct{ logical, physical int }

func (m *wheelMotion) shift(pos *position, stride int, dpi scale) scrollShift {
	offset := m.distance(pos, stride)
	return scrollShift{int(math.Round(offset)), int(math.Round(offset * float64(dpi)))}
}

func (s scrollList) shift(dpi scale) scrollShift {
	return s.motion.shift(s.pos, s.stride, dpi)
}

func (m *wheelMotion) begin(pos *position, stride, limit int, now time.Time) {
	if m.pos != pos || m.stride != stride {
		*m = wheelMotion{pos: pos, stride: stride, target: float64(*pos) * float64(stride), last: now.Add(-time.Second / 60)}
	}
	m.limit = float64(limit)
}

// All absolute destinations use the continuous scroll filter. Repeated
// reveals leave an existing destination and its frame clock intact.
func (a *app) scrollTo(s scrollList, px float64) {
	if a.cadence.pos == s.pos {
		a.stopWheel()
	}
	limit := s.limit()
	target := max(0, min(px, float64(limit)))
	m := s.motion
	if target == s.destination() {
		return
	}
	now := time.Now()
	m.begin(s.pos, s.stride, limit, now)
	m.target = target
	m.stepped = false
	m.velocity, m.pull, m.stretch = 0, 0, 0
	m.input = now
	if a.prefs.instantScroll() {
		m.advance(now, a.prefs)
	}
	a.paint = true
}

func (m *wheelMotion) push(pos *position, stride, limit, extent int, step float64, stepped bool, now time.Time, p preferences) {
	if step == 0 {
		return
	}
	m.begin(pos, stride, limit, now)
	m.stepped = stepped
	if !stepped || step*m.velocity < 0 {
		m.velocity = 0
	}
	prior := 0.0
	if p.OverscrollBounce && m.pull != 0 {
		prior = m.spring(now)
	}
	if prior*step < 0 {
		// Unwind only the visible stretch on reversal. Releasing a long
		// pull must not jump to the edge on the first tiny trackpad delta.
		prior = math.Copysign(min(math.Abs(prior), math.Abs(m.stretch)), prior)
		undo := math.Copysign(min(math.Abs(step), math.Abs(prior)), step)
		prior += undo
		step -= undo
	}
	want := min(m.target, m.limit) + step
	m.target = max(0, min(want, m.limit))

	// Compress excess travel with increasing resistance.
	excess := want - m.target
	span := min(48.0, float64(extent)*0.12)
	if p.OverscrollBounce && excess != 0 && span > 0 {
		remaining := max(0, span-math.Abs(prior))
		m.pull = math.Copysign(span-remaining*math.Exp(-0.22*math.Abs(excess)/span), excess)
	} else if step == 0 {
		m.pull = prior
	} else {
		m.pull = 0
	}
	m.input = now
	if p.instantScroll() {
		m.advance(now, p)
	}
}

// A short pause in wheel events marks the end of the gesture.
// This is the exact displacement of a critically damped spring at rest.
func (m *wheelMotion) spring(now time.Time) float64 {
	t := max(0, now.Sub(m.input).Seconds()-0.024) * 48
	return m.pull * (1 + t) * math.Exp(-t)
}

func (m *wheelMotion) advance(now time.Time, p preferences) {
	if m.pos == nil {
		return
	}
	// Integrate once per rendered frame, independent of the input sample rate.
	dt := max(0, now.Sub(m.last).Seconds())
	m.last = now
	goal := m.target
	if m.pull != 0 {
		if pull := m.spring(now); math.Abs(pull) >= 0.1 {
			goal += pull
		} else {
			m.pull = 0
		}
	}
	scale := float64(m.stride)
	current := float64(*m.pos)*scale + m.stretch
	// Once the spring catches up with the visible stretch, follow it
	// directly. A second low-pass here makes the edge feel sticky.
	returning := m.stretch != 0 && math.Abs(goal-m.target) <= math.Abs(m.stretch) &&
		(m.stretch < 0 && m.target == 0 || m.stretch > 0 && m.target == m.limit)
	switch {
	case p.instantScroll() || returning:
		current = goal
	case m.stepped && m.pull == 0 && m.stretch == 0:
		// Windows may deliver whole wheel notches even for a slow two-finger
		// pan. Ease into each step and keep velocity when the next one arrives.
		// Match the old response at 0.30 and scale its time constant
		// with the same factor used by continuous input.
		rate := 32 * math.Log1p(-p.SmoothFactor) / math.Log(0.7)
		diff := goal - current
		v := max(min(0, rate*diff), min(max(0, rate*diff), m.velocity))
		u := rate*diff - v
		decay := math.Exp(-rate * dt)
		current = goal - (diff+u*dt)*decay
		m.velocity = (v + rate*u*dt) * decay
	default:
		current += (goal - current) * (1 - math.Pow(1-p.SmoothFactor, dt*60))
		m.velocity = 0
	}
	if math.Abs(goal-current) < 0.1 {
		current = goal
	}
	bounded := max(0, min(current, m.limit))
	*m.pos = position(bounded / scale)
	m.stretch = current - bounded
	if m.pull == 0 && current == m.target {
		*m = wheelMotion{}
	}
}

// Keep the lock independent of animation so direct input and a settled
// filter have the same gesture boundaries. A tie favors vertical scrolling.
type scrollGesture struct {
	device     uint32
	view       *position
	last       time.Time
	horizontal bool
	pending    float64
}

func (g *scrollGesture) axis(view *position, e event, now time.Time) (horizontal bool, delta float64) {
	dx, dy := e.dx, -e.dy
	if e.shift {
		*g = scrollGesture{}
		if math.Abs(dy) > math.Abs(dx) {
			dx = dy
		}
		return true, dx
	}
	if g.view != view || g.device != e.wheelDevice || now.Sub(g.last) >= axisDebounce {
		*g = scrollGesture{device: e.wheelDevice, view: view, horizontal: math.Abs(dx) > math.Abs(dy)}
	}
	g.last = now
	delta, cross := dy, dx
	if g.horizontal {
		delta, cross = dx, dy
	}
	// Keep near-diagonal jitter on the current axis. A clear single-axis
	// step turns immediately. For mixed or subpixel input, confirm the
	// turn on the next sample and include the first sample's distance.
	switch {
	case math.Abs(cross) <= 1.5*math.Abs(delta):
		g.pending = 0
	case g.pending*cross > 0:
		g.horizontal = !g.horizontal
		delta, g.pending = cross+g.pending, 0
	case math.Abs(delta)*wheelPixels < 1 && math.Abs(cross)*wheelPixels >= 2:
		g.horizontal = !g.horizontal
		delta, g.pending = cross, 0
	default:
		g.pending = cross
	}
	return g.horizontal, delta
}
