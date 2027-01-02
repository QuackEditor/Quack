package main

import "time"

const splitGrab = 3

func (a *app) setPointer(icon int) {
	if a.win != nil {
		a.win.pointer(icon)
	}
}

func (w *window) linkPointer(active bool) {
	if active {
		w.pointer(cursorHand)
	} else {
		w.pointer(cursorArrow)
	}
}

type selectionUnit uint8

const (
	dragChars selectionUnit = iota
	dragWords
	dragLines
)

// Keep both edges of the original token or line. Crossing it switches
// the fixed edge without dropping any of the initial selection.
func (start cursor) through(target cursor) cursor {
	if target.Anchor < start.Anchor {
		return cursor{start.Head, target.Anchor}
	}
	return cursor{start.Anchor, max(start.Head, target.Head)}
}

// Menu IDs start at one. Zero is the space between items.
type menuPress int

func (p *menuPress) clicked(e event, id int) bool {
	if e.button == 1 {
		switch e.kind {
		case evDown:
			*p = menuPress(id)
		case evUp:
			down := *p
			*p = 0
			return id != 0 && int(down) == id
		}
	}
	return false
}

func (a *app) sidebarTrack(s scrollList) box {
	if a.sidebarScrollbar(s).limit() == 0 {
		return box{}
	}
	return box{a.Width - scrollW, s.top(), scrollW - splitGrab, s.height}
}

func (a *app) inputHit(f *input, x int) cursor {
	pos := 0
	x = (x + f.scroll.pixels(1)) * 64
	face := &a.files
	if f == &a.startName {
		face = &a.heading
	}
	for pos < len(f.text) {
		n, w := a.labelUnit(face, f.text[pos:])
		if x < w/2 || a.dragUnit == dragWords && x < w {
			break
		}
		x -= w
		pos += n
	}
	if a.dragUnit == dragWords {
		if pos == len(f.text) {
			pos = f.prev(pos)
		}
		return cursor{runStart(f, pos, 0), runEnd(f, pos, f.len())}
	}
	return point(pos)
}

func (a *app) dragInput(f *input, x int) {
	c := a.inputHit(f, x-a.grab)
	if a.dragUnit == dragWords {
		c = a.dragStart.through(c)
		f.anchor = c.Anchor
	}
	f.at = c.Head
}

func (a *app) blurSearch() {
	if a.searchFocused() {
		a.focus = "code"
		if a.findFocused() {
			// A sidebar filter takes the focus without closing Find.
			a.focus = "dialog"
		}
		a.paint = true
	}
}

