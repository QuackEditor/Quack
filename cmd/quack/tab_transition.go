package main

import (
	"math"
	"time"
)

// The session changes immediately. Keep the old widths only for the
// duration of the animation, including tabs that are no longer clickable.
type tabTransition struct {
	start    time.Time
	atEnd    bool
	active   int
	progress float64
	offset   position
	slots    []tabSlot
	before   [2]bool // sides with hidden tabs at the start
	hidden   [2]int  // see tabsHidden
}

type tabSlot struct {
	idx         int
	from, width int
	closing     *tabTitle
}

// Insertions and removals preserve the order of surviving tabs. A drag
// commits its reorder to both slices, so it never starts a second animation.
func (r *tabStrip) syncTitles(tabs []*tab, active int) {
	if r.view.h == 0 || r.swapPreview {
		// Swapping previews is a single frame, even if the first
		// preview was still expanding when the next file was picked.
		r.swapPreview = false
		r.transition, r.last = nil, time.Time{}
		if len(r.titles) != len(tabs) {
			r.titles = make([]tabTitle, len(tabs))
		} else {
			for i, t := range tabs {
				r.titles[i].shift = 0
				if r.titles[i].owner != t {
					r.titles[i] = tabTitle{}
				}
			}
		}
		return
	}
	if len(tabs) == len(r.titles) && (r.transition == nil || r.transition.active == active) {
		i := 0
		for i < len(tabs) && tabs[i] == r.titles[i].owner {
			i++
		}
		if i == len(tabs) {
			return
		}
	}
	index := make(map[*tab]int, len(tabs))
	for i, t := range tabs {
		index[t] = i
	}
	titles := make([]tabTitle, len(tabs))
	m := &tabTransition{
		start: time.Now(), active: active, offset: r.offset,
		atEnd:  r.offset == position(r.extent-r.view.w),
		slots:  make([]tabSlot, 0, max(len(tabs), len(r.titles))),
		before: [2]bool{r.offset > 0, r.offset < position(r.extent-r.view.w)},
	}
	next := 0
	insert := func(end int) {
		for next < end {
			m.slots = append(m.slots, tabSlot{idx: next, from: r.profile.overlap})
			next++
		}
	}
	keep := func(t *tabTitle, w int) {
		// A tab can be closed before its previous drag has landed.
		t.shift = 0
		if i, ok := index[t.owner]; ok {
			insert(i)
			titles[i] = *t
			m.slots = append(m.slots, tabSlot{idx: i, from: w})
			next = i + 1
		} else if w > r.profile.overlap {
			closed := *t
			m.slots = append(m.slots, tabSlot{idx: ^len(m.slots), from: w, closing: &closed})
		}
	}
	if old := r.transition; old != nil {
		// Retarget rapid opens and closes from the last painted frame.
		for _, slot := range old.slots {
			if slot.closing != nil {
				keep(slot.closing, slot.width)
			} else {
				keep(&r.titles[slot.idx], slot.width)
			}
		}
	} else {
		for i := range r.titles {
			keep(&r.titles[i], r.titles[i].w)
		}
	}
	insert(len(tabs))
	r.landing = nil
	r.titles, r.transition, r.last = titles, m, m.start
}

const tabResizeTime = 140 * time.Millisecond

func tabProgress(now, start time.Time, duration time.Duration) float64 {
	t := min(1.0, max(0.0, float64(now.Sub(start))/float64(duration)))
	return t * t * (3 - 2*t)
}

// Compute the reveal against the finished strip, then move the viewport
// and the shared edges of neighboring tabs with the same easing curve.
func (a *app) layoutTransition(m *tabTransition) {
	r := &a.tabRow
	follow := r.follow && r.drag == nil && len(r.titles) > 0
	pinRight := false
	if follow {
		// Scroll throughout the expansion, even before the growing
		// strip reaches the edge of the viewport.
		to := position(r.revealOffset(a.Active))
		pinRight = m.atEnd && to == position(r.extent-r.view.w)
		r.offset = m.offset + (to-m.offset)*position(m.progress)
	}
	// Keep a fade only if it was there before and stays afterwards.
	limit := max(0, r.extent-r.view.w)
	end := clamp(r.offset.pixels(1), 0, limit)
	if follow {
		end = r.revealOffset(a.Active)
	}
	m.hidden = [2]int{end, limit - end}
	for side, before := range m.before {
		if !before {
			m.hidden[side] = 0
		}
	}
	r.extent = 0
	from, to, edge := 0, 0, 0
	for i := range m.slots {
		slot := &m.slots[i]
		from += slot.from - r.profile.overlap
		if slot.closing == nil {
			to += max(0, r.titles[slot.idx].w-r.profile.overlap)
		}
		// Round the shared edge once, even when closing many tabs.
		next := from + int(math.Round(float64(to-from)*m.progress))
		slot.width = next - edge + r.profile.overlap
		edge = next
	}
	if edge > 0 {
		r.extent = edge + r.profile.overlap
	}
	if pinRight {
		// Use the same rounded edge for the strip and its scroll limit.
		r.offset = position(a.tabList().limit())
	} else if !follow {
		a.tabList().bound()
	}
	start := a.tabList().visualOffset()
	x := 0
	for _, slot := range m.slots {
		if slot.width <= r.profile.overlap {
			continue
		}
		if x < start+r.view.w && x+slot.width > start {
			b := box{r.view.x + x - start, tabTop, slot.width, r.view.h - tabTop}
			a.tabs = append(a.tabs, tabArea{b, slot.idx})
		}
		x += slot.width - r.profile.overlap
	}
}
