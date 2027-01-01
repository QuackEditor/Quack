package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSearchScrollbarAcrossBatches(t *testing.T) {
	for _, quick := range []bool{false, true} {
		a := scrollApp()
		a.h = 800
		a.quick = quick
		a.search.set("a")
		a.scheduleSearch()
		geometry := func() [3]int {
			s := a.sidebarList()
			y, h := a.sidebarScrollbar(s).thumb()
			return [3]int{y, h, a.sidebarTrack(s).h}
		}
		tree := geometry()
		if tree[1] == 0 {
			t.Fatal("expected a scrollable tree")
		}
		start := func() {
			a.startSearch = time.Time{}
			a.output = make(chan result, 200)
			a.output <- result{path: "a.go"}
			a.drain()
		}
		start()
		if a.sidebarList().limit() != 0 || geometry() != tree {
			t.Fatal("first hit changed the thumb or created phantom rows", quick)
		}
		a.search.set("ab")
		a.scheduleSearch()
		if geometry() != tree {
			t.Fatal("interrupted batch replaced the thumb", quick)
		}
		start()
		for i := 0; i < 180; i++ {
			a.output <- result{path: "ab.go"}
		}
		a.drain()
		if a.sidebarList().limit() == 0 || geometry() != tree {
			t.Fatal("batch resized the thumb or prevented scrolling", quick)
		}
		if !quick {
			a.output <- result{problem: "First 3,000 matches · refine search"}
		}
		close(a.output)
		a.drain()
		settled := geometry()
		if settled == tree || settled[1] == 0 {
			t.Fatal("completed results did not resize the thumb", quick)
		}
		a.search.set("abc")
		a.scheduleSearch()
		if geometry() != settled {
			t.Fatal("debounce moved the scrollbar", quick)
		}
		start()
		if geometry() != settled {
			t.Fatal("new results lost the previous scrollbar or footer space", quick)
		}
		close(a.output)
		a.drain()
		if geometry()[1] != 0 || geometry()[2] != 0 {
			t.Fatal("scrollbar remained for one match", quick)
		}
	}
}

func TestScrollDuringSearchUsesLiveBounds(t *testing.T) {
	for _, drag := range []bool{false, true} {
		a := scrollApp()
		a.h = 800
		a.quick = true
		a.search.set("a")
		a.scheduleSearch()
		a.startSearch = time.Time{}
		a.output = make(chan result, 60)
		for i := 0; i < 60; i++ {
			a.output <- result{path: "a.go"}
		}
		a.drain()
		s := a.sidebarList()
		if drag {
			a.mouse(event{kind: evDown, x: a.Width - 7, y: s.top() + 20, button: 1})
		} else {
			a.scroll(event{x: 10, y: s.top() + 20, dy: -1})
		}
		if a.sidebarScrollbar(s).count != 60 || !a.searchBusy() {
			t.Fatal("scrolling did not release the held thumb", drag)
		}
	}
}

func TestEmptyQuickOpenKeepsTree(t *testing.T) {
	a := scrollApp()
	a.TreeRow, a.treeSelect = 12.5, 14
	press(a, "P", ctrl)
	checkTree := func() {
		t.Helper()
		if !a.quick || a.focus != "search" || a.search.text != "" || a.clearBox().w == 0 {
			t.Fatal("lost Quick Open input")
		}
		if a.searchBusy() || a.sidebarResults() != nil || a.previousResults.hasView() || len(a.results) != 0 {
			t.Fatal("empty Quick Open retained a search")
		}
		if s := a.sidebarList(); s.pos != &a.TreeRow || s.count != len(a.entries) || a.TreeRow != 12.5 || a.treeSelect != 14 {
			t.Fatal("tree position or selection changed")
		}
	}
	checkTree()
	a.typed("f")
	if !a.searchBusy() {
		t.Fatal("typing did not start Quick Open")
	}
	a.startSearch = time.Time{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pending := make(chan result, 1)
	a.cancel, a.output = cancel, pending
	pending <- result{path: "file", pos: -1}
	a.drain()
	if a.sidebarResults() != &a.resultList {
		t.Fatal("first match did not replace the tree")
	}
	press(a, "Backspace", 0)
	if ctx.Err() == nil {
		t.Fatal("clearing the query left the file listing running")
	}
	pending <- result{path: "late", pos: -1}
	a.drain()
	checkTree()
	press(a, "Escape", 0)
	if a.quick || a.focus != "code" {
		t.Fatal("Escape did not dismiss empty Quick Open")
	}
}

func TestEmptyQuickOpenTreeClick(t *testing.T) {
	a := previewApp(t)
	press(a, "P", ctrl)
	s := a.sidebarList()
	a.mouse(event{kind: evDown, button: 1, x: 65, y: s.origin() + s.stride/2})
	if a.activeName() != "a.go" || a.quick {
		t.Fatal("click did not open the first tree entry")
	}
}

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
		if view.quickResults != quick || view.resultQuery != "a" {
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
		if ctx.Err() == nil || a.searchBusy() || a.searchMode() || a.options.Folder != "" || a.previousResults.results != nil {
			t.Fatal("clear did not cancel and reset", quick)
		}
		a.mouse(event{kind: evUp, x: x, y: y, button: 1})
		pending <- result{path: "stale.go"}
		a.drain()
		if len(a.results) != 0 || a.sidebarList().pos != &a.TreeRow {
			t.Fatal("late result after clear")
		}
	}
}

