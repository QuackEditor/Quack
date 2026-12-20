package main

import (
	"context"
	"testing"
	"time"
)

func TestSearchKeepsSidebarUntilFirstHit(t *testing.T) {
	for _, quick := range []bool{false, true} {
		a := previewApp(t)
		a.focus, a.quick = "search", quick
		a.search.set("a")
		a.scheduleSearch()
		if !a.searchBusy() || a.sidebarResults() != nil || a.sidebarList().pos != &a.TreeRow {
			t.Fatal("tree disappeared during debounce", quick)
		}

		a.startSearch = time.Time{}
		a.output = make(chan result, 2)
		a.drain()
		if a.sidebarResults() != nil || a.sidebarList().count != len(a.entries) {
			t.Fatal("empty worker cleared tree")
		}
		a.output <- result{path: "a.go", pos: -1}
		a.drain()
		if !a.searchBusy() || a.sidebarResults() != &a.resultList || len(a.results) == 0 {
			t.Fatal("first result not visible during streaming")
		}
		close(a.output)
		a.drain()
		if a.searchBusy() {
			t.Fatal("spinner after completion")
		}

		a.resultRow = 1
		a.search.set("ab")
		a.scheduleSearch()
		a.search.set("abc")
		a.scheduleSearch()
		view := a.sidebarResults()
		if view == nil || view.resultRow != 1 || view.results[0].path != "a.go" || len(a.results) != 0 {
			t.Fatal("lost preview or exposed stale results")
		}
		if view.quickResults != quick || !quick && view.resultMatch.query != "a" {
			t.Fatal("changed the previous results' formatting")
		}
		press(a, "Return", 0)
		if a.current() != nil {
			t.Fatal("Enter opened a stale result")
		}
		a.startSearch = time.Time{}
		a.output = make(chan result)
		close(a.output)
		a.drain()
		if a.searchBusy() || a.sidebarResults() != &a.resultList || a.sidebarList().count != 0 || a.previousResults.results != nil {
			t.Fatal("empty response should show no matches")
		}
		a.search.set("abcd")
		a.scheduleSearch()
		if a.sidebarResults() != &a.previousResults || a.sidebarList().count != 0 {
			t.Fatal("tree flashed between empty results")
		}
	}
}

func TestClearRunningSearch(t *testing.T) {
	for _, quick := range []bool{false, true} {
		a := previewApp(t)
		a.focus, a.quick = "search", quick
		a.search.set("foo")
		a.options.Folder = "src"
		a.results = []result{{path: "a.go"}}
		a.showCurrentResults()
		a.scheduleSearch()
		ctx, cancel := context.WithCancel(context.Background())
		a.cancel = cancel
		a.startSearch = time.Time{}
		pending := make(chan result, 1)
		a.output = pending
		b := a.clearBox()
		x, y := b.x+b.w/2, b.y+b.h/2
		a.mouse(event{kind: evMouse, x: x, y: y})
		if !a.hoverSearchClear() {
			t.Fatal("missing hover")
		}
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		if !a.searchBusy() {
			t.Fatal("press alone cancelled search")
		}
		a.mouse(event{kind: evUp, x: x, y: y, button: 1})
		if ctx.Err() == nil || a.searchBusy() || a.searchMode() || a.options.Folder != "" || a.previousResults.results != nil {
			t.Fatal("clear did not cancel and reset", quick)
		}
		pending <- result{path: "stale.go"}
		a.drain()
		if len(a.results) != 0 || a.sidebarList().pos != &a.TreeRow {
			t.Fatal("late result after clear")
		}
	}
}

func TestSearchSpinnerFrames(t *testing.T) {
	a := scrollApp()
	a.focused = true
	a.quick = true
	now := time.Now()
	a.scheduleSearch()
	a.paint = false
	a.animateSearch(now)
	if !a.paint {
		t.Fatal("missing spinner")
	}
	a.paint = false
	a.animateSearch(now.Add(time.Millisecond))
	if a.paint {
		t.Fatal("redrew too soon")
	}
	b := a.clearBox()
	a.mx, a.my = b.x+1, b.y+1
	a.animateSearch(now.Add(time.Second))
	if a.paint {
		t.Fatal("animated under hover")
	}
	a.mx = 0
	a.animateSearch(now.Add(2 * time.Second))
	if !a.paint {
		t.Fatal("did not resume")
	}
	a.clearSearch()
	a.paint = false
	a.animateSearch(now.Add(3 * time.Second))
	if a.paint || a.searchBusy() {
		t.Fatal("animated after clear")
	}
}

func TestCancelSidebarSymbolScan(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.quick = true
	a.search.set("@go")
	ctx, cancel := context.WithCancel(context.Background())
	a.scanning = &fileScan{cancel: cancel, sidebar: true}
	if !a.searchBusy() {
		t.Fatal("missing symbol spinner")
	}
	a.clearSearch()
	if ctx.Err() == nil || a.scanning != nil || a.searchBusy() {
		t.Fatal("symbol scan still running")
	}
}
