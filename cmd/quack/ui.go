package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	minSidebarWidth     = 150
	defaultSidebarShare = .27 // of the window
	oldSidebarWidth     = 260 // the default when projects saved it in pixels
)

// Start each frame with the full window width. Ombrine takes space from
// the editor after the project sidebar has been sized.
func (a *app) layoutSidebars() {
	a.web.width, a.web.panelHeight = 0, 0
	if a.zen {
		a.Width = 0
		return
	}
	a.fitSidebar()
	if a.LeftSidebarHidden && a.settings == nil && a.welcome == nil {
		if a.leftPanelFocused() {
			a.LeftSidebarHidden = false
		} else {
			a.Width = 0
		}
	}
	a.reserveWebSide()
	a.reserveWebTab()
}

func (a *app) windowWidth() int {
	if a.settingsWindow() {
		return a.w
	}
	return a.w + a.web.width
}

// Follow the window at the chosen share. Limits only affect the width on
// screen, so a small window doesn't change the share for a larger one.
func (a *app) fitSidebar() {
	windowWidth := a.windowWidth()
	if a.SidebarShare <= 0 || a.SidebarShare >= 1 {
		a.SidebarShare = defaultSidebarShare
		if a.Width != oldSidebarWidth && windowWidth > 0 {
			a.SidebarShare = min(.9, float64(a.Width)/float64(windowWidth))
		}
	}
	a.Width = clamp(int(math.Round(a.SidebarShare*float64(windowWidth))), minSidebarWidth, a.maxSidebarWidth())
}

func (a *app) resizeSidebar(width int) {
	a.Width = clamp(width, minSidebarWidth, a.maxSidebarWidth())
	a.SidebarShare = float64(a.Width) / float64(max(1, a.windowWidth()))
}

func (a *app) maxSidebarWidth() int {
	return max(minSidebarWidth, a.w-300)
}

// Field lines follow the UI font, independent of document zoom and leading.
func (a *app) fieldLine() int {
	if a.painter == nil {
		return int(math.Ceil(a.prefs.InterfaceSize)) + 6
	}
	return max(a.fileLine, int(math.Ceil(a.prefs.InterfaceSize))+6)
}

func (a *app) barHeight() int {
	if a.zen {
		return 0
	}
	return max(bar, a.fieldLine()+tabTop+4)
}

func (a *app) caretFocused() bool {
	return a.passive == nil && a.focused && a.treeMenu == nil && a.status.menu == 0
}

func (a *app) inputBox(f *input, r box, placeholder string, focused bool) {
	old := a.clip
	if focused && f != &a.startName && a.prefs.KeyboardMode == vimMode && r.w >= 92 {
		mode := a.modeLabel()
		if r.w < 146 {
			mode = mode[:1]
		}
		r.w -= a.modeBadge(r.x+r.w, r.y+r.h/2, mode, a.fg.opacity(15)) + 5
	}
	a.clip = r
	font := &a.files
	mid := r.y + r.h/2
	y, h := mid+a.fileBaseline, min(r.h, a.fieldLine())
	if f == &a.startName {
		font = &a.heading
		y, h = mid+9, r.h-2
	}
	top := mid - h/2
	x := r.x + 1
	if len(f.text) == 0 {
		left := x
		if focused {
			left += 3
		}
		a.label(font, left, y, placeholder, a.muted)
	}
	at := a.width(font, f.text[:f.at])
	// Only the focused field can move its caret. Hit testing uses the
	// same intermediate offset as the text being drawn.
	if focused {
		pad := 6
		var width int
		if f == &a.startName {
			// The centered heading leaves four pixels after the text.
			// Measure it as one run so moving the caret can't change its extent.
			pad = 4
			width = a.width(font, f.text)
		} else {
			width = at + a.width(font, f.text[f.at:])
		}
		s := scrollList{pos: &f.scroll, stride: 1, height: r.w, count: width + pad, motion: &a.fieldMotion}
		if f == &a.startName && s.limit() == 0 {
			f.scroll = 0
			if a.fieldMotion.pos == s.pos {
				a.fieldMotion = wheelMotion{}
			}
		} else {
			a.revealRange(s, max(0, at-2), at+pad, 0)
		}
	}
	x -= f.scroll.pixels(1)
	if focused && f.at != f.anchor {
		anchor := a.width(font, f.text[:f.anchor])
		a.rounded(box{x + min(at, anchor), top, abs(at - anchor), h}, h/6, a.selection)
	}
	a.label(font, x, y, f.text, a.fg)
	if focused && a.caretFocused() {
		a.caretLine(x+at, top, h)
	}
	a.clip = old
}

