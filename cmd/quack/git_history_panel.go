package main

import (
	"context"
	"math"
	"time"
)

// The branch panel keeps the commit graph and the Git controls below the
// file tree. Only the branch name and its command change the preference, so
// a branch switch or a restart never opens or closes it.

// graphRows marks the panel among the sidebar panes. It has no tree entries.
const graphRows = -1

// A commit list that fills the sidebar needs no panel beside it.
func (a *app) listInPanel() bool { return a.history == nil || a.history.inspect != nil }

// Git Changes and search results use the full height of the sidebar.
func (a *app) graphPanelShown() bool {
	return (a.selectedRepo() != nil || a.git.branch != "" && a.remote == nil) && a.gitView == nil && a.listInPanel() && !a.sidebarCovered()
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

const defaultGraphShare = .5

// Keep the header, the Git controls and a few commits in the panel, and at
// least one row of the file tree or extension view above it.
func (a *app) graphPanelLimits() (space, least, most int) {
	row := a.searchRow()
	space = a.contentBottom() - row.y - row.h
	fixed := gitHeaderHeight + a.syncHeight()
	above := a.conflictHeight() + a.sidebarStride() + 2*treePad
	if a.viewShown() {
		above += gitHeaderHeight + a.searchFilters().h
	}
	most = max(fixed+1, space-above)
	return space, min(most, fixed+3*a.commitStride()), most
}

func (a *app) graphPanelHeight() int {
	if !a.graphPanelOpen() {
		return 0
	}
	share := a.GraphShare
	if share <= 0 || share >= 1 {
		share = defaultGraphShare
	}
	space, least, most := a.graphPanelLimits()
	return clamp(int(math.Round(share*float64(space))), least, most)
}

func (a *app) resizeGraphPanel(height int) {
	space, least, most := a.graphPanelLimits()
	a.GraphShare = float64(clamp(height, least, most)) / float64(max(1, space))
}

// The panel's header, with search and Git controls on the right.
func (a *app) graphBar() box {
	if h := a.graphPanelHeight(); h > 0 {
		return box{0, a.contentBottom() - h, a.Width, gitHeaderHeight}
	}
	return box{}
}

func (a *app) graphSearchButton() box {
	bar := a.graphBar()
	if bar.h == 0 {
		return box{}
	}
	b := a.gitHeaderButton(bar.y)
	if a.syncGear().w > 0 {
		b.x -= b.w
	}
	return b
}

// Dragging the panel's top edge resizes it, and so does the rest of its header.
func (a *app) pressGraphHandle(y int, doubleClick bool) {
	if doubleClick {
		a.GraphShare = defaultGraphShare
	} else {
		a.drag, a.grab = "graphSplit", y-a.graphBar().y
	}
}

func (a *app) graphHandle() box {
	if b := a.graphBar(); b.h > 0 {
		return box{0, b.y - splitGrab, a.Width - splitGrab, 2*splitGrab + 1}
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
	a.applyPreferences(p)
	if h := a.commits(); h != nil {
		a.keepSelected(h)
		// A graph behind an inspected commit isn't refreshed while the panel is closed.
		a.git.requested = a.git.requested || h.refresh
	}
}

// The branch name shows the panel in place of whatever covers it. With the
// panel already on screen it closes it.
func (a *app) toggleBranchPanel() {
	if a.graphPanelOpen() {
		a.toggleGraphPanel()
		return
	}
	a.clearSearch()
	a.closeGitView()
	if !a.listInPanel() {
		a.closeHistory()
	}
	if !a.prefs.GraphPanel {
		a.toggleGraphPanel()
	}
	if a.graphPanelOpen() {
		a.focus = "graph"
	}
	a.paint = true
}

// Search needs the full sidebar for its field and results.
func (a *app) openHistorySearch() {
	a.clearSearch()
	changes := a.gitView != nil || a.history != nil && a.history.fromBlame && a.history.returnChanges
	a.closeGitView()
	if h := a.history; h != nil && h.file == "" && !h.fromBlame {
		if h.inspect != nil {
			a.leaveInspection()
		}
	} else if a.graphPanelOpen() && a.graph != nil && !changes {
		// Transfer the live walk, including any page still in flight.
		// Only one view may poll its channels at a time.
		a.closeHistory()
		a.history, a.graph = a.graph, nil
		a.history.fromPanel = true
		if a.history.refresh {
			a.git.requested = true
		}
	} else if a.selectedRepo() != nil {
		a.showRepoGraph(a.git.panel.workspaceGraph)
	} else {
		a.loadHistory("")
		if a.history != nil {
			a.history.returnChanges = changes
		}
	}
	if f := a.historyField(); f != nil {
		a.focus = "historyQuery"
		f.selectAll()
	}
	a.paint = true
}

// The panel is shorter than the full sidebar. Moving a graph there must
// not leave the commit being inspected below its edge.
func (a *app) keepSelected(h *gitHistory) {
	if p := a.graphPane(); p.pos == &h.row && p.visibleRow(h.selected) != h.selected {
		p.moveTo(h.selected*p.stride - p.height/2)
	}
}

// A closed panel keeps no commits and no Git process.
func (a *app) closeGraph() {
	if a.focus == "graph" {
		a.focus = "code"
	}
	if g := a.graph; g != nil {
		a.dismissCommitHint()
		a.releaseHistory(g, nil)
		a.graph = nil
		a.sideMotion = wheelMotion{}
	}
}

// Start the saved panel alongside window creation. Refs need only the
// project path. The walk uses the same HEAD as the first status snapshot.
// Neither worker needs the UI thread to advance to the first batch.
func (a *app) preloadGraph() {
	w := a.World
	if a.workspace != nil || a.remote != nil || a.root == "" || !a.prefs.GraphPanel || a.LeftSidebarHidden ||
		w == nil || w.Graph == nil || w.Changes != nil || w.History != nil {
		return
	}
	root := a.root
	h, ctx, count := newHistoryWalk("")
	statusCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	result := make(chan gitStatus, 1)
	a.git.started, a.git.cancel, a.git.result, a.git.preload = time.Now(), cancel, result, h
	go func() {
		h.source.refs, h.source.err = historyRefs(ctx, root)
		close(h.source.ready)
	}()
	go func() {
		status := readGitStatus(statusCtx, root, gitStatus{})
		cancel()
		h.head, h.branch = status.head, status.branch
		result <- status
		if status.branch != "" {
			h.walk(ctx, root, "", nil, count)
		}
	}()
}

// Load the graph when the panel first needs it. While something else covers
// the panel it only gets stale, then catches up once it is back on screen.
func (a *app) pollGraph() {
	if a.workspaceGitEnabled() {
		a.pollRepoGraph()
		return
	}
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

// The divider covers the first device pixel. Center in the remaining
// button face, even when the header scales to an odd pixel height.
func (a *app) gitHeaderIcon(b box, icon symbol, on bool) {
	over := a.overSidebar(b)
	a.toolFace(b, over, on)
	r := a.drawRect(b)
	a.iconAt(icon, r.x+r.w/2, r.y+(r.h+1)/2, a.toolInk(over, on))
}

func (a *app) drawGraphPanel() {
	b := a.graphBar()
	if b.h == 0 {
		a.syncBar(0, 0, false) // Full-height history or Git Changes.
		return
	}
	a.anchorPanel(b)
	if p := a.graphPane(); p.pos != nil {
		a.drawCommits(p.scrollList)
	} else {
		heading := a.beginPanelHeader(b)
		a.gitHeaderIcon(a.graphSearchButton(), iconGraphSearch, false)
		heading.finish()
	}
	a.full()
	a.syncBar(0, 0, false)
	a.shiftY = scrollShift{}
	// Paint the one-device-pixel divider over the full-height hover fills.
	a.topLine(b.x, b.y, b.w, a.border)
}
