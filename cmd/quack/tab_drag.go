package main

import (
	"math"
	"time"
)

const (
	tabScrollCap = 800 // logical pixels per second
	tabDropTime  = 180 * time.Millisecond
)

type tabDrag struct {
	press, grab, grabY int
	moving, outside    bool
	guest              bool
	to                 int
}

type tabLanding struct {
	start    time.Time
	shift    float64
	from, to position
}

func (r *tabStrip) revealOffset(i int) int {
	b := r.titles[i]
	margin := min(tabFade/2, (r.view.w-b.w)/2)
	x := clamp(r.offset.pixels(1), b.x+b.w+margin-r.view.w, b.x-margin)
	return clamp(x, 0, max(0, r.extent-r.view.w))
}

// Start scrolling inside the edge. Distance beyond the viewport increases
// speed up to the cap, even when the pointer stops sending motion events.
func (r *tabStrip) dragSpeed(x int) float64 {
	edge := min(40, r.view.w/4)
	if edge == 0 {
		return 0
	}
	left, right := x-r.view.x, r.view.x+r.view.w-x
	amount := float64(max(0, edge-min(left, right))) / float64(2*edge)
	return math.Copysign(tabScrollCap*min(1.0, amount), float64(left-right))
}

func (a *app) moveTabDrag(now time.Time) {
	r := &a.tabRow
	d := r.drag
	// Horizontal drags past the window still scroll the strip. Detach
	// from the title bar when the pointer enters a split target.
	d.outside = a.groupDrop().split
	if !d.outside && !d.moving && abs(a.mx-d.press) < 4 {
		return
	}
	if d.guest {
		// Defer creating a real tab until the pointer crosses the drag
		// threshold. Motion and release can precede the next paint.
		if !a.selectGuestTab() {
			r.drag = nil
			return
		}
		d.guest = false
		a.layoutGuest(r.space)
	}
	if r.transition != nil {
		// Dragging takes over the strip. Start the neighbors at their
		// visible positions, then use the stable slots for crossings.
		for _, b := range a.tabs {
			if b.idx >= 0 {
				t := &r.titles[b.idx]
				t.shift = float64(b.x-r.view.x-t.x) + float64(r.offset)
			}
		}
		last := r.titles[len(r.titles)-1]
		r.extent = last.x + last.w
		r.transition = nil
	}
	d.moving = true
	if r.last.IsZero() {
		r.last = now
	}
	a.paint = true
}

// Keep the grabbed point under the mouse, pinning the tab at the viewport
// ends during auto-scroll. A partly visible tab can start where it was hit.
func (r *tabStrip) positionDrag(active, mx int) {
	d := r.drag
	b := &r.titles[active]
	start := d.press - r.view.x - d.grab
	left := clamp(mx-r.view.x-d.grab, min(0, start), max(r.view.w-b.w, start))
	x := max(0.0, min(float64(r.extent-b.w), float64(r.offset)+float64(left)))
	b.shift = x - float64(b.x)

	// Compare against the fixed slots, never an animating neighbor. Each
	// crossing consumes that neighbor's width minus the shared overlap.
	d.to = active
	step := 1
	if b.shift < 0 {
		step = -1
	}
	distance := math.Abs(b.shift)
	for i := active + step; i >= 0 && i < len(r.titles); i += step {
		width := float64(r.titles[i].w - r.profile.overlap)
		if distance < width/2 {
			break
		}
		d.to = i
		distance -= width
	}
}

func (a *app) animateTabs(now time.Time) {
	if !a.tabRow.last.IsZero() {
		a.paint = true
		a.tabRow.animate(now, a.Active, a.mx)
	}
	if a.session != nil && a.groups != nil && a.groups.animating {
		a.paint = true
		a.groups.animateRows(now, a.mx)
	}
}

