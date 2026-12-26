package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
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
					a.revealRow(a.sidebarList(), a.resultSelect, 1)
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
	if a.searchBusy() {
		msg += " · search in progress"
	}
	if a.searchInfo != "" {
		msg += " · " + a.searchInfo
	}
	return strings.Join(names, "\n"), msg
}

func (a *app) currentChange(preferOpen bool) *gitHunk {
	g, d := &a.changes, a.doc()
	if d == nil || g.name != a.activeName() || g.snapshot != d.root || g.result != nil || !g.due.IsZero() {
		return nil
	}
	// An open diff can be away from the caret after clicking a marker.
	if preferOpen && g.open != nil {
		return g.open
	}
	row := d.root.prefix(d.main().Head).lines
	h := g.at(row)
	if h == nil && row == d.root.lines()-1 {
		h = g.at(row + 1) // deletion just beyond EOF
	}
	return h
}

func (a *app) toggleChange() {
	if p := a.revision; p != nil && p.working {
		a.setGitGutter(true)
		return
	}
	if h := a.currentChange(false); h != nil {
		a.toggleHunk(h)
		return
	}
	a.message("No Git change here")
}

func (a *app) originalLines() string {
	g := &a.changes
	h := a.currentChange(true)
	if h == nil || h.removed == 0 || g.before == nil {
		return ""
	}
	return string(g.before.read(g.before.start(h.offset), g.before.start(h.offset+h.removed)))
}

func (a *app) openFilePicker(id commandID) {
	p := &commandPalette{focus: a.focus}
	if id == unsavedTabs {
		p.hint = "Unsaved tabs"
		for i, t := range a.Tabs {
			if t.dirty() {
				p.all = append(p.all, command{t.label(), strconv.Itoa(i + 1), ctrl, tabNumber})
			}
		}
		if len(p.all) == 0 {
			a.message("No unsaved tabs")
			return
		}
	} else {
		p.hint = "Git changed files"
		p.gitNames = a.git.changedNames()
		if len(p.gitNames) == 0 {
			a.message("No changed files available")
			return
		}
		if len(p.gitNames) > maxResults {
			p.hint = "First 3,000 Git changes · type to filter all"
		}
	}
	a.showPicker(p)
}

func (a *app) openGitEntry(name string) {
	// Git can collapse a whole untracked folder into a single path.
	if path, err := a.resolveProjectPath(name); err == nil {
		if info, err := os.Stat(path); err == nil {
			if info.IsDir() {
				a.revealEntry(name)
				return
			}
			if info.Mode().IsRegular() {
				a.open(name)
				return
			}
		}
	}
	a.message("Path no longer available")
}

func (g *gitStatus) changedNames() []string {
	var names []string
	for name, mark := range g.paths {
		if mark.kind > gitIgnored && mark.kind != gitDeleted {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (a *app) stepChangedFile(reverse bool) {
	if v := a.inspection(); v != nil {
		if n := len(v.paths); n > 1 || n == 1 && v.selected < 0 {
			i := v.selected + 1
			if reverse {
				i = max(0, v.selected) - 1 // from no file, the last one
			}
			a.inspectFile(v, (i+n)%n)
			a.revealRow(a.sidebarList(), v.fileRow(v.selected), 0)
		}
		return
	}
	a.browseChanges(reverse, false)
}