func (a *app) fileIcon(x, y int, name string) {
	a.fileIconAt(x, y, y+4, name)
}

// Letter prefixes follow the label baseline. The fallback icon stays centered.
func (a *app) fileIconAt(x, y, baseline int, name string) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	c := a.dim
	switch ext {
	case "go":
		c = a.teal
	case "tsx", "ts", "mts", "cts":
		ext = "ts"
		c = a.blue
	case "js", "jsx", "mjs", "cjs", "json":
		ext = "js"
		c = a.gold
	case "css", "rs", "py", "sh":
		c = a.purple
	case "html", "cpp", "c", "h":
		c = a.red
	case "md":
		c = a.green
	}
	if len(ext) > 2 || len(ext) == 0 {
		a.icon(iconFile, x+7, y, c)
	} else {
		a.note(x, baseline, strings.ToUpper(ext), c)
	}
}
func (a *app) drawSearch() {
	row := a.searchRow()
	if f := a.historyField(); f != nil {
		a.drawHistorySearch(row, f)
		return
	}
	mid := row.y + row.h/2
	field := a.searchBox()
	ph, short, icon, tint := "Search project", "Search", iconSearch, a.dim
	if folder := a.options.Folder; folder != "" {
		slash := string(filepath.Separator)
		ph = "Search " + folder + slash
		if a.width(&a.files, ph)+3 > field.w {
			ph = "Search " + filepath.Base(folder) + slash
		}
	}
	if a.quick {
		ph, short, icon, tint = "Quick open", "Open", iconQuickOpen, a.blue
		if a.quickSymbols {
			ph, short = "Search symbols", "Symbols"
		} else if a.quickCompare {
			ph, short = "Compare with file", "Compare"
		}
	}
	showIcon := a.showSearchIcon()
	if showIcon {
		a.icon(icon, row.x+18, mid, tint)
	}
	if scope := a.quickScope(); scope != "" {
		a.note(row.x+34, mid+4, scope, a.blue)
		a.leftLine(field.x-8, mid-9, 18, a.border)
	}
	if a.search.text == "" && a.width(&a.files, ph)+3 > field.w {
		ph = short
		if a.width(&a.files, ph)+3 > field.w {
			ph = ""
			if !showIcon && a.focus != "search" {
				a.icon(icon, row.x+18, mid, tint)
			}
		}
	}
	a.inputBox(&a.search, field, ph, a.focus == "search")
	if a.searchOpen() {
		if over := a.hoverSearchClear(); !over && a.searchRunning() && a.spinnerFrame > 0 {
			a.drawSearchSpinner(a.Width-18, mid)
		} else {
			a.drawSearchClear(mid, over)
		}
	}
	a.bottomLine(0, row.y+row.h, a.Width, a.border)
	a.underline(row, a.focus == "search")
}

func (a *app) drawSearchClear(mid int, over bool) {
	a.closeButton(box{a.Width - 30, mid - 12, 24, 24}, over)
}

func (a *app) sidebar() {
	if a.Width == 0 {
		return
	}
	p, staged := a.sidebarPanes()
	a.fill(0, 0, a.Width, a.h, a.pane)
	a.fill(0, 0, a.Width, p.header, a.top)
	if a.frameStyle() == macFrame {
		a.bottomLine(0, a.barHeight(), a.Width, a.border)
	}
	a.drawSearch()
	if a.rebaseShown() {
		a.drawRebase()
	} else if a.viewShown() {
		a.drawView()
	} else if a.history != nil && a.sidebarResults() == nil {
		a.drawHistory(p.scrollList)
	} else {
		a.drawSidebarPane(p)
	}
	if staged.pos != nil {
		a.drawSidebarPane(staged)
		if a.changesRepo() == nil {
			a.drawCommit()
		}
	}
	a.drawConflicts()
	a.drawGraphPanel()
	a.drawSearchOptions()
	start := a.searchRow().y
	a.rightLine(a.Width, start, a.h-start, a.border)
}

// Center the highlight on the idle divider with one device pixel on either side.
const handlePixels = 3

