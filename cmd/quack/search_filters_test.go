package main

import "testing"

func TestProjectSearchInlineFilter(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "needle", "b.js": "needle"})
	a.Width = 175 // Leave room for the toggle even when the arrows won't fit.
	a.focus = "search"
	a.search.set("needle")
	a.scheduleSearch()
	settleWorld(t, a)
	button := a.globButton()
	click := func() { clickAt(a, button.x+8, button.y+6) }
	click()
	field, _ := a.filterRow()
	if a.picker != nil || a.focus != filterFocus || a.globButton() != button || field.y < button.y+button.h {
		t.Fatal("filter should open under the toggle", a.focus, button, field)
	}
	typeKeys(a, "*.go")
	settleWorld(t, a)
	if a.search.text != "needle" || a.matchCount != 1 || a.results[0].path != "a.go" {
		t.Fatal("live filtering", a.search.text, a.options.Globs, a.matchCount)
	}
	click()
	if a.projectFilter.open || a.options.Globs != "*.go" || a.focus != "search" {
		t.Fatal("folded filter", a.focus, a.options.Globs)
	}
	click()
	typeKeys(a, "*.js")
	settleWorld(t, a)
	if a.matchCount != 1 || a.results[0].path != "b.js" {
		t.Fatal("edited filter", a.options.Globs, a.matchCount)
	}
	_, clear := a.filterRow()
	clickAt(a, clear.x+4, clear.y+4)
	settleWorld(t, a)
	if a.matchCount != 2 || a.options.Globs != "" || a.focus != filterFocus {
		t.Fatal("clear filter", a.focus, a.options.Globs, a.matchCount)
	}
	press(a, "Escape", 0)
	if a.projectFilter.open || a.search.text != "needle" {
		t.Fatal("escape cleared the search")
	}
}

func TestProjectSearchFilterWithReplace(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "needle"})
	a.editGlobs()
	if field, _ := a.filterRow(); field.w <= 0 || a.focus != filterFocus {
		t.Fatal("filter before entering a query", field, a.focus)
	}
	typeKeys(a, "*.go")
	press(a, "Return", 0)
	typeKeys(a, "needle")
	a.openProjectReplace()
	settleWorld(t, a)
	replace, _ := a.replaceRow()
	filter, _ := a.filterRow()
	row := a.searchFilters()
	if replace.h == 0 || filter.y < replace.y+replace.h || filter.y+filter.h > row.y+row.h {
		t.Fatal("stacked search fields", replace, filter, row)
	}
	press(a, "Tab", 0)
	if a.focus != filterFocus {
		t.Fatal("tab from replacement", a.focus)
	}
	typeKeys(a, "[")
	if !a.projectFilter.invalid || a.options.Globs != "*.go" {
		t.Fatal("incomplete pattern replaced valid filter")
	}
	press(a, "Tab", shift)
	press(a, "Return", 0)
	if a.focus != replaceFocus || a.picker != nil || a.notice != "Invalid file pattern" {
		t.Fatal("invalid filter allowed replacement", a.focus, a.notice)
	}
	press(a, "Tab", 0)
	press(a, "Backspace", 0)
	if a.options.Globs != "" || a.projectFilter.invalid {
		t.Fatal("backspace should clear the filter")
	}
}