func (r *tabStrip) animate(now time.Time, active, mx int) {
	dt := min(0.05, max(0.0, now.Sub(r.last).Seconds()))
	r.last = time.Time{}
	ease := func(current, goal float64) float64 {
		v := goal + (current-goal)*math.Exp(-25*dt)
		if math.Abs(v-goal) < 0.2 {
			return goal
		}
		r.last = now
		return v
	}
	if !r.opening.IsZero() {
		if now.Sub(r.opening) < tabResizeTime {
			r.last = now
		} else {
			r.opening = time.Time{}
		}
	}
	if g := &r.guest; !g.start.IsZero() {
		// The next layout drops it once it has collapsed.
		g.progress = tabProgress(now, g.start, tabResizeTime)
		if g.progress < 1 {
			r.last = now
		}
	}
	d := r.drag
	dragging := d != nil && d.moving && active >= 0 && active < len(r.titles)
	if m := r.transition; m != nil {
		m.progress = tabProgress(now, m.start, tabResizeTime)
		if m.progress < 1 {
			r.last = now
		} else {
			// Let layoutTabs settle the reveal using the final extent.
			r.transition = nil
		}
		return
	}
	if dragging && !d.outside {
		speed := r.dragSpeed(mx)
		limit := position(max(0, r.extent-r.view.w))
		if speed < 0 && r.offset > 0 || speed > 0 && r.offset < limit {
			r.offset = max(0, min(limit, r.offset+position(speed*dt)))
			r.last = now
		}
		r.positionDrag(active, mx)
	} else if drop := r.landing; drop != nil && active >= 0 && active < len(r.titles) {
		// Ease the released tab and any final viewport adjustment together,
		// starting at the pointer position and stopping exactly in the slot.
		progress := tabProgress(now, drop.start, tabDropTime)
		r.titles[active].shift = drop.shift * (1 - progress)
		if r.follow {
			r.offset = drop.from + (drop.to-drop.from)*position(progress)
		}
		if progress < 1 {
			r.last = now
		} else {
			r.landing = nil
		}
	} else if d == nil && r.follow && active >= 0 && active < len(r.titles) {
		r.offset = position(ease(float64(r.offset), float64(r.revealOffset(active))))
	}
	for i := range r.titles {
		t := &r.titles[i]
		if i == active && (d != nil || r.landing != nil) {
			continue
		}
		target := 0.0
		if dragging {
			advance := float64(r.titles[active].w - r.profile.overlap)
			switch {
			case i > active && (d.outside || i <= d.to):
				target = -advance
			case !d.outside && i < active && i >= d.to:
				target = advance
			}
		}
		if t.shift != target {
			t.shift = ease(t.shift, target)
		}
	}
}

// Commit once on release so Escape and focus loss leave the session intact.
func (a *app) endTabDrag(commit bool) {
	r := &a.tabRow
	d := r.drag
	if d == nil {
		return
	}
	a.paint = true
	now := time.Now()
	if d.moving && commit && len(r.titles) == len(a.Tabs) && len(a.Tabs) > 0 {
		// The last motion and the release can arrive in the same frame.
		r.positionDrag(a.Active, a.mx)
		if d.to != a.Active {
			moveSlot(a.Tabs, a.Active, d.to)
			r.moveTitle(a.Active, d.to)
			a.Active = d.to
			if a.checkpoint.IsZero() {
				a.checkpoint = now.Add(250 * time.Millisecond)
			}
		}
		r.land(now, a.Active)
	}
	r.drag = nil
	if d.moving || a.Active < len(r.titles) && r.titles[a.Active].shift != 0 {
		r.last = now
	}
}

// Changing slots must preserve each tab's current screen position.
func (r *tabStrip) moveTitle(from, to int) {
	moveSlot(r.titles, from, to)
	x := 0
	for i := range r.titles {
		t := &r.titles[i]
		t.shift += float64(t.x - x)
		t.x = x
		x += t.w - r.profile.overlap
	}
}

func (r *tabStrip) land(now time.Time, active int) {
	shift, to := r.titles[active].shift, position(r.revealOffset(active))
	if shift != 0 || r.offset != to {
		r.landing = &tabLanding{start: now, shift: shift, from: r.offset, to: to}
	}
}

func moveSlot[T any](items []T, from, to int) {
	item := items[from]
	if from < to {
		copy(items[from:to], items[from+1:to+1])
	} else {
		copy(items[to+1:from+1], items[to:from])
	}
	items[to] = item
}
