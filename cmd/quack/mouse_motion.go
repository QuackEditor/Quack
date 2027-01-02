package main

func (a *app) mouseMotion(e event, wasX, wasY, topBar int, searchRow box, d *document) {
	x, y := e.x, e.y

	a.refreshSymbolLink()
	if a.drag == "split" {
		// Several motions can arrive before paint. Gutter hit testing
		// would reflow a changed document at every intermediate width.
		a.resizeSidebar(x)
		a.setPointer(cursorWE)
		if !a.resizeWebTab() {
			a.paint = true
		}
		return
	}
	icon := cursorArrow
	replaceField, replaceAll := a.replaceRow()
	filterField, clearFilter := a.filterRow()
	hit, virtual := a.gutterHit(x, y)
	region := a.editorRegion(x, y)
	overBlame := a.blameAt(x, y).id != ""
	mergeIcon, overMerge := a.mergePointer(x, y)
	rebaseIcon, overRebase := a.rebasePointer(x, y)
	if a.prefs.EnableLSP && region == editorText && a.drag == "" && !e.settled {
		a.scheduleHover(x, y)
	}
	switch {
	case a.drag == "select":
		if region != editorText || !a.inGutter(x) {
			icon = cursorText
		}
	case a.drag == "" && e.resizeCursor != 0:
		icon = e.resizeCursor
	case a.onSplit(x):
		icon = cursorWE
	case a.drag == "" && a.overProblemsButton(x, y):
		icon = cursorHand
	case a.drag == "graphSplit" || a.drag == "problemSplit" || a.drag == "" && (a.graphHandle().has(x, y) || a.problemsHandle().has(x, y)):
		icon = cursorNS
	case a.timelineCloseButton().has(x, y), a.timelineFilterButton().has(x, y), a.graphSearchButton().has(x, y), a.syncGear().has(x, y), a.overSyncButton(x, y), a.overInspectorHeading(x, y), a.overFileSteps(x, y), a.overFilesLabel(x, y):
		icon = cursorHand
	case a.session != nil && a.logs.visible && a.logs.current != nil && a.problemsPanel().has(x, y) && !a.problemsHeader().has(x, y):
		s := a.problemsList()
		if a.problemsTrack(s).has(x, y) {
			break
		}
		icon = cursorText
		if a.outputHit(s, x, y).location(a.logs.current) != nil {
			icon = cursorHand
		}
	case a.problemAt(x, y) >= 0:
		icon = cursorHand
	case a.drag == "" && (a.graphBar().has(x, y) || a.problemsHeader().has(x, y)):
		icon = cursorArrow // only the edge above a bar shows the resize pointer
	case a.overConflicts(x, y), a.overGitHeader(x, y):
		icon = cursorHand
	case a.overView(x, y):
		icon = cursorHand
	case overRebase:
		icon = rebaseIcon
	case overMerge:
		icon = mergeIcon
	case a.strip.drag.has(x, y):
		icon = cursorArrow
	case a.clearBox().has(x, y), clearFilter.has(x, y), a.globButton().has(x, y):
		icon = cursorHand
	case searchRow.has(x, y) || replaceField.has(x, y) || filterField.has(x, y):
		icon = cursorText
	case replaceAll.has(x, y):
		icon = cursorHand
	case region == editorMinimap || region == editorScrollbar || x < a.Width && a.sidebarTrack(a.sidebarAt(y).scrollList).has(x, y):
		icon = cursorArrow
	case a.fieldButtonAt(x, y) != noField:
		icon = cursorHand
	case a.overMessage(x, y), a.overByline(x, y):
		icon = cursorText
	case a.historyAt(x, y) >= 0, a.overFolderBranch(x, y):
		icon = cursorHand
	case region == editorText && a.inGutter(x) && a.foldHit(x, y) >= 0:
		icon = cursorHand
	case region == editorWorkspaceTitle:
		icon = cursorText
	case !a.linkedSymbol.empty() || region.starts() || overBlame || hit != nil || region == editorHexOpen || a.revisionHover(x, y) || a.overHeadingButton(x, y):
		icon = cursorHand
	case virtual:
		icon = cursorArrow
	case region == editorText && !a.inGutter(x):
		icon = cursorText
	case y < topBar && a.strip.hit(x, y) != noButton:
		icon = cursorHand
	case y < topBar:
		tab, ok := a.tabAt(x, y)
		if ok && a.tabClose(tab.box).has(x, y) || a.tabClose(a.guest).has(x, y) || a.tabClose(a.overviewTab).has(x, y) {
			icon = cursorHand
		}
	}
	a.setPointer(icon)
	switch a.drag {
	case "graphSplit":
		a.resizeGraphPanel(a.contentBottom() - y + a.grab)
	case "problemSplit":
		a.resizeProblems(a.contentBottom() - y + a.grab)
		if a.resizeWebTab() {
			return
		}
	case "mergeSplit":
		a.resizeMerge(y - a.grab - topBar)
	case "rebaseRow", "rebaseText":
		a.dragRebase(e)
	case "select":
		if d != nil {
			a.extendSelection(a.editorList())
		}
	case "":
		// A single motion event can cross the entire tree or minimap.
		// Skip repainting only when both endpoints share a region.
		if region != outsideEditor && region == a.editorRegion(wasX, wasY) && a.syncUI.editor == nil {
			a.paint = a.paint || region == editorText && a.foldHoverChanged(x, y, wasX, wasY) || a.onSplit(x) != a.onSplit(wasX) ||
				a.problemsHandle().has(x, y) != a.problemsHandle().has(wasX, wasY)
			if len(a.blame.hits) > 0 && (x != wasX || y != wasY) {
				a.paint = a.paint || overBlame || a.blameAt(wasX, wasY).id != ""
			}
			if a.revision != nil {
				a.paint = a.revisionHover(x, y) || a.revisionHover(wasX, wasY) || a.paint
			}
			if len(a.changes.hunks) > 0 {
				prior, _ := a.gutterHit(wasX, wasY)
				a.paint = a.paint || prior != hit
			}
			return
		}
	}
	a.paint = true
}
