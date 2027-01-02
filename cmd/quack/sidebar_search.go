package main

import (
	"context"
	"slices"
	"strings"
	"time"
)

func (a *app) searchMode() bool { return a.quick || a.search.text != "" }

// Keep the tree for empty Quick Open until the project has a history.
func (a *app) wantsResults() bool {
	return a.quickSymbols || a.quickCompare || a.search.text != "" || a.quick && len(a.QuickFiles) > 0
}

func (a *app) stopSearch() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.scanning != nil && a.scanning.sidebar {
		a.cancelScan()
	}
	a.output = nil
	a.startSearch = time.Time{}
	if a.sideMotion.pos == &a.resultRow || a.sideMotion.pos == &a.previousResults.resultRow {
		a.sideMotion = wheelMotion{}
	}
	a.resultList = resultList{resultSelect: -1}
	a.paint = true
}
func (a *app) clearSearch() {
	a.stopSymbolIndex()
	a.stopSearch()
	a.previousResults = resultList{}
	a.search = input{}
	a.setSearchFolder("")
	a.quick = false
	a.quickCompare = false
	a.quickSymbols = false
	a.projectReplace.open = false
	a.projectFilter = projectFilter{}
	a.options.Globs = ""
	a.focus = "code"
}
func (a *app) scheduleSearch() {
	if !a.quickSymbols {
		a.stopSymbolIndex()
	}
	if !a.wantsResults() {
		a.previousResults = resultList{}
		a.stopSearch()
		return
	}
	// Keep the last visible rows across successive keystrokes, but take
	// them out of the live results used by Enter, F4 and mouse clicks.
	if a.resultList.hasView() {
		a.previousResults = a.resultList
	}
	if !a.searchBusy() || !a.searchBar.hold {
		a.searchBar = searchScrollbar{hold: true, rows: len(a.entries)}
		if prev := &a.previousResults; prev.hasView() {
			a.searchBar.rows = len(prev.results)
			a.searchBar.footer = prev.searchInfo != ""
		}
	}
	a.stopSearch()
	if a.quick && !a.quickCompare && a.search.text == "" {
		a.runSearch()
		return
	}
	delay := 35 * time.Millisecond
	if a.remote != nil {
		delay = 250 * time.Millisecond
	}
	a.startSearch = time.Now().Add(delay)
}
func (a *app) runSearch() {
	// Count only the search itself, excluding the local or SSH typing delay.
	a.startSearch = time.Time{}
	a.nextSpin = time.Now().Add(100 * time.Millisecond)
	a.spinnerFrame = 0
	if a.quickSymbols {
		a.searchProjectSymbols()
		return
	}
	if a.quick && !a.quickCompare && strings.HasPrefix(a.search.text, "@") {
		a.showSymbols()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.output = make(chan result, 128)
	if a.quick {
		var recent []string
		if !a.quickCompare {
			recent = slices.Clone(a.QuickFiles)
		}
		if a.workspace != nil {
			go searchWorkspace(ctx, a.workspaceQueries(nil, recent), quickPattern(a.search.text), true, false, a.output)
			return
		}
		if a.searchOffline() {
			j := folderQuery{remote: a.remote}
			a.snapshotOffline(&j)
			go j.searchOffline(ctx, quickPattern(a.search.text), true, false, a.output)
			return
		}
		go quickFileSearch(ctx, a.root, quickPattern(a.search.text), a.output, a.remote, recent)
		return
	}
	drafts := map[string]*tree{}
	for _, t := range a.Tabs {
		if a.options.scoped(t.Name) && t.dirty() && a.loadTab(t) == nil {
			// Suppress stale disk results without scanning large binary
			// drafts on each project search. Find still searches this tab.
			if t.doc.binary() {
				drafts[t.Name] = nil
			} else {
				drafts[t.Name] = t.doc.root
			}
		}
	}
	if a.workspace != nil {
		go searchWorkspace(ctx, a.workspaceQueries(drafts, nil), a.search.text, false, false, a.output)
		return
	}
	if a.searchOffline() {
		j := folderQuery{remote: a.remote, drafts: drafts, options: a.options}
		a.snapshotOffline(&j)
		go j.searchOffline(ctx, a.search.text, false, false, a.output)
		return
	}
	go searchProject(ctx, a.root, a.search.text, drafts, a.output, a.remote, a.options)
}
func (a *app) drain() {
	for i := 0; i < 200; i++ {
		select {
		case v, ok := <-a.output:
			a.paint = true
			if !ok {
				if len(a.results) == 0 {
					a.showCurrentResults()
				}
				a.output = nil
				if a.cancel != nil {
					a.cancel()
					a.cancel = nil
				}
				return
			}
			if v.problem != "" {
				a.searchInfo = v.problem
				continue
			}
			if len(a.results) == 0 {
				a.showCurrentResults()
			}
			a.addResult(v)
			if !a.quick {
				a.matchCount++
			}
		default:
			return
		}
	}
}
func (a *app) jump(i int) {
	if i < 0 || i >= len(a.results) {
		return
	}
	if a.results[i].group {
		i++
		if i == len(a.results) {
			return
		}
	}
	v := a.results[i]
	a.resultSelect = i
	if a.quickCompare {
		a.clearSearch()
		a.startCompare(compareSpec{compareFile, v.path})
		return
	}
	if a.quickSymbols {
		a.jumpProjectSymbol(v)
		return
	}
	if a.quick && v.preview != "" {
		if v.path == a.activeName() && a.doc() != nil && a.doc().symbols != nil {
			a.clearSearch()
			a.goTo(jumpTarget{at: v.pos}, a.location())
		} else {
			a.scheduleSearch()
		}
		return
	}
	if a.quick {
		// All file choices, including :line and @symbol, go through openMode.
		defer func() {
			if !a.quick && a.activeName() == v.path && a.current() != nil && !a.current().missing {
				a.QuickFiles = slices.DeleteFunc(a.QuickFiles, func(name string) bool { return name == v.path })
				a.QuickFiles = slices.Insert(a.QuickFiles, 0, strings.Clone(v.path))
				a.QuickFiles = a.QuickFiles[:min(len(a.QuickFiles), recentLimit)]
			}
		}()
	}
	if a.quick && v.path != a.search.text {
		if _, symbol, ok := quickSymbol(a.search.text); ok && symbol != "" {
			a.openFileSymbol(v.path, symbol)
			return
		}
		if _, target, ok := parseLocation(a.search.text); ok && target.line > 0 {
			from := a.location()
			a.openMode(v.path, true)
			if d := a.doc(); d != nil && a.activeName() == v.path {
				if d.binary() {
					a.remember(from)
					a.message("Line numbers require a text file")
				} else {
					a.goTo(target, from)
				}
			}
			return
		}
	}
	defer a.remember(a.location())
	a.openMode(v.path, true)
	d := a.doc()
	if d == nil || a.activeName() != v.path || v.pos < 0 {
		return
	}
	selection := v.selection(a.search.text)
	if !a.searchMatcher().matches(d.root, selection) {
		a.scheduleSearch()
		a.message("Match changed · refreshing")
		return
	}
	if a.handlers == &wrappedEditor && a.deferWrap(selection.Head, nil, nil) {
		a.wrapWork.selection = &selection
		return
	}
	d.rememberSelection()
	d.set(selection)
	if d.binary() {
		a.reveal()
		return
	}
	if d.src.ready != nil && v.pos >= initialPages*pageSize {
		d.pending = v.pos
	}
	a.revealJump(d.root.prefix(v.pos).lines)
}