func (a *app) mouse(e event) {
	if a.focus == startNameFocus && e.kind == evDown && a.editorRegion(e.x, e.y) != editorWorkspaceTitle {
		a.endStartName(true)
	}
	if a.drag != "corner" && a.corner.active() {
		a.corner, a.paint = splitCorner{}, true
	}
	if a.web.resizeHover {
		a.web.resizeHover, a.paint = false, true
	}
	a.extensions.input = time.Now()
	a.bindEditor()
	a.syncFind()
	a.setSymbolModifier(e)
	resizing := a.panelResizePress(e)
	if !resizing && e.kind == evDown && a.focus == "commit" && a.gitView != nil && a.dialog == "" && a.settings == nil && !a.popupOpen() {
		l := a.commitLayout()
		if !l.frame.has(e.x, e.y) || l.button.has(e.x, e.y) || l.amend.has(e.x, e.y) {
			a.focus, a.paint = "tree", true
		}
	}
	if a.session != nil && a.groupCapture(e) {
		return
	}
	if a.titleBarMouse(e) {
		return
	}
	if a.checkout != nil && a.gitJob != nil {
		return
	}
	if a.drag == "logo" || a.drag == "window" {
		a.logoMouse(e)
		return
	}
	a.arrow.input(e)
	if a.messageMouse(e) {
		return
	}
	if a.drag == "historyScroll" {
		switch e.kind {
		case evMouse:
			a.mx, a.my = e.x, e.y
			a.dragHistoryTrack(e.x)
			return
		case evUp:
			if e.button != a.dragButton {
				return
			}
			a.drag = ""
			a.paint = true
			e.kind = evMouse
		default:
			return
		}
	}
	// A scrollbar owns motion until its button is released. Skip hover
	// hit tests even when crossing a dialog, the split or a window edge.
	if a.drag != "" {
		if list := a.scrollTarget(a.drag); list.pos != nil {
			switch e.kind {
			case evMouse:
				a.mx, a.my = e.x, e.y
				a.dragList(list, e.y)
				a.paint = true
				return
			case evDown:
				return
			case evUp:
				if e.button != a.dragButton {
					return
				}
				a.drag = ""
				a.paint = true
				// Refresh the hover and cursor at the release position now.
				e.kind = evMouse
			}
		}
	}
	if a.assist != nil && a.assistanceMouse(e) {
		return
	}
	if a.treeMenu == nil && a.commitHint != nil && a.commitHintMouse(e) {
		return
	}
	if a.treeMenu == nil && a.lsp != nil && a.hoverMouse(e) {
		return
	}
	if e.kind == evDown {
		a.macros.replay = nil
	}
	if e.kind == evDown {
		a.keys.stroke = ""
	}
	if e.kind == evDown && a.prefs.customKeys() {
		a.keys.cancelPending()
		defer a.syncKeyboard()
	}
	if e.kind == evDown && a.scanning != nil && !(a.scanning.sidebar && a.clearBox().has(e.x, e.y)) {
		a.cancelScan()
	}
	topBar := a.barHeight()
	searchRow := a.searchRow()
	treeTop := searchRow.y + searchRow.h
	if e.kind == evDown && e.button == 1 && e.x < a.Width-splitGrab && !a.popupOpen() && !a.confirming() {
		if a.globButton().has(e.x, e.y) {
			if a.projectFilter.open {
				a.closeFilter()
			} else {
				a.editGlobs()
			}
			return
		}
		if b := a.searchSteps(); b.has(e.x, e.y) {
			a.stepResult(e.x < b.x+b.w/2)
			return
		}
		if a.pressReplaceRow(e) || a.pressFilterRow(e) {
			return
		}
		if a.searchFilters().has(e.x, e.y) {
			for _, f := range a.searchFilterButtons() {
				if f.has(e.x, e.y) {
					a.toggleSearch(f.id)
				}
			}
			if a.finder.selection {
				a.dialogAction(dismissPanel)
			}
			a.focus = "search"
			return
		}
		if e.y >= a.contentBottom()-a.searchFooterHeight() && e.y < a.contentBottom() {
			if a.sidebarResults() == &a.resultList {
				a.jump(a.resultSelect)
			}
			return
		}
	}
	if !resizing && e.kind == evDown && (!searchRow.has(e.x, e.y) || e.x >= a.Width-splitGrab) {
		// Dismissing a popup can restore the previously focused search field.
		defer a.blurSearch()
	}
	// Keep selecting in the field that owns the press, even over menu rows.
	if a.drag == "input" {
		switch e.kind {
		case evMouse:
			if f := a.form(); f != nil {
				a.mx, a.my = e.x, e.y
				a.dragInput(f, e.x)
				a.setPointer(cursorText)
				a.paint = true
				return
			}
		case evUp:
			if e.button != 1 {
				return
			}
			a.paint = true
			// A release over a palette command must not change its selection.
			if a.picker != nil {
				a.drag = ""
				if a.win != nil && !a.commandLayout().field.has(e.x, e.y) {
					a.win.pointer(cursorArrow)
				}
				return
			}
			e.kind = evMouse
		case evWheel:
			return
		}
		a.drag = ""
	}
	if a.treeMenu != nil {
		a.treeMenuMouse(e)
		// An outside press can dismiss the menu and close Timeline in one click.
		if a.treeMenu == nil && e.kind == evDown && e.button == 1 && a.timelineCloseButton().has(e.x, e.y) {
			a.exitHistoryList()
		}
		return
	}
	if a.naming != nil {
		a.namingMouse(e)
		return
	}
	if a.drag == "select" {
		switch e.kind {
		case evWheel:
			// Wheel coordinates can be stale during pointer capture.
			a.scroll(e)
			return
		case evDown, evUp:
			if e.button != a.dragButton {
				return
			}
		}
	}
	x, y := e.x, e.y
	wasX, wasY := a.mx, a.my
	a.mx, a.my, a.myOffsetPx = x, y, e.yOffsetPx
	if e.kind == evMouse && !a.linkedSymbol.empty() && a.editorSeparatorAt(x, y) {
		a.refreshSymbolLink()
	}
	if e.kind == evDown && a.tabRow.drag != nil {
		a.endTabDrag(false)
	}
	if a.tabRow.drag != nil {
		switch {
		case e.kind == evMouse:
			a.moveTabDrag(time.Now())
			a.paint = true
		case e.kind == evUp && e.button == 1:
			if drop := a.groupDrop(); drop.split {
				a.endTabDrag(false)
				a.beginGroups()
				drop.to = a.groups.focus
				a.dropGroupTab(&groupDrag{from: drop.to, tab: a.current()}, drop)
			} else {
				a.endTabDrag(true)
			}
		}
		return
	}
	if a.picker != nil {
		a.paletteMouse(e)
		return
	}
	if e.button == 1 && a.link != (editorLink{}) {
		if e.kind == evUp {
			a.releaseLink(x, y)
			return
		}
		if e.kind == evDown {
			a.link = editorLink{}
		}
	}
	if e.kind == evDown && a.settings == nil && a.gotoOpen() && !a.dialogLayout().panel.has(x, y) {
		a.dialogAction(dismissPanel)
		return
	}
	if !a.zen && a.termVisible() && a.terminalMouse(e) {
		// The terminal handles motion over its text without repainting.
		// Clear the previous tab, toolbar or divider hover on the way in.
		if e.kind == evMouse && (a.terminalBar().has(wasX, wasY) || a.term.dividerAt(wasX, wasY, a.contentBottom()) != 0 ||
			a.terminalScrollbarAt(wasX, wasY) != a.terminalScrollbarAt(e.x, e.y)) {
			a.paint = true
		}
		return
	}
	if e.kind == evDown && e.button == 1 && a.timelineCloseButton().has(x, y) {
		a.exitHistoryList()
		return
	}
	if e.kind == evDown && a.timelineFilterButton().has(x, y) {
		a.timelineMenu(e)
		return
	}
	if a.cornerMouse(e) || (a.web.client != nil || a.web.width > 0) && a.webMouse(e) {
		a.status.copied = false
		return
	}
	if a.settings == nil && a.statusMouse(e, wasY) {
		return
	}
	doubleClick := e.button == 1 && e.clicks == 2
	commit := ""
	if e.kind == evDown {
		a.hexHigh = 0
		a.dragButton = e.button
		a.dragUnit = dragChars
		quick := a.quickClick
		a.quickClick = ""
		commit, a.quickCommit = a.quickCommit, ""
		if a.logoArea().has(x, y) && !a.popupOpen() && !a.confirming() {
			if e.button == 1 {
				a.pressTitleBar(e)
			} else {
				a.pressLogo(e)
			}
			return
		}
		if a.settings == nil && x < a.Width-splitGrab && y < searchRow.y {
			return
		}
		// Quick Open hides its results on the first click. Don't send
		// the second click to the tree row that just appeared under it.
		if doubleClick && quick != "" && quick == a.activeName() && x < a.Width && y >= treeTop {
			a.keepPreview()
			return
		}
	}
	// The bottom divider overlaps the last few pixels of docked Find.
	resizeFind := a.findOpen() && (resizing || a.drag == "problemSplit" || a.drag == "split" || a.drag == "graphSplit")
	if a.settings == nil && !resizeFind && (a.confirming() || a.gotoOpen() || a.findOpen()) && a.dialogMouse(e, wasX, wasY, a.dialogAction) {
		return
	}
	if e.kind == evDown && a.settings == nil {
		a.finder.diff.repeat = false
		if !resizing && a.findFocused() && (a.overview() != nil || a.compactReview()) {
			a.blurFind()
		}
	}
	if a.settings == nil && a.groupMouse(e) {
		return
	}
	if a.settings == nil && a.scopeMouse(e, wasX, wasY) {
		return
	}
	if a.settings == nil && a.dialog == "" && (a.pageMouse(e) || a.overviewMouse(e)) {
		return
	}
	if a.settings == nil && a.dialog == "" && a.gitView != nil && (a.commitMouse(e) || a.reviewMouse(e) || a.diffMouse(e)) {
		return
	}
	if e.kind == evWheel {
		if a.settings == nil && a.scrollRebase(e) {
			return
		}
		a.scroll(e)
		return
	}
	if a.settings != nil {
		a.settingsMouse(e)
		return
	}
	if a.drag == "outputSelect" && (e.kind == evUp || e.kind == evMouse) {
		a.selectOutput(e)
		return
	}
	if e.kind == evUp {
		// The edge can stop short of the pointer. Clear its highlight.
		a.paint = a.paint || a.drag == "split" || a.drag == "problemSplit" || a.drag == "mergeSplit"
		a.drag = ""
		if e.button == 1 && a.pressed != noButton {
			a.releaseButton(x, y)
		}
		return
	}
	d := a.doc()
	if e.kind == evMouse {
		a.mouseMotion(e, wasX, wasY, topBar, searchRow, d)
		return
	}
	if e.kind != evDown {
		return
	}
	// Hit-test against the frame under the pointer before clearing bounce.
	// Start any new track motion only after cancelling the old one.
	var afterHit func()
	delegated := false
	defer func() {
		if !delegated {
			a.finishPress(&afterHit)
		}
	}()
	a.paint = true
	button := a.strip.hit(x, y)
	if button >= leftPanelButton {
		if e.button == 1 && button == settingsButton {
			afterHit = a.toggleSettings
		} else if e.button == 1 && button == newTabButton {
			afterHit = a.newUntitled
		} else if e.button == 1 {
			a.pressed = button
		}
		return
	}
	if a.dialog != "" && !(resizing && a.findFocused()) {
		if a.confirming() || a.dialog == "conflict" {
			return
		}
		if a.findFocused() {
			a.blurFind()
		} else {
			a.dialogAction(dismissPanel)
		}
	}
	if a.onSplit(x) {
		if doubleClick {
			full := a.maxSidebarWidth()
			if a.Width >= full {
				a.SidebarShare = defaultSidebarShare
				a.fitSidebar()
			} else {
				a.resizeSidebar(full)
			}
			a.resizeWebTab()
		} else {
			a.drag = "split"
		}
		return
	}
	if after, ok := a.problemsPress(e, doubleClick); ok {
		afterHit = after
		return
	}
	if x < a.Width {
		delegated = true
		a.sidebarPress(e, searchRow, doubleClick, commit)
		return
	}
	if y < topBar {
		if a.tabRow.profile.contains(a.guest, x, y) {
			a.guestPress(e)
			return
		}
		if _, ok := a.tabAt(x, y); !ok && a.overOverviewTab(x, y) {
			a.overviewPress(e)
			return
		}
		if e.button == 3 && button == noButton {
			a.openTabMenu(x, y)
			return
		}
		if area, ok := a.tabAt(x, y); ok && area.idx < len(a.Tabs) {
			if e.button == 2 {
				a.removeTab(area.idx, true)
			} else if e.button == 1 && a.tabClose(area.box).has(x, y) {
				a.link.close = a.Tabs[area.idx]
				a.link.discard = e.ctrl
			} else {
				a.switchTab(area.idx)
				if doubleClick {
					a.keepPreview()
				}
				if e.button == 1 && (len(a.Tabs) > 1 || a.doc() != nil) {
					a.tabRow.drag = &tabDrag{press: x, grab: x - area.x, grabY: y - area.y}
				}
			}
			return
		}
		if e.button == 1 {
			a.pressed = button
		}
		return
	}
	delegated = true
	a.editorPress(e, topBar, doubleClick, d)
}

