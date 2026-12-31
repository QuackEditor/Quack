package main

import (
	"cmp"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

type resultList struct {
	results      []result
	resultSelect int
	resultRow    position
	quickResults bool
	resultQuery  string
	matchCount   int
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
	return r.quickResults || r.resultQuery != ""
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
// the query with the rows so the next keystroke doesn't recolor them.
func (a *app) showCurrentResults() {
	if a.sideMotion.pos == &a.previousResults.resultRow {
		a.sideMotion = wheelMotion{}
	}
	a.previousResults = resultList{}
	a.quickResults = a.quick
	if a.quick {
		a.resultQuery = strings.ToLower(quickPattern(a.search.text))
	} else {
		a.resultQuery = a.search.text
	}
}

// Order paths like a sorted folder walk: a folder's contents stay together,
// before any longer sibling name such as a-b after a.
func comparePaths(a, b string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] == b[i] {
			continue
		}
		if os.IsPathSeparator(a[i]) {
			return -1
		}
		if os.IsPathSeparator(b[i]) {
			return 1
		}
		return cmp.Compare(a[i], b[i])
	}
	return cmp.Compare(len(a), len(b))
}

// Files on disk arrive in order. Drafts, very large files and tracked files
// in ignored folders are searched separately and need to be moved in place.
func (a *app) addResult(v result) {
	// Keep the language server's relevance order, including multiple
	// declarations in one file. Quick Open ranks filenames instead.
	if a.quickSymbols {
		a.results = append(a.results, v)
		if a.resultSelect < 0 {
			a.resultSelect = 0
		}
		return
	}
	first := 1
	if a.quick {
		first = 0
	}
	at := len(a.results)
	after := func(i int) bool { return comparePaths(a.results[i].path, v.path) > 0 }
	if a.quick {
		rank := v.quickRank(a.resultQuery)
		after = func(i int) bool {
			d := a.results[i].quickRank(a.resultQuery) - rank
			return d > 0 || d == 0 && comparePaths(a.results[i].path, v.path) > 0
		}
	}
	if at > 0 && after(at-1) {
		at = sort.Search(at, after)
	}
	rows := []result{v}
	if !a.quick && (at == 0 || a.results[at-1].path != v.path) {
		rows = []result{{group: true, path: v.path}, v}
	}
	a.results = slices.Insert(a.results, at, rows...)
	// Enter opens the top result, unless another one was selected.
	if a.resultSelect < 0 {
		a.resultSelect = first
	} else if a.resultSelect >= at && a.resultSelect != first {
		a.resultSelect += len(rows)
	}
	// A late recent file displaces the lowest ranked result.
	if a.quick && len(a.results) > maxResults {
		a.results = a.results[:maxResults]
		a.resultSelect = min(a.resultSelect, maxResults-1)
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

func (a *app) drawSearchSpinner(x, y int) { a.drawSpinner(x, y, 1, a.spinnerFrame) }

// One cached dot mask, with a fading trail rotating clockwise. The ring is
// 14 pixels wide at size 1.
func (a *app) drawSpinner(x, y, size, frame int) {
	ring := [...][2]int{{0, -6}, {3, -5}, {5, -3}, {6, 0}, {5, 3}, {3, 5}, {0, 6}, {-3, 5}, {-5, 3}, {-6, 0}, {-5, -3}, {-3, -5}}
	b := a.disk(size)
	for i, offset := range ring {
		age := (frame%len(ring) + len(ring) - i) % len(ring)
		a.emit(a.drawX(x+size*offset[0])-b.w/2, a.drawY(y+size*offset[1])-b.h/2, b.w, b.h, b.x, b.y, a.blue.opacity(uint8(255-19*age)))
	}
}
