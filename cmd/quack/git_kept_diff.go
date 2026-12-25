package main

import (
	"path/filepath"
	"slices"
	"strings"
)

// A comparison from a commit that stays open in a tab of its own. It holds
// both snapshots, so it needs neither the commit nor the file on disk.
type keptDiff struct {
	*revisionPreview
	path, label string
	commit      string        // empty when the two sides can still move
	details     commitDetails // to open the commit beside it again
}

func (t *tab) path() string {
	if t.diff != nil {
		return t.diff.path
	}
	return t.Name
}

func (t *tab) title() string {
	if t.diff != nil {
		return filepath.Base(t.diff.path) + " (" + t.diff.label + ")"
	}
	if t.Untitled {
		return t.label() // a slash in the text is not a folder
	}
	return filepath.Base(t.Name)
}

// Whether the comparison on screen belongs to the current tab.
func (a *app) showingKept() bool {
	t := a.current()
	return t != nil && t.diff != nil && a.revision == t.diff.revisionPreview
}

func (v *commitInspector) diffLabel() (label, commit string) {
	if v.comparison != nil || v.id == "" {
		return v.left + " → " + v.right, ""
	}
	label = v.id[:min(7, len(v.id))]
	if v.parent > 0 {
		label += "^" + string(rune('1'+v.parent))
	}
	return label, v.id
}

func (a *app) keptTab(v *commitInspector, path string) int {
	label, commit := v.diffLabel()
	return slices.IndexFunc(a.Tabs, func(t *tab) bool {
		return t.diff != nil && t.diff.path == path && t.diff.label == label && t.diff.commit == commit
	})
}

// Turn the file open from a commit into a tab. One that is still loading
// becomes a tab as soon as it arrives.
func (a *app) keepDiff() {
	v := a.inspection()
	if v == nil || v.selected < 0 || a.showingKept() {
		return
	}
	if a.revision == nil {
		v.keep = v.preview != nil
		return
	}
	defer a.remember(a.location())
	v.keep = false
	path := v.paths[v.selected]
	label, commit := v.diffLabel()
	d := &keptDiff{a.revision, strings.Clone(path), label, commit, v.commitDetails}
	i := a.keptTab(v, path)
	if i >= 0 {
		a.Tabs[i].diff = d
	} else {
		i = len(a.Tabs)
		a.Tabs = append(a.Tabs, &tab{Name: d.path + " (" + label + ")", Untitled: true, diff: d})
	}
	a.selectKept(i)
	a.checkpointSoon()
}

// Select a kept tab without leaving the commit it came from.
func (a *app) selectKept(i int) {
	if old := a.current(); old != nil && old != a.Tabs[i] {
		a.nav.previous = old.Name
	}
	a.Active = i
	// It takes over from the temporary tab in a single frame.
	a.guest, a.tabRow.guest = box{}, closingGuest{}
	a.tabRow.swapPreview, a.tabRow.follow = true, true
	a.paint = true
}

// Show the current tab's comparison again once nothing else covers it.
func (a *app) restoreKept() {
	t := a.current()
	if t == nil || t.diff == nil || a.revision != nil || a.review != nil || a.inspection() != nil {
		return
	}
	a.showKept(t)
}

func (v *commitInspector) shows(d *keptDiff) bool {
	c := &d.details
	return v.loading == nil && v.id == c.id && v.parent == c.parent && v.comparison == c.comparison
}

// Focusing a kept tab opens its commit in the sidebar with the file selected.
// The tab holds everything that needs, so nothing has to load.
func (a *app) openKept(t *tab) {
	d := t.diff
	v := a.inspection()
	if v == nil {
		changes := a.gitView != nil
		a.closeGitView()
		full := a.history != nil
		if !full {
			a.history = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, fromPanel: !changes, returnChanges: changes}
		}
		v = &commitInspector{commitDetails: d.details, cancel: func() {}}
		a.history.inspect = v
		if full {
			a.graphMoved = true
			a.keepSelected(a.history)
		}
	} else if v.cancelFile != nil {
		v.cancelFile()
	}
	v.selected, v.preview, v.cancelFile, v.keep, v.line, v.note = slices.Index(v.paths, d.path), nil, nil, false, 0, ""
	a.showKept(t)
	a.revealRow(a.sidebarList(), v.fileRow(v.selected), 0)
}

func (a *app) showKept(t *tab) {
	p := t.diff.revisionPreview
	if p.split == a.prefs.GitGutter {
		p.toggleSplit()
	}
	a.revision = p
	a.bindEditor()
	a.paint = true
}

// Close the comparison on screen, along with the tab that keeps it.
func (a *app) closePreview() {
	if a.showingKept() {
		a.removeTab(a.Active, false)
	} else if v := a.inspection(); v != nil && v.selected >= 0 {
		a.closeInspectedFile(v)
	} else {
		a.exitHistory()
	}
}