func (p *painter) highlightPanelHandle(b box) {
	r := p.drawRect(b)
	p.emit(r.x, r.y-handlePixels/2, r.w, handlePixels, -1, 0, p.blue)
}

func (a *app) highlightSidebarHandle(center, top, bottom int) {
	y := a.drawY(top)
	a.emit(center-handlePixels/2, y, handlePixels, a.drawY(bottom)-y, -1, 0, a.blue)
}

// Highlight a resize handle above everything in the window except popups.
// Draw this after the parts that a loading file keeps from the last frame.
func (a *app) drawHandles() {
	if t := a.term; a.termVisible() && len(t.sections) > 1 {
		i := 0
		if a.drag == "termSplit" {
			i = t.divider
		} else if a.drag == "" && !a.popupOrDialog() {
			i = t.dividerAt(a.mx, a.my, a.contentBottom())
		}
		if i > 0 && i < len(t.sections) {
			b := t.sections[i].strip
			a.highlightSidebarHandle(a.drawX(b.x), b.y, a.contentBottom())
		}
	}
	if b := a.graphBar(); b.h > 0 && (a.corner.graph || a.drag == "graphSplit" || a.overSidebar(a.graphHandle())) {
		a.highlightPanelHandle(b)
	}
	if b := a.problemsPanel(); b.h > 0 && (a.corner.bottom || a.drag == "problemSplit" || a.overTool(a.problemsHandle()) && !a.overProblemsButton(a.mx, a.my)) {
		a.highlightPanelHandle(b)
	}
	if a.corner.active() && a.corner.side && !a.corner.right || a.drag == "split" || a.drag == "" && a.onSplit(a.mx) && !a.popupOpen() && !a.confirming() {
		a.highlightSidebarHandle(a.drawX(a.Width)-1, a.searchRow().y, a.contentBottom())
	}
}

func (a *app) drawGitHeader(p sidebarPane, hover bool) {
	e := a.entries[p.first-1]
	title := e.gitSection()
	count, color, icon := a.changesStatus().workCount, a.gitChanged, iconPencil
	if e.staged {
		count, color, icon = len(a.changesStatus().staged), a.gitNew, iconCheck
	}
	heading := a.beginPanelHeader(box{0, p.header, a.Width, p.inset})
	fold := a.gitFoldButton(p)
	overFold := hover && fold.has(a.mx, a.my)
	bg := a.top
	if a.review != nil && a.review.item == e {
		bg = a.active
	}
	if hover && !overFold && a.clip.has(a.mx, a.my) {
		bg = bg.mix(a.fg, 14)
	}
	if bg != a.top {
		a.fillBox(heading.box, bg)
	}
	if e.staged {
		a.topLine(0, p.header, a.Width, a.border)
	}
	if a.focus == "tree" && a.treeSelect == p.first-1 {
		a.fill(0, p.header, 2, p.inset, a.blue)
	}
	mid := heading.mid
	font := &a.small
	n := strconv.Itoa(count)
	x, right := 34, a.Width-30-a.width(font, n)
	// Give the label and count priority on narrow sidebars.
	if x+a.width(font, title)+6 <= right {
		a.icon(icon, 19, mid, a.dim)
	} else {
		x = 12
	}
	end := a.label(font, x, mid+4, title, a.fg)
	a.label(font, min(end+12, right), mid+4, n, color)
	a.toolIcon(fold, foldIcon(a.expanded(e)), overFold, false)
	heading.finish()
}

func (a *app) treeKind(e entry) gitKind {
	if a.gitView != nil {
		if e.dir {
			return gitClean
		}
		if e.staged {
			return a.changesStatus().staged[e.name].kind
		}
		return a.changesStatus().paths[e.name].work
	}
	g, name := a.displayGit(e.name)
	kind := g.mark(name).kind
	if e.dir {
		kind = max(kind, g.folders[name])
	}
	return kind
}

func (a *app) treeColors(e entry, kind gitKind) (label, marker ink) {
	marker = a.gitColor(kind)
	if kind == gitIgnored || !e.dir && kind != gitClean {
		return marker, marker
	}
	if kind == gitUntracked {
		if g, name := a.displayGit(e.name); g.untrackedDir(name) {
			return marker, marker
		}
	}
	return a.fg, marker
}

