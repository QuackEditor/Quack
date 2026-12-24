package main

import (
	"slices"
	"time"
)

// The editor keeps its last painted content while something else loads, so
// quick loads replace it directly instead of flashing an empty pane first.
type editorHold struct {
	start, end int // the editor's quads within the last frame
	frame      heldFrame
	at         time.Time // when a newly shown tab stops waiting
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

// Each Git preview has its own deadline, cleared by pollGitProgress.
func (a *app) editorHeld() bool {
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
	return t != nil && t.doc != nil && t.doc.src.ready != nil || a.editorHeld()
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
	} else {
		a.codeView()
	}
	h.start, h.end, h.frame = start, len(a.list), frame
}
