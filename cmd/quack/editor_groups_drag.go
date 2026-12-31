package main

import (
	"slices"
	"time"
)

// An incoming tab borrows a final slot in the destination's visual strip.
// Its actual group and view stay unchanged until release. If the file is
// already open there, drag that existing slot instead of showing it twice.
func (g *editorGroup) dragSlot(t *tab) int {
	if i := slices.Index(g.tabs, t); i >= 0 {
		return i
	}
	return len(g.tabs)
}

func (a *app) layoutGroupTitles(g *editorGroup) {
	r := &g.row
	r.profile = a.tabRow.profile
	count := len(g.tabs)
	if r.drag != nil && g.dragSlot(a.groups.drag.tab) == count {
		count++
	}
	if g.atlas != a.atlas {
		r.titles = nil
		g.atlas = a.atlas
	}
	if len(r.titles) > count {
		clear(r.titles[count:])
	}
	r.titles = slices.Grow(r.titles[:0], count)[:count]
	r.extent = 0
	for i := range r.titles {
		var t *tab
		if i < len(g.tabs) {
			t = g.tabs[i]
		} else {
			t = a.groups.drag.tab
		}
		title := &r.titles[i]
		if title.owner != t {
			*title = tabTitle{}
		}
		a.measureTab(title, t, r.view.w)
		title.x = max(0, r.extent-r.profile.overlap)
		r.extent = title.x + title.w
		if t == g.selected && g.reveal && r.drag == nil {
			r.offset = position(clamp(r.offset.pixels(1), r.extent-r.view.w, title.x))
			r.landing = nil
		}
	}
	g.reveal = false
	r.offset = max(0, min(r.offset, position(r.extent-r.view.w)))
}

func (gs *editorGroups) animateRows(now time.Time, mx int) {
	gs.animating = false
	gs.root.each(func(g *editorGroup) {
		r := &g.row
		if r.last.IsZero() {
			return
		}
		active := slices.Index(g.tabs, g.selected)
		if r.drag != nil {
			active = g.dragSlot(gs.drag.tab)
		}
		r.animate(now, active, mx)
		if r.landing == nil {
			r.follow = false
		}
		gs.animating = gs.animating || !r.last.IsZero()
	})
}

func (g *editorGroup) releaseRow(now time.Time) {
	r := &g.row
	r.drag = nil
	r.last = now
	if len(r.titles) > len(g.tabs) {
		r.titles = slices.Delete(r.titles, len(g.tabs), len(r.titles))
	}
}

// Switch the preview immediately on motion, including when a move and
// release arrive in one frame. Only the snapped strip may auto-scroll.
func (a *app) trackGroupDrag(drop groupDrop) {
	gs := a.groups
	d := gs.drag
	now := time.Now()
	gs.animating = true
	var over *editorGroup
	if drop.row {
		over = drop.to
	}
	if d.over != nil && d.over != d.from && d.over != over {
		d.over.releaseRow(now)
	}
	d.over = over
	source := &d.from.row
	if source.drag == nil {
		source.landing = nil
		source.drag = &tabDrag{press: d.x, grab: d.grab, moving: true}
	}
	source.drag.outside = over != d.from
	if source.last.IsZero() {
		source.last = now
	}
	if over == nil {
		return
	}
	r := &over.row
	if r.drag == nil {
		r.landing = nil
		r.drag = &tabDrag{press: r.view.x + d.grab, grab: d.grab, moving: true}
		a.layoutGroupTitles(over)
	}
	if r.last.IsZero() {
		r.last = now
	}
	i := over.dragSlot(d.tab)
	if i < len(r.titles) {
		r.positionDrag(i, a.mx)
	}
}

func (a *app) finishGroupDrag(drop groupDrop) {
	gs := a.groups
	d := gs.drag
	if d == nil || !d.moving {
		gs.drag = nil
		return
	}
	a.trackGroupDrag(drop)
	now := time.Now()
	gs.drag = nil
	if d.from != d.over {
		d.from.releaseRow(now)
	}
	if drop.area.w == 0 || d.tab.doc == nil || !slices.Contains(d.from.tabs, d.tab) {
		if d.over != nil {
			d.over.releaseRow(now)
		}
		d.from.reveal = true
		return
	}
	if drop.row {
		r := &drop.to.row
		i := drop.to.dragSlot(d.tab)
		if i >= len(r.titles) || r.titles[i].owner != d.tab {
			drop.to.releaseRow(now)
			return
		}
		drop.at = r.drag.to
		r.drag, r.last, r.follow = nil, now, true
		r.moveTitle(i, drop.at)
		r.land(now, drop.at)
	}
	// On a quick release the neighboring tabs may still be closing the
	// source gap. Keep their in-flight positions as the file moves out.
	if d.from != d.over && len(d.from.tabs) > 1 {
		r := &d.from.row
		i := d.from.dragSlot(d.tab)
		if i < len(r.titles) && r.titles[i].owner == d.tab {
			r.moveTitle(i, len(r.titles)-1)
		}
	}
	a.dropGroupTab(d, drop)
	if drop.row {
		drop.to.reveal = false
	}
}

// Reuse the actual tab face, filename, icon and draft indicators. Leave
// the grab point under the pointer while the tab floats above the editor.
func (a *app) drawTabGhost() {
	var title tabTitle
	var grab, grabY int
	if d := a.tabRow.drag; d != nil && d.outside && a.Active < len(a.tabRow.titles) {
		title, grab, grabY = a.tabRow.titles[a.Active], d.grab, d.grabY
	} else if a.groups != nil && a.groups.drag != nil {
		d := a.groups.drag
		if !d.moving || d.over != nil {
			return
		}
		title, grab, grabY = d.title, d.grab, d.grabY
	} else {
		return
	}
	if title.owner == nil || title.w == 0 {
		return
	}
	a.clipWindow()
	b := box{a.mx - grab, a.my - grabY, title.w, a.barHeight() - tabTop}
	a.shadow(b)
	a.paintFileTab(tabArea{box: b}, title, tabLook{selected: true, ghost: true})
	a.bottomLine(b.x, b.y+b.h, b.w, a.blue.opacity(100))
}