// A picker owns the pointer over the entire sidebar, including scrollbars
// and the file list inside a Git commit.
func (a *app) sidebarHover() bool {
	return a.mx >= 0 && a.mx < a.Width-splitGrab && a.drag == "" && !a.popupOpen() && !a.confirming()
}

func (a *app) overSidebar(b box) bool { return a.sidebarHover() && b.has(a.mx, a.my) }

// The edge of the branch panel reaches over the rows above it.
func (a *app) rowHover() bool { return a.sidebarHover() && !a.graphHandle().has(a.mx, a.my) }

func (a *app) drawSidebarPane(p sidebarPane) {
	s := p.scrollList
	topBar := s.top()
	s.bound()
	if a.naming != nil {
		a.revealTreeItem(p, a.naming.row, 0)
	}
	track := a.sidebarTrack(s)
	hover := a.rowHover()
	onTrack := hover && track.has(a.mx, a.my)
	onRows := hover && !onTrack
	if p.first > 0 {
		a.drawGitHeader(p, onRows)
	}
	a.clip = box{0, topBar, a.Width, s.height}
	if track.w > 0 {
		a.clip.w = track.x
	}
	view := a.sidebarResults()
	searching := view != nil
	maxLine := 0
	entryH := s.stride
	shift := s.shift(a.scale)
	first, separatorPx := s.index(topBar-1), 0
	if searching {
		maxLine = view.maxLine()
	} else {
		a.muteProblems()
		for level := 0; ; level++ {
			idx, y, pushing := a.stickyFolder(p, level)
			if idx < 0 {
				break
			}
			if pushing {
				a.shiftY = shift
			}
			a.drawTreeRow(p, idx, level, y, onRows && a.my >= a.clip.y && a.my < y+entryH)
			separatorPx = a.drawY(y + entryH)
			if pushing {
				// The incoming row and the separator share the same pixel
				// edge. Skip the child covered by the outgoing header.
				separatorPx = clamp(separatorPx, a.px(a.clip.y), a.px(a.clip.y+entryH))
				first = s.index(y + entryH)
				break
			}
			a.clip.y = y + entryH
			a.clip.h = topBar + s.height - a.clip.y
			first = s.index(a.clip.y - 1)
		}
	}
	a.shiftY = shift
	origin := s.origin()
	for i := first; i < s.count; i++ {
		y, height := origin+s.rowTop(i), s.rowHeight(i)
		if y > topBar+s.height {
			break
		}
		over := onRows && a.clip.has(a.mx, a.my) && a.my >= y && a.my < y+height
		if searching {
			if view.results[i].group && !over && i != view.resultSelect {
				a.fill(0, y, a.Width, entryH, a.pane.mix(a.fg, 13))
			}
			a.drawRowHighlight(y, height, i == view.resultSelect, over)
			a.drawSearchResult(view, i, y+entryH/2, maxLine, height > entryH)
			continue
		}
		idx, depth := a.treeRow(p, i)
		if idx < 0 {
			a.drawNaming()
			continue
		}
		a.drawTreeRow(p, idx, depth, y, over)
	}
	a.shiftY = scrollShift{}
	if separatorPx > a.px(topBar) {
		a.emit(0, separatorPx, a.px(a.clip.w), 1, -1, 0, a.border)
	}
	a.clip = box{0, topBar, a.Width, s.height}
	if s.count == 0 && s.height > 0 {
		if p.first > 0 {
			label := "No unstaged files"
			if a.entries[p.first-1].staged {
				label = "No staged files"
			}
			a.emptyPanelLabel(0, topBar, a.Width, label)
		} else {
			label := "Empty folder"
			if searching {
				label = "No matches"
			}
			mid := topBar + treePad + entryH/2
			a.label(&a.files, 15, mid+a.fileBaseline, a.fitName(&a.files, label, a.Width-24), a.dim)
		}
	}
	a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == p.scrollMode() || onTrack)
	if searching && view.searchInfo != "" {
		top := topBar + s.height
		bottom := a.contentBottom() - a.searchFooterHeight()
		a.clip = box{0, top, a.Width, bottom - top}
		mid := (bottom + top) / 2
		a.fill(0, top, a.Width, a.contentBottom()-top, a.top)
		a.label(&a.files, 12, mid+a.fileBaseline, a.fitName(&a.files, view.searchInfo, a.Width-24), a.gold)
	}
	a.full()
}

