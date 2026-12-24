package main

import (
	"slices"
	"time"
)

// The editor and its status bar stay as painted while something else loads, so
// quick loads replace it directly instead of flashing an empty pane first.
type editorHold struct {
	start, end int // the quads of the editor and status bar within the last frame
	frame      heldFrame
	at         time.Time // when newly opened content stops waiting
	mapAt      time.Time // when its overview does
	mapWaited  bool      // for the overview now being drawn
}

// The overview can only start once the content is there, so it gets a bit more.
const mapHoldDelay = 100 * time.Millisecond

// A zero time stops waiting for both.
func (h *editorHold) wait(at time.Time) {
	h.at, h.mapAt = at, time.Time{}
	if !at.IsZero() {
		h.mapAt = at.Add(mapHoldDelay)
	}
}

// Glyph coordinates and positions only stay valid while all of this does.
type heldFrame struct {
	atlas, w, h, left, top int
	scale                  scale
	palette                *palette
}

func (a *app) heldFrame() heldFrame {
	return heldFrame{a.atlas, a.w, a.h, a.Width, a.barHeight(), a.scale, a.palette}
}

// Show the code and its overview together. The overview is rasterized on a
// worker, usually within a few milliseconds.
func (a *app) editorHeld() bool {
	return a.contentPending() || !a.hold.mapAt.IsZero() && a.mapPending()
}

// Some layouts replace the overview without opening anything, such as
// switching between Unified and Split. Wait once for each, but never while
// typing, which can end a comparison.
func (a *app) waitForMap(now time.Time) {
	h := &a.hold
	if !a.mapPending() {
		h.mapWaited = false
		return
	}
	if !h.mapWaited && h.mapAt.IsZero() && now.Sub(a.mapDocument().lastType) > time.Second {
		h.mapAt = now.Add(mapHoldDelay)
	}
	h.mapWaited = true
}

func (a *app) mapPending() bool {
	return a.session != nil && a.mapDocument() != nil && a.mapWidth() > 0 && !a.mapReady()
}

// Each Git preview has its own deadline, cleared by pollGitProgress.
func (a *app) contentPending() bool {
	if a.session == nil {
		return false
	}
	if p := a.revision; p != nil {
		return p.old == nil && !p.labelAt.IsZero()
	}
	if r := a.review; r != nil {
		return r.loading != nil && !r.labelAt.IsZero()
	}
	if v := a.inspection(); v != nil {
		return v.busy() && !v.labelAt.IsZero()
	}
	if a.hold.at.IsZero() {
		return false
	}
	t := a.current()
	if t == nil {
		return false
	}
	if t.doc == nil {
		return t.download != nil
	}
	return a.comparisonPending(t.doc)
}

// Whether a file just opened from Changes is about to show its comparison.
func (a *app) comparisonPending(d *document) bool {
	if a.gitView == nil || a.comparison != nil || a.prefs.GitGutter || d.binary() {
		return false
	}
	if d.src.ready != nil {
		return d.src.size <= maxDiffBytes && a.git.mark(a.activeName()).unstaged
	}
	g, key := &a.changes, a.diffKey()
	return key.split && (key != g.diffKey || g.result != nil || !g.due.IsZero())
}

// Without a pending load, the deadline would only cause an extra frame.
func (a *app) tabLoading() bool {
	if a.hold.at.IsZero() {
		return false
	}
	t := a.current()
	return t != nil && t.doc != nil && t.doc.src.ready != nil || a.contentPending()
}

// The list still has the last frame until something is painted over it.
func (a *app) heldEditor() []quad {
	h := &a.hold
	if h.end == 0 || h.end > cap(a.list) || !a.editorHeld() {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(a.list[:h.end][h.start:]), func(q quad) bool {
		return q.u == -3 // the caret belongs to the previous document
	})
}

func (a *app) drawEditor(held []quad) {
	h, frame := &a.hold, a.heldFrame()
	start := len(a.list)
	if len(held) > 0 && h.frame == frame {
		a.blame.hits = a.blame.hits[:0]
		a.list = append(a.list, held...)
	} else if a.compactReview() {
		a.drawReview()
		a.drawStatus()
	} else {
		a.codeView()
		a.drawStatus()
	}
	h.start, h.end, h.frame = start, len(a.list), frame
}
