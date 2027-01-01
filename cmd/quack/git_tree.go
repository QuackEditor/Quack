package main

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// The normal tree's scroll position and expanded folders stay in the
// session. Filtered rows, scrolling and collapsed folders are temporary.
type gitView struct {
	repo           *folderRepo
	rows           []entry
	normal         []entry
	selected       int
	stale          bool
	split          int // index of the Staged header after folding
	row, stagedRow position
	collapsed      map[entry]bool
}

// The two trees have independent expansion and selection, even when the
// same directory or file occurs in both. Empty names are section headers.
func (g *gitTracker) treeRows() []entry {
	if g.rows == nil {
		g.rows = g.gitStatus.buildRows()
	}
	return g.rows
}

func (g *gitStatus) buildRows() []entry {
	rows := make([]entry, 0, len(g.folders)+g.count+2)
	for _, staged := range []bool{false, true} {
		children := make(map[string][]entry)
		add := func(name string) {
			for dir := false; name != ""; dir = true {
				parent := gitParent(name)
				_, exists := children[parent]
				children[parent] = append(children[parent], entry{name: name, dir: dir, staged: staged})
				if exists {
					break
				}
				name = parent
			}
		}
		if staged {
			for name := range g.staged {
				add(name)
			}
		} else {
			for name, m := range g.paths {
				if m.work > gitIgnored {
					add(name)
				}
			}
		}
		var visit func(string, int)
		visit = func(parent string, depth int) {
			list := children[parent]
			if len(list) > 1 {
				sort.Slice(list, func(i, j int) bool {
					if list[i].dir != list[j].dir {
						return list[i].dir
					}
					return list[i].name < list[j].name
				})
			}
			for _, e := range list {
				e.depth = depth
				rows = append(rows, e)
				if e.dir {
					visit(e.name, depth+1)
				}
			}
		}
		rows = append(rows, entry{dir: true, staged: staged})
		visit("", 1)
	}
	return rows
}

func (a *app) expanded(e entry) bool {
	if v := a.gitView; v != nil {
		return !v.collapsed[e]
	}
	return a.Expanded[e.name]
}

func (a *app) changeRows() []entry {
	if r := a.changesRepo(); r != nil {
		if a.gitView.rows == nil {
			a.gitView.rows = r.status.buildRows()
		}
		return a.gitView.rows
	}
	return a.git.treeRows()
}

func (a *app) listGit(selected entry) {
	rows := a.changeRows()
	a.entries = rows
	if collapsed := a.gitView.collapsed; len(collapsed) != 0 {
		a.entries = make([]entry, 0, len(rows))
		for i := 0; i < len(rows); {
			e := rows[i]
			a.entries = append(a.entries, e)
			i++
			if e.dir && collapsed[e] {
				for i < len(rows) && rows[i].depth > e.depth {
					i++
				}
			}
		}
	}
	a.gitView.split = slices.Index(a.entries, entry{dir: true, staged: true})
	a.treeSelect = slices.Index(a.entries, selected)
	a.paint = true
}

func (a *app) gitEntry(name string) entry {
	if name == "" {
		return entry{}
	}
	g := a.changesStatus()
	if r := a.changesRepo(); r != nil {
		name, _ = strings.CutPrefix(name, r.key+string(filepath.Separator))
	}
	if g.paths[name].work <= gitIgnored {
		if _, ok := g.staged[g.prefix+name]; ok {
			return entry{name: g.prefix + name, staged: true}
		}
	}
	return entry{name: name}
}

func (a *app) selectGit(e entry) {
	v := a.gitView
	for dir := gitParent(e.name); ; dir = gitParent(dir) {
		delete(v.collapsed, entry{name: dir, dir: true, depth: gitDepth(dir), staged: e.staged})
		if dir == "" {
			break
		}
	}
	e.depth = gitDepth(e.name)
	a.listGit(e)
}

func (a *app) revealGit(e entry) {
	a.selectGit(e)
	if a.treeSelect >= 0 {
		a.revealTreeRow(a.treeSelect, 1)
	}
}

func gitDepth(name string) int {
	depth := 0
	for ; name != ""; name = gitParent(name) {
		depth++
	}
	return depth
}

func (a *app) toggleGitView() {
	if a.workspace != nil || a.remote != nil && a.remote.server != nil {
		a.workspaceChanges()
		return
	}
	a.closeHistory()
	if a.git.branch == "" {
		a.message("Git status unavailable")
		return
	}
	a.clearSearch()
	if a.gitView != nil {
		a.closeGitView()
		return
	}
	a.gitView = &gitView{normal: a.entries, selected: a.treeSelect, collapsed: make(map[entry]bool)}
	a.revealGit(a.gitEntry(a.activeName()))
	a.focus = "tree"
}

func (a *app) closeGitView() {
	if v := a.gitView; v != nil {
		a.closeReview()
		if a.revision != nil && a.revision.working {
			a.closeRevision()
		}
		if a.focus == "commit" {
			a.focus = "tree"
		}
		a.sideMotion = wheelMotion{}
		a.entries, a.treeSelect, a.gitView = v.normal, v.selected, nil
		if v.stale {
			a.rebuild()
		}
		a.paint = true
	}
}

// Arrows preview visible files. F8 also visits collapsed folders. Outside
// Git mode F8 opens each local working file once, including staged files.
func (a *app) browseChanges(reverse, arrows bool) {
	rows, start := a.entries, a.treeSelect
	if !arrows {
		rows = a.changeRows()
		active := a.gitEntry(a.activeName())
		if a.review != nil {
			active = a.review.item
		}
		start = slices.IndexFunc(rows, func(e entry) bool { return !e.dir && e.staged == active.staged && e.name == active.name })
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
		if i == start || e.dir {
			continue
		}
		keepFocus := arrows || a.gitView != nil && a.focus == "tree"
		if a.gitView != nil {
			if !arrows {
				a.clearSearch()
				a.selectGit(e)
			} else {
				a.treeSelect = i
			}
			// Opening a preview stops any existing scroll animation.
			a.openEntry(a.treeSelect)
			a.revealTreeRow(a.treeSelect, 1)
			if keepFocus {
				a.focus = "tree"
			} else if a.review != nil {
				a.focus = a.reviewFocus()
			} else {
				a.focus = "code"
			}
			return
		}
		name := e.name
		if e.staged {
			var ok bool
			name, ok = strings.CutPrefix(e.name, a.git.prefix)
			if !ok || a.git.paths[name].unstaged {
				continue
			}
		}
		if a.git.paths[name].kind == gitDeleted || !a.projectFile(name) {
			continue
		}
		a.open(name)
		if a.activeName() != name || a.doc() == nil {
			continue
		}
		if a.searchMode() || !a.selectEntry(name) {
			a.revealEntry(name)
		}
		a.focus = "code"
		return
	}
	if !arrows {
		a.message("No other changed file available")
	}
}

func (e entry) gitSection() string {
	if e.staged {
		return "Staged"
	}
	return "Unstaged"
}

func (a *app) gitFoldButton(p sidebarPane) box {
	return box{a.Width - 29, p.header, 24, p.inset}
}

func (a *app) overGitHeader(x, y int) bool {
	if a.gitView == nil || x < 0 || x >= a.Width-splitGrab {
		return false
	}
	p := a.sidebarAt(y)
	return p.first > 0 && y >= p.header && y < p.top()
}