func (a *app) drawRowHighlight(y, height int, selected, over bool) ink {
	if selected {
		a.fill(0, y, a.Width, height, a.active)
		a.fill(0, y, 2, height, a.blue)
		return a.active
	} else if over {
		a.fill(0, y, a.Width, height, a.hover)
		return a.hover
	}
	return a.pane
}

func (a *app) drawTreeRow(p sidebarPane, idx, depth, y int, over bool) {
	e := a.entries[idx]
	selected := false
	switch {
	case a.treeMenu != nil:
		selected = e == a.treeMenu.item
	case a.trash != nil:
		selected = e.name == a.trash.name
	case a.focus == "tree":
		selected = idx == a.treeSelect
	case a.review != nil:
		selected = e == a.review.item
	case a.naming == nil:
		selected = !e.staged && e.name != "" && e.name == a.activeName()
	}
	entryH := p.stride
	bg := a.drawRowHighlight(y, entryH, selected, over)
	mid := y + entryH/2
	baseline := mid + a.fileBaseline
	x := 12 + depth*16
	severity := 0
	if e.dir {
		icon := iconRight
		if a.expanded(e) {
			icon = iconDown
		} else {
			severity = a.session.problems.folders[e.name]
		}
		a.icon(icon, x+7, mid, a.dim)
	} else {
		a.fileIcon(x, mid, e.name)
	}
	kind := a.treeKind(e)
	color, marker := a.treeColors(e, kind)
	clip := a.clip
	name := filepath.Base(e.name)
	if kind > gitIgnored {
		// Reserve the right gutter for the marker, even on long names.
		cx := a.Width - 21
		if e.dir {
			a.icon(iconDot, cx, mid, marker)
		} else {
			badge := kind.badge()
			a.noteCenter(cx, mid+4, badge, marker)
		}
		a.clip.w = cx - 11
		if a.canStageRow(e) {
			// In a narrow sidebar the name comes first, except under
			// the pointer or on the selected row.
			if b := a.stageBox(p.scrollList, idx-p.first); selected || over || b.x-2-x-24 >= 40 {
				a.drawStageButton(b, e, selected || over)
				a.clip.w = b.x - 2
			}
		}
	}
	left := x + 24
	room := a.clip.w - left
	if !e.dir && kind != gitDeleted {
		severity = a.session.problems.severity(e.name)
	}
	const badgeSpace = 24 // gap, 14px badge and right padding
	showBadge := severity != 0 && room >= badgeSpace+a.width(&a.files, "…")
	if showBadge {
		room -= badgeSpace
	}
	branchEnd := 0
	if a.workspace != nil && e.depth == 0 && e.dir && a.workspace.byKey[e.name] != nil {
		f := a.workspace.byKey[e.name]
		f.branchBadge = box{}
		status := f.failure
		if status == "" && f.pending != nil && f.listing == nil {
			status = "Connecting…"
		}
		if status != "" {
			status = a.fitLabel(&a.small, status, room/2, ellipsisEnd)
			w := a.width(&a.small, status)
			a.label(&a.small, left+room-w-9, baseline, status, a.dim)
			room -= w + 18
		}
		name = f.shortName()
		right := left + room - 9
		if status == "" {
			name = a.drawFolderBranch(f, left, mid, right-left, entryH, bg, over)
			branchEnd = f.branchBadge.x + f.branchBadge.w
		}
		if f.ssh != nil {
			host := " · " + strings.TrimPrefix(f.ssh.authority(), "ssh://")
			label := a.fitLabel(&a.files, name, room-9, ellipsisEnd)
			left = a.label(&a.files, left, baseline, label, color)
			left = max(left, branchEnd)
			host = a.fitName(&a.small, host, right-left)
			a.label(&a.small, left, baseline, host, a.dim)
			a.clip = clip
			return
		}
		name = a.fitName(&a.files, name, room-9)
	} else if kind > gitIgnored || showBadge {
		name = a.fitName(&a.files, name, room)
	}
	end := a.label(&a.files, left, baseline, name, color)
	if !e.dir && kind == gitDeleted {
		a.fill(left, mid, end-left, 1, color)
	} else if severity != 0 {
		accent := a.diagnosticColor(severity)
		a.drawSquiggle(left, left, end, y+entryH-1, accent)
		if showBadge {
			a.badge(max(end, branchEnd)+13, mid, 7, problemIcon(severity), accent)
		}
	}
	a.clip = clip
}

