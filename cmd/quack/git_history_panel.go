package main

// The commit graph can stay open below the file tree. Folded, the panel is
// just a bar. Only its bar and its command change the preference, so a
// branch switch or a restart never opens or folds it.

// graphRows marks the panel among the sidebar panes. It has no tree entries.
const graphRows = -1

// A commit list that fills the sidebar needs no panel beside it.
func (a *app) listInPanel() bool { return a.history == nil || a.history.inspect != nil }

// Git Changes and search results use the full height of the sidebar.
func (a *app) graphPanelShown() bool {
	return a.git.branch != "" && a.remote == nil && a.gitView == nil && a.listInPanel() && a.sidebarResults() == nil
}

func (a *app) graphPanelOpen() bool { return a.prefs.GraphPanel && a.graphPanelShown() }

// Inspecting a commit from the full graph keeps that graph and its scroll
// position in the panel. Otherwise the panel has a graph of its own.
func (a *app) panelHistory() *gitHistory {
	if h := a.history; h != nil && h.file == "" && !h.fromBlame {
		return h
	}
	return a.graph
}

// The commit list on screen. There is never more than one, so layout,
// hit testing and menus work the same in the panel and the full sidebar.
func (a *app) commits() *gitHistory {
	if !a.listInPanel() {
		return a.history
	}
	if a.graphPanelOpen() {
		return a.panelHistory()
	}
	return nil
}

func (a *app) commitFocus() string {
	if a.listInPanel() {
		return "graph"
	}
	return "tree"
}

// Leave at least half of the sidebar to the file tree.
func (a *app) graphPanelHeight() int {
	if !a.graphPanelShown() {
		return 0
	}
	if !a.prefs.GraphPanel {
		return gitHeaderHeight
	}
	row := a.searchRow()
	return max(gitHeaderHeight, (a.contentBottom()-row.y-row.h)/2)
}

func (a *app) graphBar() box {
	if h := a.graphPanelHeight(); h > 0 {
		return box{0, a.contentBottom() - h, a.Width - 1, gitHeaderHeight}
	}
	return box{}
}

func (a *app) graphPane() sidebarPane {
	h := a.commits()
	if h == nil || !a.listInPanel() {
		return sidebarPane{}
	}
	height := a.graphPanelHeight()
	s := scrollList{header: a.contentBottom() - height, pad: treePad, height: height, motion: &a.sideMotion}
	return sidebarPane{a.commitRows(h, s), graphRows}
}

func (a *app) commitPane() sidebarPane {
	if a.listInPanel() {
		return a.graphPane()
	}
	p, _ := a.sidebarPanes()
	return p
}

func (a *app) toggleGraphPanel() {
	a.dismissCommitHint()
	p := a.prefs
	p.GraphPanel = !p.GraphPanel
	a.applyPreferences(p, false)
	if h := a.commits(); h != nil {
		a.keepSelected(h)
		// A graph behind an inspected commit isn't refreshed while folded.
		a.git.requested = a.git.requested || h.refresh
	}
}

// The panel is shorter than the full sidebar. Moving a graph there must
// not leave the commit being inspected below its edge.
func (a *app) keepSelected(h *gitHistory) {
	if p := a.graphPane(); p.pos == &h.row && p.visibleRow(h.selected) != h.selected {
		p.moveTo(h.selected*p.stride - p.height/2)
	}
}

// A folded panel keeps no commits and no Git process.
func (a *app) closeGraph() {
	if a.focus == "graph" {
		a.focus = "code"
	}
	if g := a.graph; g != nil {
		a.dismissCommitHint()
		a.releaseHistory(g)
		a.graph = nil
		a.sideMotion = wheelMotion{}
	}
}

// Load the graph when the panel first needs it. While something else covers
// the panel it only gets stale, then catches up once it is back on screen.
func (a *app) pollGraph() {
	if !a.graphPanelOpen() {
		return
	}
	g := a.panelHistory()
	if g == nil {
		a.graph = a.startHistory("")
		a.paint = true
	} else if g == a.graph && g.refresh && !a.git.requested && a.git.result == nil {
		a.refreshHistory(g)
	}
}

func (a *app) drawGraphPanel() {
	b := a.graphBar()
	if b.h == 0 {
		return
	}
	bg := a.top
	if a.sidebarHover() && b.has(a.mx, a.my) {
		bg = bg.mix(a.fg, 14)
	}
	a.fill(b.x, b.y, b.w, b.h, bg)
	a.fill(b.x, b.y, b.w, 1, a.thumb)
	chevron := iconRight
	if a.prefs.GraphPanel {
		chevron = iconDown
	}
	a.icon(chevron, a.Width-17, b.y+b.h/2, a.dim)
	if p := a.graphPane(); p.pos != nil {
		a.drawCommits(p.scrollList)
		return
	}
	a.note(10, b.y+15, "Git graph", a.dim)
}
