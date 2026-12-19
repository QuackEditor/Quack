package main

import (
	"fmt"
	"sort"
	"strings"
)

func (a *app) stepResultFile(reverse bool) {
	active := a.activeName()
	start, step := -1, 1
	if reverse {
		start, step = 0, -1
	}
	if !a.quick {
		// Prefer the group that contains the current match, even if a
		// file contributes several separate groups.
		if i := a.resultSelect; i >= 0 && i < len(a.results) && a.results[i].path == active {
			start = i
		} else {
			for i, r := range a.results {
				if r.group && r.path == active {
					start = i
					break
				}
			}
		}
		n := len(a.results)
		for count := 0; count < n; count++ {
			start = (start + step + n) % n
			if r := a.results[start]; r.group && r.path != active {
				a.jump(start)
				if a.resultSelect >= 0 {
					a.sidebarList().reveal(a.resultSelect, 1)
				}
				return
			}
		}
	}
	a.message("No other matching file")
}

func (a *app) matchingPaths() (string, string) {
	var names []string
	seen := make(map[string]bool)
	for _, r := range a.results {
		if r.group && !seen[r.path] {
			seen[r.path] = true
			names = append(names, r.path)
		}
	}
	msg := "Copied 1 path"
	if len(names) > 1 {
		msg = fmt.Sprintf("Copied %d paths", len(names))
	}
	if len(names) == 0 || a.quick {
		msg = "No matching paths"
	}
	if a.output != nil || !a.startSearch.IsZero() {
		msg += " · search in progress"
	}
	if a.searchInfo != "" {
		msg += " · " + a.searchInfo
	}
	return strings.Join(names, "\n"), msg
}

func (a *app) toggleChange() {
	g, d := &a.changes, a.doc()
	if g.name == a.activeName() && g.snapshot == d.root && g.result == nil && g.due.IsZero() {
		row := d.root.prefix(d.main().Head).lines
		h := g.at(row)
		if h == nil && row == d.root.lines()-1 {
			h = g.at(row + 1) // deletion just beyond EOF
		}
		if h != nil {
			a.toggleHunk(h)
			return
		}
	}
	a.message("No Git change here")
}

func (a *app) stepChangedFile(reverse bool) {
	var names []string
	active := a.activeName()
	for name, mark := range a.git.paths {
		if mark.kind > gitIgnored && mark.kind != gitDeleted && name != active {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	at := sort.SearchStrings(names, active)
	for i := range names {
		index := (at + i) % len(names)
		if reverse {
			index = (at - 1 - i + len(names)) % len(names)
		}
		name := names[index]
		if a.projectFile(name) {
			a.open(name)
			if a.activeName() == name && a.doc() != nil {
				return
			}
		}
	}
	a.message("No other changed file available")
}
