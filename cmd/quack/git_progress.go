package main

import (
	"context"
	"time"
)

const gitProgressDelay = 100 * time.Millisecond

func gitProgressDeadline() time.Time { return time.Now().Add(gitProgressDelay) }

// Git restores and draft saves share the editor's scan and save UI.
func (a *app) gitScan(work func(context.Context) func()) {
	a.asyncScan(work)
	a.scanning.labelAt = gitProgressDeadline()
}

func (a *app) saveForGit(target *tab, include func(*tab) bool) bool {
	if !a.saveSelected(target, include) {
		return false
	}
	a.saving.labelAt = gitProgressDeadline()
	return true
}

// Poll results first so a ready result always wins over a loading message.
// Each operation owns its deadline. Only the earliest pending one needs to
// shorten the event wait, even when the sidebar and editor load together.
func (a *app) pollGitProgress(now time.Time) {
	var next time.Time
	check := func(at *time.Time) {
		if at.IsZero() {
			return
		}
		if !now.Before(*at) {
			*at = time.Time{}
			a.paint = true
		} else if next.IsZero() || at.Before(next) {
			next = *at
		}
	}
	check(&a.syncUI.labelAt)
	if a.scanning != nil {
		check(&a.scanning.labelAt)
	}
	if a.saving != nil {
		check(&a.saving.labelAt)
	}
	if a.gitJob != nil && a.checkout != nil {
		check(&a.checkoutLabelAt)
	}
	for _, h := range [...]*gitHistory{a.history, a.graph} {
		if h == nil {
			continue
		}
		if h.count != nil && h.total < 0 {
			check(&h.countAt)
		}
		if v := h.inspect; v.busy() {
			check(&v.labelAt)
		}
		if p := h.pending; p != nil {
			if check(&p.labelAt); p.labelAt.IsZero() {
				a.showHistory(h, p)
			}
		} else if h.loading && (h.graph != nil || len(h.rows) == 0) {
			check(&h.labelAt)
		}
	}
	if r := a.review; r != nil && r.loading != nil {
		check(&r.labelAt)
	}
	if p := a.revision; p != nil && (p.old == nil || p.result != nil) {
		check(&p.labelAt)
	}
	a.loading.waitForMerge(a.mergeLoading(), now)
	check(&a.loading.mergeAt)
	if a.tabLoading() {
		check(&a.hold.at)
	} else {
		a.hold.at = time.Time{}
	}
	if a.editorHeld() {
		check(&a.hold.mapAt)
	} else {
		a.hold.mapAt = time.Time{}
	}
	a.nextGitProgress = next
}