func TestSearchSpinnerFrames(t *testing.T) {
	a := previewApp(t)
	a.focused = true
	a.quick = true
	a.search.set("a")
	a.scheduleSearch()
	a.paint = false
	a.animateSearch(a.startSearch.Add(time.Second))
	if a.paint || a.searchRunning() {
		t.Fatal("animated during the typing delay")
	}
	start := time.Now()
	a.runSearch()
	defer a.clearSearch()
	if a.nextSpin.Before(start.Add(100*time.Millisecond)) || a.nextSpin.After(time.Now().Add(100*time.Millisecond)) {
		t.Fatal("spinner delay should be 100 ms from search start")
	}
	a.animateSearch(a.nextSpin)
	if a.paint || a.spinnerFrame != 0 {
		t.Fatal("spinner appeared within the first 100 ms")
	}
	now := a.nextSpin.Add(time.Millisecond)
	a.animateSearch(now)
	if !a.paint || a.spinnerFrame == 0 {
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
	a.scheduleSearch()
	a.runSearch()
	if a.spinnerFrame != 0 {
		t.Fatal("new query inherited the previous spinner")
	}
	for range a.output {
	}
	a.drain()
	a.paint = false
	a.animateSearch(a.nextSpin.Add(time.Second))
	if a.paint || a.spinnerFrame != 0 {
		t.Fatal("fast search flashed a spinner after completion")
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

func TestResultsKeepPathOrder(t *testing.T) {
	want := []string{"a.go", "a/b.go", "a/c/d.go", "a-b.go", "b.go", "z.go"}
	want = sortedPaths(map[string]int{want[0]: 0, want[1]: 0, want[2]: 0, want[3]: 0, want[4]: 0, want[5]: 0})
	if !slices.Equal(want, []string{"a/b.go", "a/c/d.go", "a-b.go", "a.go", "b.go", "z.go"}) {
		t.Fatal("folder split by a longer sibling name", want)
	}
	for _, quick := range []bool{false, true} {
		a := scrollApp()
		a.quick, a.resultSelect = quick, -1
		a.search.set("a")
		add := func(names ...string) {
			for _, name := range names {
				a.addResult(result{path: name, pos: 1})
				a.addResult(result{path: name, pos: 2})
			}
		}
		add("b.go")
		top := a.resultSelect
		add("a/c/d.go")
		if v := a.results[a.resultSelect]; a.resultSelect != top || v.group || v.path != "a/c/d.go" {
			t.Fatal("top result isn't selected", quick, a.resultSelect)
		}
		a.resultSelect = len(a.results) - 1
		add("z.go", "a.go", "a/b.go", "a-b.go")
		if v := a.results[a.resultSelect]; v.path != "b.go" || v.pos != 2 {
			t.Fatal("selection moved to another result", quick, v)
		}
		var got []string
		for i, v := range a.results {
			if v.group {
				if quick || a.results[i+1].path != v.path || a.results[i+1].group {
					t.Fatal("misplaced heading", a.results)
				}
				got = append(got, v.path)
			} else if v.pos == 1 {
				if quick {
					got = append(got, v.path)
				}
				if a.results[i+1].path != v.path || a.results[i+1].pos != 2 {
					t.Fatal("matches in a file changed order", a.results)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Fatal(quick, got)
		}
	}
}

func TestSearchExcerptKeepsMatchInNarrowSidebar(t *testing.T) {
	p := painter{palette: &themes[0], scale: 1, clip: box{w: 200, h: 24}}
	p.small.glyphs = make(map[rune]glyph)
	for _, r := range "beforeHITafter…" {
		p.small.glyphs[r] = glyph{at: box{x: int(r), w: 8, h: 10}, advance: 8}
	}
	for columns, want := range map[int]string{3: "HIT", 7: "…HITaf…", 9: "…eHITaft…", 14: "beforeHITafter"} {
		p.list = nil
		p.drawExcerpt(result{preview: "beforeHITafter", previewAt: 6, length: 3}, 0, 8, columns*8, replacementPreview{})
		var got []rune
		for _, q := range p.list {
			got = append(got, rune(q.u))
		}
		if string(got) != want {
			t.Errorf("%d columns: got %q, want %q", columns, string(got), want)
		}
	}
}

func TestProjectSearchOrderIsStable(t *testing.T) {
	root := t.TempDir()
	var names []string
	for i := 0; i < 80; i++ {
		name := filepath.Join(fmt.Sprintf("dir%d", i%9), fmt.Sprintf("file%d.txt", i))
		must(t, os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0755))
		// More than maxResults in total, so the limit has to pick files.
		must(t, os.WriteFile(filepath.Join(root, name), []byte(strings.Repeat("needle\n", 60)), 0644))
		names = append(names, name)
	}
	slices.SortFunc(names, comparePaths)
	paths := func(search func(chan<- result)) []string {
		out := make(chan result)
		go search(out)
		var got []string
		for v := range out {
			if v.path != "" && (len(got) == 0 || got[len(got)-1] != v.path) {
				got = append(got, v.path)
			}
		}
		return got
	}
	for i := 0; i < 5; i++ {
		got := paths(func(out chan<- result) { projectSearch(context.Background(), root, "needle", nil, out) })
		if !slices.Equal(got, names[:maxResults/60]) {
			t.Fatal("project search", got)
		}
		got = paths(func(out chan<- result) { quickSearch(context.Background(), root, "file", out, nil) })
		if !slices.Equal(got, names) {
			t.Fatal("quick open", got)
		}
	}
}

func TestProjectSearchRepeatedMatch(t *testing.T) {
	const line = "   🦆 hit\thit"
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "saved"), []byte(line), 0600))
	out := make(chan result)
	go projectSearch(context.Background(), root, "hit", map[string]*tree{"draft": tiny(line)}, out)
	seen := make(map[string]int)
	for r := range out {
		before, hit, after := r.excerptParts()
		if hit != "hit" || before+hit+after != "🦆 hit hit" || len(before) != len("🦆 ")+seen[r.path]*4 {
			t.Fatalf("incorrect repeated match: %+v", r)
		}
		seen[r.path]++
	}
	if seen["draft"] != 2 || seen["saved"] != 2 {
		t.Fatal(seen)
	}
}

func TestQuickOpenProjectHistory(t *testing.T) {
	a := previewApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "go.txt"), []byte("prefix"), 0600))
	must(t, os.WriteFile(filepath.Join(a.root, "garden.out"), []byte("fuzzy"), 0600))
	search := func(query string, want ...string) {
		t.Helper()
		press(a, "P", ctrl)
		if query != "" {
			a.typed(query)
		}
		if !a.startSearch.IsZero() {
			a.runSearch()
		}
		deadline := time.Now().Add(5 * time.Second)
		for a.searchBusy() {
			a.drain()
			if time.Now().After(deadline) {
				t.Fatal("Quick Open timed out")
			}
			time.Sleep(time.Millisecond)
		}
		var got []string
		for _, v := range a.results {
			got = append(got, v.path)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%q: got %v, want %v", query, got, want)
		}
	}
	search("d.go", "d.go")
	press(a, "Return", 0)
	search("garden.out", "garden.out")
	press(a, "Return", 0)
	search("", "garden.out", "d.go")
	press(a, "Down", 0)
	press(a, "Return", 0)
	must(t, a.persist())
	root := a.root
	a.session.close()
	var err error
	a.session, err = openSession(root)
	must(t, err)
	search("", "d.go", "garden.out")
	a.clearSearch()
	search("go", "d.go", "garden.out", "go.txt", "a.go", "b.go", "c.go")
	a.clearSearch()
	must(t, os.Remove(filepath.Join(root, "garden.out")))
	search("", "d.go")
	a.clearSearch()
	must(t, a.session.rename("d.go", "new.go", a.prefs))
	search("", "new.go")
	other, err := openSession(t.TempDir())
	must(t, err)
	defer other.close()
	if len(other.QuickFiles) != 0 {
		t.Fatal("history crossed projects")
	}
}
