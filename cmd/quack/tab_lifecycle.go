package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (a *app) activeName() string {
	if t := a.current(); t != nil {
		return t.Name
	}
	return ""
}
func (a *app) open(name string) {
	defer a.remember(a.location())
	a.openMode(name, true)
}

// A multi-file edit owns newly loaded tabs until all targets pass validation.
type pendingTabs []*tab

func (tabs *pendingTabs) close() {
	for _, t := range *tabs {
		if t.doc != nil {
			t.doc.close()
		}
	}
}

func (tabs *pendingTabs) commit(a *app) int {
	added := *tabs
	*tabs = nil
	return a.insertTabs(added...)
}

// Keep a batch of new tabs together, immediately after the current tab.
func (a *app) insertTabs(tabs ...*tab) int {
	at := min(a.Active+1, len(a.Tabs))
	a.Tabs = slices.Insert(a.Tabs, at, tabs...)
	// Rename and Replace in Project can open a batch without selecting it.
	if a.groups != nil {
		g := a.groups.focus
		g.tabs = slices.Insert(g.tabs, slices.Index(g.tabs, g.selected)+1, tabs...)
		for _, t := range tabs {
			t.owner = g
		}
	}
	return at
}

func (a *app) openMode(name string, preview bool) {
	a.openFileTab(name, preview, nil)
}

func (a *app) openFileTab(name string, preview bool, reopen *location) {
	if a.workspace != nil {
		name = a.workspaceName(name)
	}
	if a.moving != nil && (withinEntry(name, a.moving.next) || withinEntry(name, a.moving.old)) {
		a.message(waitForRename)
		return
	}
	if !filepath.IsLocal(name) {
		a.message("File must be inside the project")
		return
	}
	slot := len(a.Tabs)
	for i, t := range a.Tabs {
		if t.Name == name && !a.yieldName(t) {
			if reopen != nil && t.page == nil && t.diff == nil && !a.reopenExisting(t, reopen.view) {
				return
			}
			a.activate(i)
			return
		}
		if preview && (a.groups == nil || t.owner == a.groups.focus) && t.Preview && t.diff == nil && !t.Pinned && !t.dirty() && !a.busy(t) {
			slot = i
		}
	}
	// Tabs and navigation outlive the Git status output a path may slice.
	t := &tab{Name: strings.Clone(name), Preview: preview}
	a.opened = time.Now()
	if e := a.loadTab(t); e != nil {
		if t.large > 0 {
			a.askDownload(t.Name, t.large)
		} else if t.missing {
			a.notify(iconWarning, name+" · "+missingFileTitle)
		} else {
			a.notify(iconWarning, e.Error())
		}
		a.opened = time.Time{}
		return
	}
	// Load first so an unreadable file never displaces a working preview.
	if slot < len(a.Tabs) {
		a.Tabs[slot].stopDownload()
		if d := a.Tabs[slot].doc; d != nil {
			d.close()
		}
		a.tabRow.swapPreview = true
		// Reuse the active preview in place. An inactive preview may
		// be anywhere in the strip, including before the current tab.
		if slot == a.Active {
			a.Tabs[slot] = t
			a.showTab(slot)
			return
		}
		if slot < a.Active {
			a.Active--
		}
		a.Tabs = slices.Delete(a.Tabs, slot, slot+1)
	}
	if reopen != nil && reopen.view != nil {
		a.reopenGroup(reopen.view)
	}
	i := a.insertTabs(t)
	if reopen != nil && reopen.view != nil && a.grouped() {
		g := a.groups.focus
		moveSlot(g.tabs, slices.Index(g.tabs, t), clamp(reopen.view.Index, 0, len(g.tabs)-1))
	}
	a.showTab(i)
}
func (a *app) keepPreview() {
	if t := a.current(); t != nil && t.Preview {
		t.Preview = false
		if t.diff != nil && t.diff.changes != nil {
			a.checkpointSoon()
		}
		a.paint = true
	}
}
func (a *app) activate(i int) {
	// A file can disappear without the window losing focus. Only check
	// the selected tab. Freshly opened files go straight to showTab.
	if i >= 0 && i < len(a.Tabs) && a.Tabs[i].doc != nil && (a.workspace == nil || a.remoteFor(a.Tabs[i].Name) == nil) {
		a.checkTab(a.Tabs[i], false, a.stat)
	}
	previous := a.current()
	a.showTab(i)
	if t := a.current(); t != nil && t.page != nil && t != previous {
		a.refreshPageTab(t.page)
	}
}

