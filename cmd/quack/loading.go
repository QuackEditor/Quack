package main

import "time"

// Visible loading indicators share one animation. Git views wait for their
// gitProgressDeadline and extension panes draw it until the first frame.
type loadingSpinner struct {
	shown bool // in the last frame
	frame int
	next  time.Time

	// A selected merge tab can wait for Git before its conflict is even
	// requested, so its delay covers the whole time the tab is empty.
	merge   bool
	mergeAt time.Time
}

func (a *app) mergeLoading() bool {
	if a.session == nil || a.syncUI.editor != nil || a.gitPreviewOpen() {
		return false
	}
	t := a.current()
	return t.merges() && t.doc == nil
}

// Start the delay once the tab is empty, and forget it when the editor opens.
func (l *loadingSpinner) waitForMerge(loading bool, now time.Time) {
	if loading && !l.merge {
		l.mergeAt = now.Add(gitProgressDelay)
	} else if !loading {
		l.mergeAt = time.Time{}
	}
	l.merge = loading
}

func (a *app) drawLoading(b box) {
	a.loading.shown = true
	a.drawSpinner(b.x+b.w/2, b.y+b.h/2, 2, a.loading.frame)
}

// Everything in the editor shares one center, so the spinner stays in place
// when a commit's heading appears before its diff.
func (a *app) drawEditorLoading() {
	top := a.barHeight()
	a.drawLoading(box{a.Width, top, a.w - a.Width, a.editorBottom() - top})
}

func (a *app) animateLoading(now time.Time) {
	l := &a.loading
	if !l.shown || !a.focused || now.Before(l.next) {
		return
	}
	l.next = now.Add(80 * time.Millisecond)
	l.frame++
	a.paint = true
}
