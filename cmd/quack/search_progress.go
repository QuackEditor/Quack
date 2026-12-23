package main

import (
	"strings"
	"time"
)

type resultList struct {
	results      []result
	resultSelect int
	resultRow    position
	quickResults bool
	quickQuery   string
	matchCount   int
	resultMatch  matcher
	searchInfo   string
}

// Keep the last settled scrollbar across batches, even when another
// keystroke interrupts a search. The list itself always uses live bounds.
type searchScrollbar struct {
	rows         int
	hold, footer bool
}

func (a *app) sidebarScrollbar(s scrollList) scrollList {
	if a.searchBar.hold && a.searchBusy() && a.sidebarResults() != nil && *s.pos == 0 {
		s.count = a.searchBar.rows
	}
	return s
}

// A completed query with no matches is still a view worth keeping.
func (r *resultList) hasView() bool {
	return r.quickResults || r.resultMatch.query != ""
}

func (a *app) searchBusy() bool {
	return !a.startSearch.IsZero() || a.searchRunning()
}

func (a *app) searchRunning() bool {
	return a.output != nil || a.scanning != nil && a.scanning.sidebar
}

// While waiting for the first hit, keep the old scroll position and
// selection on screen. A nil view means the ordinary file tree.
func (a *app) sidebarResults() *resultList {
	if !a.wantsResults() {
		return nil
	}
	if len(a.results) == 0 && a.searchBusy() {
		if a.previousResults.hasView() {
			return &a.previousResults
		}
		return nil
	}
	return &a.resultList
}

// Switch on the first hit, or on completion for an empty search. Keep
// the matcher with the rows so the next keystroke doesn't recolor them.
func (a *app) showCurrentResults() {
	if a.sideMotion.pos == &a.previousResults.resultRow {
		a.sideMotion = wheelMotion{}
	}
	a.previousResults = resultList{}
	a.quickResults = a.quick
	if a.quick {
		a.quickQuery = strings.ToLower(quickPattern(a.search.text))
	} else {
		a.resultMatch = a.textMatcher(a.search.text)
	}
}

func (a *app) hoverSearchClear() bool {
	return a.clearBox().has(a.mx, a.my) && a.drag == "" && !a.popupOpen()
}

func (a *app) animateSearch(now time.Time) {
	if !a.searchRunning() || !a.focused || a.settings != nil || !now.After(a.nextSpin) || a.hoverSearchClear() {
		return
	}
	a.nextSpin = now.Add(80 * time.Millisecond)
	a.spinnerFrame++
	a.paint = true
}

// One cached dot mask, with a fading trail rotating clockwise.
func (a *app) drawSearchSpinner(x, y int) {
	ring := [...][2]int{{0, -6}, {3, -5}, {5, -3}, {6, 0}, {5, 3}, {3, 5}, {0, 6}, {-3, 5}, {-5, 3}, {-6, 0}, {-5, -3}, {-3, -5}}
	b := a.disk(1)
	for i, offset := range ring {
		age := (a.spinnerFrame + len(ring) - i) % len(ring)
		a.emit(a.drawX(x+offset[0])-b.w/2, a.drawY(y+offset[1])-b.h/2, b.w, b.h, b.x, b.y, a.blue.opacity(uint8(255-19*age)))
	}
}