func (a *app) showTab(i int) {
	a.cancelHints()
	a.completion = nil
	a.hidePage()
	a.leaveMerge()
	var kept *keptDiff
	stashed := "" // the last tab on screen, if it came from a commit
	if i >= 0 && i < len(a.Tabs) {
		kept = a.Tabs[i].diff
		stashed = a.stashCommit()
	}
	if v := a.inspection(); v != nil && (kept == nil || !v.shows(kept)) {
		if a.history.fromBlame {
			a.closeHistory()
		} else {
			a.endInspection()
		}
	}
	a.closeRevision()
	a.closeReview()
	a.endComparison()
	a.lastComparison = compareSpec{}
	a.keys.resetFocus()
	a.stopMacro()
	a.macros.replay = nil
	a.cancelScan()
	if a.naming != nil {
		a.endNaming(true)
	}
	if a.notice == missingFileTitle {
		a.notice = ""
	}
	a.target = nil
	a.hexHigh = 0
	a.closeHunk()
	a.endTabDrag(false)
	a.tabRow.landing = nil
	a.status = statusBar{}
	a.stopScroll()
	a.drag = ""
	if i < 0 || i >= len(a.Tabs) {
		// Ctrl+W can close the last tab without moving the pointer.
		if a.painter != nil && a.win != nil && a.win.cursor == cursorText {
			a.startCursor()
		}
		return
	}
	if old := a.current(); old != nil && old != a.Tabs[i] {
		a.nav.previous = old.Name
		if old.doc != nil {
			old.doc.lastType = time.Time{}
			old.doc.snippet = nil
		}
	}
	if stashed != "" && stashed != a.Tabs[i].Name {
		a.nav.previous = stashed
	}
	a.selectTab(i)
	a.hold.wait(gitProgressDeadline())
	a.tabRow.follow = true
	if r := &a.tabRow; i < len(r.titles) && r.titles[i].owner == a.Tabs[i] && r.revealOffset(i) != r.offset.pixels(1) {
		r.last = time.Now()
	}
	if a.trash == nil {
		if a.gitJob == nil {
			a.checkout = nil // its question closes unanswered
		}
		a.dialog = ""
		a.focus = "code"
	}
	if a.quick {
		a.clearSearch()
	}
	t := a.Tabs[i]
	if t.page != nil {
		if p := t.page.web; p != nil {
			a.web.selectTab(p)
			if a.focus == "code" {
				a.focusWeb(webTab)
			}
		}
		a.bindEditor()
		a.paint = true
		return
	}
	if t.diff != nil {
		a.openKept(t)
		return
	}
	err := a.loadTab(t)
	if a.groups != nil {
		t.useView(a.groups.focus)
	}
	a.bindEditor()
	a.indexGoTypes(false)
	if t.missing {
		a.message(missingFileTitle)
	} else if t.large > 0 {
		a.wantDownload(t, t.doc == nil)
	} else if err != nil && t.download == nil {
		a.notify(iconWarning, err.Error())
	} else if t.doc != nil && len(t.doc.conflict) > 0 {
		a.notify(iconWarning, "Unresolved edits · Ctrl+Shift+R to review")
	}
	a.paint = true
}

// Remember the order tabs were used in, also across restarts.
func (a *app) selectTab(i int) {
	a.Active = i
	a.syncGroups()
	last := 0
	for _, t := range a.Tabs {
		last = max(last, t.Used)
	}
	a.Tabs[i].Used = last + 1
}

// The tab used last, other than skip. Tabs that were never selected fall back
// to the closest one to at, first to the right.
func (a *app) lastUsed(skip *tab, at int) int {
	best := -1
	distance := func(i int) int {
		if i >= at {
			return 2 * (i - at)
		}
		return 2*(at-i) - 1
	}
	for i, t := range a.Tabs {
		if t == skip {
			continue
		}
		if best < 0 || t.Used > a.Tabs[best].Used || t.Used == a.Tabs[best].Used && distance(i) < distance(best) {
			best = i
		}
	}
	return best
}