// Report unsaved edits to files. Unnamed tabs stay in the session until
// the user picks a name, so nothing else waits for them.
func (a *app) hasDrafts() bool {
	for _, t := range a.Tabs {
		if !t.Untitled && t.dirty() {
			return true
		}
	}
	return false
}

// Keep the document usable. A loaded tab gets a brief notice. A session
// tab without a buffer shows the original path until it can be opened.
func (a *app) missingFilePanel(t *tab, bottom int) {
	topBar := a.barHeight()
	hint := "Restore the file, then run Refresh Files."
	if s := a.shortcutLabel("Ctrl+R"); s != "" {
		hint = "Restore the file, then press " + s + "."
	}
	w := a.width(&a.small, hint) + 56
	b := box{a.w - w - 12, bottom - 72, w, 60}
	if t.doc == nil {
		b.w = min(a.w-a.Width-24, max(w, a.width(&a.ui, t.Name)+56))
		b.h += 26
		b.x = a.Width + (a.w-a.Width-b.w)/2
		b.y = topBar + (bottom-topBar-b.h)/2
	}
	a.panel(b, 9)
	a.badge(b.x+20, b.y+20, 12, iconFile, a.red)
	a.text(b.x+39, b.y+25, missingFileTitle, a.red)
	if t.doc == nil {
		a.text(b.x+39, b.y+49, a.fitName(&a.ui, t.Name, b.w-54), a.fg)
	}
	a.note(b.x+39, b.y+b.h-15, hint, a.fg)
}

// Editor popups float over all panes, including both sidebars and the dock.
func (a *app) popupSpace(anchor box) (left, right, above, below int) {
	return 6, a.windowWidth() - 6, anchor.y - a.barHeight(), a.contentBottom() - anchor.y - anchor.h
}

// Keep the editor layout width unchanged while painting window overlays.
func (a *app) clipWindow() {
	a.clip = box{0, 0, a.windowWidth(), a.h}
}

func (a *app) overlay() {
	if a.confirming() {
		a.drawConfirmation(a.dialogLayout())
		a.full()
		return
	}
	if a.findOpen() {
		a.findPanel(a.dialogLayout())
	} else if a.gotoOpen() {
		a.clipWindow()
		if a.dialog == "saveAs" {
			a.saveAsPanel(a.dialogLayout())
		} else {
			a.gotoPanel(a.dialogLayout())
		}
		a.full()
	} else if a.dialog == "conflict" {
		a.conflictPanel()
	}
	a.drawNotice()
}

func (a *app) conflictPanel() {
	d := a.doc()
	if d == nil || len(d.conflict) == 0 {
		return
	}
	title := fmt.Sprintf("Unresolved edit at byte %d   %.64q", d.conflict[0].At, d.conflict[0].Add)
	r := a.centeredPanel(max(625, 60+a.width(&a.ui, title)), 82, 8)
	r.y = a.barHeight() + 7
	a.clipWindow()
	a.panel(r, 10)
	a.clip = r
	a.badge(r.x+24, r.y+23, 12, iconWarning, a.gold)
	a.text(r.x+46, r.y+28, a.fitName(&a.ui, title, r.w-60), a.fg)
	a.divider(r.x+14, r.y+42, r.w-28)
	action := "Insert"
	if d.binary() {
		action = "Overwrite"
	}
	x := r.x + 14
	for _, item := range []struct{ key, label string }{
		{"C", "Copy"}, {"I", action + " at cursor"}, {"D", "Discard"}, {"Esc", "Cancel"},
	} {
		keys := a.shortcutWidth(item.key)
		a.drawShortcut(x, r.y+60, keys, item.key, a.blue, false, false)
		x += keys
		x = a.note(x+7, r.y+65, item.label, a.fg) + 18
	}
	a.full()
}

