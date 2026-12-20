package main

import (
	"slices"
	"strings"
)

// The normal tree's scroll position and expanded folders stay in the
// session. Filtered rows, scrolling and collapsed folders are temporary.
type gitView struct {
	normal    []entry
	selected  int
	stale     bool
	row       position
	collapsed map[string]bool
}

// Build the tree once per status snapshot, only when browsing changes.
// Listing the filesystem would miss deleted files and their parents.
func (g *gitTracker) treeRows() []entry {
	if g.rows != nil {
		return g.rows
	}
	children := make(map[string][]entry, len(g.folders)+1)
	for name := range g.folders {
		parent := gitParent(name)
		children[parent] = append(children[parent], entry{name: name, dir: true})
	}
	for name, m := range g.paths {
		if m.kind > gitIgnored {
			parent := gitParent(name)
			children[parent] = append(children[parent], entry{name: name})
		}
	}
	g.rows = make([]entry, 0, len(g.folders)+g.count)
	var visit func(string, int)
	visit = func(parent string, depth int) {
		list := children[parent]
		slices.SortFunc(list, func(a, b entry) int {
			if a.dir != b.dir {
				if a.dir {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		})
		for _, e := range list {
			e.depth = depth
			g.rows = append(g.rows, e)
			if e.dir {
				visit(e.name, depth+1)
			}
		}
	}
	visit("", 0)
	return g.rows
}

func (a *app) expanded(name string) bool {
	if v := a.gitView; v != nil {
		return !v.collapsed[name]
	}
	return a.Expanded[name]
}

func (a *app) listGit(selected string) {
	rows := a.git.treeRows()
	a.entries = rows
	if collapsed := a.gitView.collapsed; len(collapsed) != 0 {
		a.entries = make([]entry, 0, len(rows))
		for i := 0; i < len(rows); {
			e := rows[i]
			a.entries = append(a.entries, e)
			i++
			if e.dir && collapsed[e.name] {
				for i < len(rows) && rows[i].depth > e.depth {
					i++
				}
			}
		}
	}
	a.treeSelect = slices.IndexFunc(a.entries, func(e entry) bool { return e.name == selected })
	a.paint = true
}

func (a *app) toggleGitView() {
	if a.git.branch == "" {
		a.message("Git status unavailable")
		return
	}
	a.clearSearch()
	if a.gitView != nil {
		a.closeGitView()
		return
	}
	a.gitView = &gitView{normal: a.entries, selected: a.treeSelect, collapsed: make(map[string]bool)}
	a.listGit(a.activeName())
	a.focus = "tree"
	if a.treeSelect >= 0 {
		a.revealRow(a.sidebarList(), a.treeSelect, 1)
	}
}

func (a *app) closeGitView() {
	if v := a.gitView; v != nil {
		a.sideMotion = wheelMotion{}
		a.entries, a.treeSelect, a.gitView = v.normal, v.selected, nil
		if v.stale {
			a.rebuild()
		}
		a.paint = true
	}
}

// Arrows preview visible files. F8 also visits collapsed folders and
// reveals the destination even when the ordinary tree is showing.
func (a *app) browseChanges(reverse, arrows bool) {
	rows, start := a.entries, a.treeSelect
	if !arrows {
		rows = a.git.treeRows()
		active := a.activeName()
		start = slices.IndexFunc(rows, func(e entry) bool { return !e.dir && e.name == active })
	}
	step := 1
	if reverse {
		step = -1
		if start < 0 {
			start = len(rows)
		}
	}
	i := start
	for range rows {
		i = (i + step + len(rows)) % len(rows)
		e := rows[i]
		if i == start || e.dir || a.git.paths[e.name].kind == gitDeleted || !a.projectFile(e.name) {
			continue
		}
		keepFocus := arrows || a.gitView != nil && a.focus == "tree"
		a.open(e.name)
		if a.activeName() != e.name || a.doc() == nil {
			continue
		}
		if arrows {
			a.treeSelect = i
			a.revealRow(a.sidebarList(), i, 1)
		} else if a.searchMode() || !a.selectEntry(e.name) {
			a.revealEntry(e.name)
		}
		if keepFocus {
			a.focus = "tree"
		} else {
			a.focus = "code"
		}
		return
	}
	if !arrows {
		a.message("No other changed file available")
	}
}