func (a *app) removeTab(i int, discard bool) {
	if i < 0 || i >= len(a.Tabs) {
		return
	}
	if a.closeView(a.Tabs[i]) {
		return
	}
	if a.busy(a.Tabs[i]) {
		a.message("Wait for this file to finish saving")
		return
	}
	if !discard && a.Tabs[i].dirty() {
		a.activate(i)
		a.dialog = "close"
		a.closeFocus = closeSave
		a.focus = "dialog"
		return
	}
	if i == a.Active && a.mergeTabOpen() && !a.leaveMerge() {
		return
	}
	if t := a.Tabs[i]; t.page != nil {
		if p := t.page.web; p != nil && a.web.panes[webSide] != p {
			a.closeWeb(p)
		}
		a.releasePage(t.page)
	} else if t.Untitled {
		a.forgetUntitled(t)
	} else {
		a.rememberClosedTab(t)
	}
	a.Tabs[i].stopDownload()
	if d := a.Tabs[i].doc; d != nil {
		d.close()
	}
	follow := a.tabRow.follow || i == a.Active
	active, closed := i == a.Active, a.Tabs[i]
	shown := active && a.showingKept()
	if closed.diff.whole() {
		closed.diff.page.release(shown || a.inspection() == nil || a.inspection().overview != closed.diff.page)
	}
	var sibling *tab
	if gs := a.groups; gs != nil {
		if g := gs.other(closed, nil); g != nil {
			g.remove(closed)
			if active {
				sibling = g.selected
			}
		}
		a.pruneGroups()
		a.groupChanged()
	}
	copy(a.Tabs[i:], a.Tabs[i+1:])
	a.Tabs[len(a.Tabs)-1] = nil
	a.Tabs = a.Tabs[:len(a.Tabs)-1]
	if a.Active > i {
		a.Active--
	} else if a.Active == i {
		// Go back to the tab used before this one.
		a.Active = a.lastUsed(nil, i)
		if sibling != nil {
			a.Active = slices.Index(a.Tabs, sibling)
		}
		if t := a.current(); t != nil {
			a.nav.previous = ""
			if n := a.lastUsed(t, i); n >= 0 {
				a.nav.previous = a.Tabs[n].Name
			}
		}
	}
	a.Active = max(0, a.Active)
	a.dialog = ""
	if v := a.inspection(); v != nil && closed.diff.whole() && v.ref.same(closed.diff.ref) {
		a.leaveInspection() // like Back
		if len(a.Tabs) > 0 && active {
			a.focus = "code"
			a.activate(a.Active)
		}
	} else if v != nil && (!shown || len(a.Tabs) == 0 || closed.Preview) {
		// The open commit stays when its own file is still on screen, or
		// when there is no tab to select.
		if shown {
			a.closeInspectedFile(v)
		}
		if t := a.current(); t != nil && t.diff == nil {
			a.loadTab(t)
		}
		a.paint = true
	} else {
		if v != nil {
			a.closeRevision() // the closed tab showed it
			v.selected, v.path = -1, closed.diff.path
		}
		a.focus = "code"
		a.activate(a.Active)
	}
	a.tabRow.follow = follow
	a.scheduleSearch()
	a.store()
}
func (a *app) store() bool {
	if e := a.persist(); e != nil {
		a.notify(iconWarning, "Could not save session · "+e.Error())
		return false
	}
	a.checkpoint = time.Time{}
	return true
}

// Retry a missing session tab on refresh without loading inactive buffers.
func (a *app) checkDisk() {
	a.indexGoTypes(true)
	a.recheckProblems()
	a.git.requested = true
	if a.history != nil && a.history.workspaceGraph == nil && a.history.file == "" {
		a.history.refresh = true
	}
	if a.graph != nil && a.graph.workspaceGraph == nil {
		a.graph.refresh = true
	}
	stat := a.stat
	if a.remote != nil && len(a.Tabs) > 1 {
		var err error
		stat, err = a.remote.tabStats(a.Tabs)
		if err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
	}
	a.checkTabs(stat, func(t *tab) bool { return a.workspace == nil || a.remoteFor(t.Name) == nil }, false)
}

func (a *app) checkTabs(stat func(string) (os.FileInfo, error), include func(*tab) bool, live bool) {
	// A live refresh does not repeat what the user already knows.
	known := live && a.current() != nil && a.current().missing
	for _, t := range a.Tabs {
		if !include(t) {
			continue
		}
		if t.doc != nil {
			a.checkTab(t, true, stat)
		} else if t.problem != "" && !t.missing && t.large == 0 && t.download == nil && t == a.current() {
			a.loadTab(t)
		} else if t.missing && !a.busy(t) {
			if t == a.current() {
				a.loadTab(t)
			} else {
				_, err := stat(t.Name)
				t.setFileError(err)
			}
		}
	}
	if t := a.current(); t != nil && t.missing {
		if !known {
			a.message(missingFileTitle)
		}
	} else if a.notice == missingFileTitle || a.notice == errRemoteStopped.Error() && (a.remote == nil || !a.remote.stopped) {
		a.notice = ""
	}
	a.paint = true
}

func (a *app) checkTab(t *tab, refresh bool, stat func(string) (os.FileInfo, error)) {
	if t.Untitled || a.busy(t) || t.download != nil || a.moving != nil && withinEntry(t.Name, a.moving.old) {
		return
	}
	old := t.doc
	info, err := stat(t.Name)
	// Switching tabs checks availability. Leave ordinary external edits
	// to the existing focus/refresh flow unless a missing file returned.
	if !refresh && !t.missing && err == nil {
		return
	}
	t.setFileError(err)
	if err != nil || sameFile(old.disk, info) {
		return
	}
	a.reloadTab(t)
	if t == a.current() {
		a.wantDownload(t, false)
	}
}

// Replace an open document with its new version, keeping edits.
func (a *app) reloadTab(t *tab) {
	old := t.doc
	if t == a.current() && a.review == nil && a.inspection() == nil {
		a.closeRevision()
		a.closeHunk()
	}
	t.capture()
	// The window can repaint while a remote file loads. Keep showing the old
	// version until the new one is ready.
	next := *t
	t.fetched, next.doc = nil, nil
	if a.loadTab(&next) != nil {
		t.problem, t.missing, t.large = next.problem, next.missing, next.large
		return
	}
	*t = next
	old.close()
	if t == a.current() {
		a.target = nil
		a.hexHigh = 0
		if old.binary() != t.doc.binary() || a.findOpen() && a.finder.selection {
			a.showTab(a.Active)
		}
	}
	a.scheduleSearch()
	if len(t.doc.conflict) > 0 {
		a.notify(iconWarning, "Unresolved edits · Ctrl+Shift+R to review")
	}
}