func (a *app) drawNotice() {
	topBar := a.barHeight()
	t := a.current()
	s, id := a.notice, a.noticeIcon
	if a.naming != nil && a.naming.problem != "" {
		s, id = a.naming.problem, iconWarning
	}
	if a.waiting {
		s, id = "Waiting for the server…  Esc to cancel", iconClock
	}
	if s == "" && a.macros.recording != nil {
		s, id = "Recording macro", iconClock
	}
	if s == "" && a.macros.replay != nil {
		s, id = "Replaying macro · Esc to stop", iconClock
	}
	if s == "" && a.scanning != nil && !a.scanning.sidebar && a.scanning.labelAt.IsZero() {
		s, id = "Searching…  Esc to cancel", iconClock
	}
	if s == "" && a.saving != nil && a.saving.labelAt.IsZero() {
		s, id = "Saving…", iconClock
		if a.saving.slow {
			s += "  Esc to stop"
		}
	}
	if s == "" && a.checkout != nil && a.gitJob != nil && a.checkoutLabelAt.IsZero() {
		s, id = "Switching to "+a.checkout.target()+"…", iconClock
		if a.canCancelGit() {
			s += "  Esc to cancel"
		}
	}
	if s == "" && (a.quit || a.closeProject) && a.canCancelGit() {
		s, id = "Waiting for Git…  Esc to cancel", iconClock
	}
	if s == "" && a.moving != nil {
		s, id = "Renaming folder…", iconClock
	}
	if s == "" && a.copying != nil {
		s, id = "Copying…", iconClock
	}
	if t != nil && s == "" {
		if t.download != nil && a.hold.at.IsZero() {
			s, id = t.download.progress(), iconClock
		} else if t.problem != "" && !t.missing {
			s, id = t.problem, iconWarning
		} else if t.doc != nil && len(t.doc.conflict) > 0 {
			s, id = "Unresolved edits   Ctrl+Shift+R", iconWarning
		} else if t.doc != nil && t.doc.src.ready != nil && a.hold.at.IsZero() {
			s, id = "Indexing…", iconClock
		}
	}
	if s == "" {
		return
	}
	bottom := a.editorBottom()
	if a.gotoOpen() && a.dialog != "saveAs" || a.findOpen() {
		bottom = a.dialogLayout().panel.y
	}
	if a.status.menu != 0 {
		bottom = min(bottom, a.statusLayout().panel.y)
	}
	if s == missingFileTitle {
		if t != nil && t.missing && t.doc != nil {
			a.missingFilePanel(t, bottom)
		}
		return
	}
	// If there is no document to draw, show its load error in the
	// empty editor instead of duplicating it in a corner notification.
	center := t != nil && t.doc == nil && (s == t.problem || t.download != nil && a.notice == "" && !a.waiting)
	space := a.w
	if center {
		space -= a.Width
	}
	s = a.fitName(&a.ui, s, space-84)
	w := a.width(&a.ui, s) + 58
	b := box{a.w - w - 12, max(topBar, bottom-54), w, 42}
	if center {
		b.x, b.y = a.Width+(space-w)/2, topBar+(bottom-topBar-b.h)/2
	}
	a.noticePanel(b, s, id)
}

// Settings covers the editor, so leave out messages about the open file.
func (a *app) drawSettingsNotice() {
	s, id := a.notice, a.noticeIcon
	if s == "" && a.extensions.stopFetch != nil {
		s, id = "Downloading the extension…", iconClock
	}
	if s == "" || s == missingFileTitle {
		return
	}
	s = a.fitName(&a.ui, s, a.w-84)
	w := a.width(&a.ui, s) + 58
	a.noticePanel(box{a.w - w - 12, max(a.barHeight(), a.h-54), w, 42}, s, id)
}

func (a *app) noticePanel(b box, s string, id symbol) {
	accent := a.blue
	switch id {
	case iconCheck:
		accent = a.green
	case iconWarning:
		accent = a.red
	}
	a.panel(b, 11)
	a.badge(b.x+21, b.y+21, 12, id, accent)
	a.text(b.x+42, b.y+26, s, a.fg)
}

// The welcome animation has its own buffer. Keep the controls, project
// names and glyphs on the GPU until an input or a resize changes them.
func (a *app) replayFrame() {
	for slot, p := range a.web.panes {
		if p != nil && p.area.w > 0 {
			a.win.webThumbs(slot, p, max(2, a.px(4)))
		}
	}
	if a.welcome != nil && a.settings == nil && a.win.pondProgram != 0 {
		a.drawPond(a.welcomeLayout())
	}
	a.win.drawBatch(a.blink.fade)
	a.win.present()
}

