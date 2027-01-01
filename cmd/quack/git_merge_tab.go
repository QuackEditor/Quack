package main

import "slices"

// A conflicted file has a tab like any other. The tab only knows its name:
// the result is stored in the recovery record, and the editor loads it again
// each time the tab is selected. A single click in the list replaces the last
// temporary tab. Files opened meanwhile leave it alone. A restored local
// change or a renamed file isn't in the list, so it gets no tab to return to.
func (c *mergeEditor) tabbed() bool {
	d := c.record.Conflict
	return d != nil && d.Stage == "merge" && d.Rename == nil
}

func (t *tab) merges() bool { return t != nil && t.diff != nil && t.diff.merge }

// The merge view of the selected tab is on screen.
func (a *app) mergeTabOpen() bool {
	return a.syncUI.editor != nil && a.syncUI.editor.tabbed() && a.current().merges()
}

func (a *app) findMergeTab(name string) int {
	return slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.merges() && t.diff.path == name })
}

// Select the tab of a conflict, or give it one.
func (a *app) selectMergeTab(name string) {
	u := &a.syncUI
	done := slices.Index(a.Tabs, u.resolved)
	u.resolved = nil
	i := a.findMergeTab(name)
	if i < 0 {
		t := &tab{Name: name + " (merge)", Untitled: true, Preview: true, diff: &keptDiff{path: name, merge: true}}
		slot := done
		if slot < 0 {
			slot = slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.merges() && t.Preview && !t.Pinned })
		}
		if slot >= 0 {
			a.Tabs[slot], i = t, slot
		} else {
			i = a.insertTabs(t)
		}
	} else if done >= 0 && done != i {
		a.Tabs = slices.Delete(a.Tabs, done, done+1)
		if done < i {
			i--
		}
		// The conflict may have been resolved in the last tab.
		if a.Active == done {
			a.Active = i
		} else if a.Active > done {
			a.Active--
		}
	}
	if u.keep == name {
		a.Tabs[i].Preview = false
	}
	u.keep = ""
	a.Tabs[i].diff.asked = true
	if a.Active != i || a.current().Used == 0 || done >= 0 {
		a.selectKept(i)
	}
}

// A double click in the list. The file can still be loading.
func (a *app) keepMerge(name string) {
	if i := a.findMergeTab(name); i >= 0 {
		a.Tabs[i].Preview, a.paint = false, true
	} else {
		a.syncUI.keep = name
	}
}

// Load the selected tab's conflict once nothing else covers the editor.
func (a *app) restoreMerge() {
	if a.repoJob != nil || a.syncUI.workspaceMerge != nil && a.scanning != nil {
		return
	}
	t, u := a.current(), &a.syncUI
	if !t.merges() || t.diff.asked || u.editor != nil || a.gitPreviewOpen() || u.busy != nil || u.then != nil || u.snap.Root == "" ||
		a.gitJob != nil || a.saving != nil || a.picker != nil || a.dialog != "" {
		return
	}
	t.diff.asked = true
	a.loadConflict(t.diff.path, func() bool { return a.current() == t && !a.gitPreviewOpen() })
}

// Wait for the next refresh, which knows what is left of the operation.
func (a *app) holdMergeTabs() {
	for _, t := range a.Tabs {
		if t.merges() {
			t.diff.asked = true
		}
	}
}

// Close the tabs of conflicts that are gone. This can happen at any time, so
// leave a comparison or the commit message alone.
func (a *app) pruneMergeTabs() {
	for i := len(a.Tabs) - 1; i >= 0; i-- {
		t := a.Tabs[i]
		if !t.merges() {
			continue
		}
		if slices.ContainsFunc(a.syncUI.conflicts.files, func(f conflictFile) bool { return f.name == t.diff.path && !f.resolved }) {
			t.diff.asked = false
			continue
		}
		delete(a.syncUI.fields, t.diff.path)
		if i != a.Active || a.gitPreviewOpen() {
			a.endTabDrag(false)
			a.Tabs = slices.Delete(a.Tabs, i, i+1)
			if a.Active > i {
				a.Active--
			} else if a.Active == i {
				a.Active = max(0, a.lastUsed(nil, i))
				if t := a.current(); t != nil && t.diff == nil {
					a.loadTab(t) // for when the comparison closes
				}
			}
			a.paint = true
			a.checkpointSoon()
		} else {
			focus := a.focus
			a.removeTab(i, true)
			if focus == "commit" {
				a.focus = focus
			}
		}
	}
}

func (a *app) hasMergeTabs() bool { return slices.ContainsFunc(a.Tabs, (*tab).merges) }

// Continue with the next conflict after resolving one. It takes the place of
// the resolved file's tab, without showing another tab in between.
func (a *app) nextConflictFile(name string) {
	i := a.findMergeTab(name)
	next := a.syncUI.conflicts.resolve(name)
	// Leave the editor alone if something else was opened meanwhile.
	free := a.syncUI.editor == nil && a.picker == nil && a.dialog == "" && !a.gitPreviewOpen() && (i < 0 || i == a.Active)
	f := slices.IndexFunc(a.syncUI.conflicts.files, func(f conflictFile) bool { return f.name == next })
	if i >= 0 {
		// Other kinds of conflicts show a menu.
		if free && f >= 0 && slices.Contains([]string{"", "deleted"}, a.syncUI.conflicts.files[f].note) {
			a.syncUI.resolved = a.Tabs[i]
		} else {
			a.removeTab(i, true)
		}
	}
	if next != "" && free {
		a.hold.wait(gitProgressDeadline())
		a.openConflictFile(next)
	}
}