// Keep the action local to each hit test so click closures stay on the stack.
func (a *app) finishPress(afterHit *func()) {
	a.stopScroll()
	if action := *afterHit; action != nil {
		action()
	}
}

func (a *app) dialogMouse(e event, oldX, oldY int, action func(dialogPart)) bool {
	l := a.dialogLayout()
	inside := l.panel.has(e.x, e.y)
	modal := a.confirming() || a.dialog == "ssh"
	id := l.hit(e.x, e.y)
	if a.disabledPart(id) {
		id = noPart
	}
	switch e.kind {
	case evWheel:
		return modal || inside
	case evMouse:
		if l.panel.has(oldX, oldY) || inside || a.dialogPressed != noPart {
			a.paint = true
		}
		if inside || a.gotoOpen() || modal && e.y >= a.barHeight() {
			icon := cursorArrow
			if id == queryField || id == replaceField {
				icon = cursorText
			} else if id != noPart {
				icon = cursorHand
			}
			a.setPointer(icon)
			return true
		}
	case evDown:
		if !inside {
			return modal && a.strip.hit(e.x, e.y) < minimizeButton
		}
		if e.button != 1 {
			return true
		}
		a.stopScroll()
		a.paint = true
		if id == queryField || id == replaceField {
			if a.dialog == "" {
				a.dialog = a.findMode()
			}
			if id == replaceField {
				a.focus = "replacement"
				a.uncoverMatch()
			} else {
				a.focus = "dialog"
			}
			a.clickInput(a.form(), l.textBox(id), e)
		} else {
			a.dialogPressed = id
		}
		return true
	case evUp:
		if e.button == 1 && a.dialogPressed != noPart {
			pressed := a.dialogPressed
			a.dialogPressed = noPart
			a.paint = true
			if id == pressed {
				action(id)
			}
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