// Mouse events stop at a popup, but the views underneath also check the
// pointer while painting. Hide it from those views until the popup draws.
func (a *app) drawBehindPopups(draw func()) {
	x, y := a.mx, a.my
	card := a.activeHoverCard()
	if card != nil && (card.panel.has(x, y) || a.hoverDrag() || card.copyDown != 0) ||
		a.assist != nil && (a.assist.panel.has(x, y) || a.drag == "completionScroll") {
		a.mx, a.my = -1, -1
		defer func() { a.mx, a.my = x, y }()
	}
	draw()
}

func (a *app) drawScene() {
	if a.zen && !a.settingsWindow() && (!a.canZen() || a.leftPanelFocused() || a.focus == "terminal") {
		a.zen = false
	}
	chrome, held := a.heldChrome(), a.heldEditor()
	a.hasCaret, a.splitFrame = false, false
	a.loading.shown = false
	a.avatars.frame++
	a.inputArea = box{}
	a.win.layoutTitleBar(a.barHeight())
	a.w, a.h = a.win.size()
	if a.scale != a.win.pixelScale {
		a.fonts()
	}
	if !a.settingsWindow() {
		a.layoutSidebars()
		// The dock now has its final grid. Start visible shells while the
		// editor builds its draw list. Background tabs wait for the usual tick.
		if a.termVisible() && a.term.restoring && a.term.resumeThrough == 0 && a.settings == nil && !a.terminalPlacementPending() {
			a.openSavedTerminals(true)
		}
		a.layoutWeb()
		a.bindEditor()
		a.syncFind()
	}
	a.full()
	if a.welcome == nil || a.win.pondProgram == 0 {
		a.fill(0, 0, a.w, a.h, a.bg)
	}
	if a.welcome != nil && a.settings == nil {
		a.drawWelcome()
	} else if a.settings != nil {
		a.settingsView()
		a.drawSettingsNotice()
	} else {
		a.drawBehindPopups(func() {
			a.drawChrome(chrome)
			if a.assist != nil && len(held) == 0 {
				a.assist.anchor = box{}
				a.assist.panel = box{}
			}
			a.drawEditor(held)
			a.drawGroupDrop()
			if !a.zen {
				a.drawWebSide()
				a.drawHandles()
			}
			a.overlay()
		})
		a.drawButtonHint()
		if a.lsp != nil {
			a.drawHover()
			a.drawAssistance()
		}
		a.drawTabGhost()
		a.clipWindow()
		switch a.status.menu {
		case statusColor:
			a.drawColorMenu()
		case statusIndent:
			a.drawIndentMenu()
		case statusLanguage:
			a.drawServerMenu()
		}
		a.full()
	}
	if a.picker != nil {
		a.drawCommands()
	}
	if a.treeMenu != nil {
		a.drawTreeMenu()
	}
	if a.splitFrame || a.welcome != nil || a.settings != nil {
		a.hold.end = 0
	}
}

// A WebView can finish painting while the pointer is still on a theme
// tile. Use the committed colors behind Settings even during a preview.
func (a *app) settingsParentPalette() *palette {
	s := a.settings
	if s == nil || !s.refreshParent || a.popupOpen() {
		return nil
	}
	if s.beforeHover != nil {
		return s.beforeHover
	}
	return a.palette
}

func (a *app) render() {
	// Paint Settings last so its controls stay in the caret replay buffer.
	if parent := a.settingsParentPalette(); parent != nil {
		s := a.settings
		s.refreshParent = false
		a.win.drawParent(func() {
			preview := a.palette
			a.palette = parent
			x, y := a.mx, a.my
			a.mx, a.my = -1, -1
			a.settings = nil
			a.drawScene()
			a.flush(true)
			a.win.present()
			a.settings = s
			a.palette = preview
			a.mx, a.my = x, y
		})
	}
	a.drawScene()
	a.flush(true)
	if !a.hasCaret {
		a.blink = caretBlink{}
	}
	a.win.present()
	// Updating the input method can round-trip to X11. Release the frame first.
	a.win.setTextArea(a.inputArea)
	if d := a.doc(); d != nil && d.src != nil && d.src.ready != nil && !d.src.indexStarted {
		d.src.indexResults()
	}
	if !a.opened.IsZero() && a.trace {
		fmt.Fprintf(traceOut, "open %s %s\n", a.activeName(), time.Since(a.opened))
	}
	a.opened = time.Time{}
	a.paint = false
}
