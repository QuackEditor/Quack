package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type dialogPart int

const (
	noPart dialogPart = iota
	queryField
	replaceField
	toggleReplace
	prevMatch
	nextMatch
	dismissPanel
	jumpLine
	replaceOne
	replaceEvery
	closeDiscard
	closeCancel
	closeSave
	moveToTrash
	connectRemote
	caseOption
	wordOption
	regexOption
	pinFind
	partCount
)

type dialogLayout struct {
	panel box
	parts [partCount]box
	count int // room for the match count at the end of the query
}

func (a *app) findBarHeight() int {
	if !a.findOpen() || !a.canFind() {
		return 0
	}
	field := max(36, a.fieldLine()+8)
	h := field + 16
	if a.findMode() == "replace" {
		h += field + 6
	}
	return h
}

const (
	findCaseLabel     = "Match case"
	findWordLabel     = "Whole word"
	findRegexLabel    = "RegExp"
	findQueryWithIcon = 152 // Query space including the magnifier, excluding the match count.
)

func (a *app) findBar(h, field int) dialogLayout {
	x, y := a.Width, a.editorBottom()-h
	l := dialogLayout{panel: box{x, y, a.w - x, h}}
	mid := y + 8 + field/2
	right := a.w - 49
	start, end := x+44, right
	l.parts[dismissPanel] = box{right + 12, mid - 15, 28, 30}
	arrow, gap, inset := 32, 3, 7
	if l.panel.w < 330 {
		// Keep room for typing even with the sidebar at its widest.
		arrow, gap, inset = 24, 0, 2
	}
	if a.finder.selection {
		start = x + 94
	} else {
		right -= 30
		l.parts[pinFind] = box{right + 12, mid - 14, 28, 28}
		end = right - inset - 2*arrow - gap
		if a.doc().binary() {
			if !a.finder.hex {
				start = x + 12
			}
		} else if !a.doc().canReplace() {
			start = x + 12
		} else {
			l.parts[toggleReplace] = box{x + 8, mid - 15, 28, 30}
		}
	}
	// Collapse the option labels before the match count or magnifier loses space.
	if !a.doc().binary() {
		option, regex := 106, 76
		if a.small.glyphs != nil {
			option = max(option, a.width(&a.small, findCaseLabel)+30, a.width(&a.small, findWordLabel)+30)
			regex = max(regex, a.width(&a.small, findRegexLabel)+30)
		}
		showRegex := l.panel.w >= 370 && a.diffSource() == (diffSource{})
		need := 2*option + 18
		if showRegex {
			need += regex + 6
		}
		if end-start-need < findQueryWithIcon+120 {
			option, regex = 30, 30
		}
		second := right - option
		if showRegex {
			l.parts[regexOption] = box{right - regex, mid - 14, regex, 28}
			end -= regex + 6
			second -= regex + 6
		}
		first := second - 6 - option
		l.parts[caseOption] = box{first, mid - 14, option, 28}
		l.parts[wordOption] = box{second, mid - 14, option, 28}
		end -= 2*option + 18
	}
	if !a.finder.selection {
		l.parts[prevMatch] = box{end + inset, mid - 16, arrow, 32}
		l.parts[nextMatch] = box{end + inset + arrow + gap, mid - 16, arrow, 32}
	}
	l.parts[queryField] = box{start, y + 8, end - start, field}
	if !a.doc().binary() && end-start >= findQueryWithIcon+80 {
		l.count = min(120, end-start-findQueryWithIcon)
	}
	if a.findMode() == "replace" {
		y += field + 14
		button := min(106, (a.w-start-88)/2)
		second := right - button
		if l.panel.w < 520 {
			second = a.w - 10 - button
		}
		edge := second - 12
		if !a.finder.selection {
			first := second - 6 - button
			l.parts[replaceOne] = box{first, y + (field-34)/2, button, 34}
			edge = first - 12
		}
		l.parts[replaceEvery] = box{second, y + (field-34)/2, button, 34}
		l.parts[replaceField] = box{start, y, edge - start, field}
	}
	return l
}

// The right sidebar reduces the editor width, but floating dialogs span
// the whole window. Keep their drawing and hit targets in window coordinates.
func (a *app) centeredPanel(width, height, margin int) box {
	window := a.windowWidth()
	w := min(width, window-2*margin)
	return box{(window - w) / 2, (a.h - height) / 2, w, height}
}

// Use the same rectangles for drawing, pointer feedback and clicks.
func (a *app) dialogLayout() dialogLayout {
	var l dialogLayout
	extra := max(0, a.fieldLine()+8-36)
	fieldH := 36 + extra
	if a.dialog == "ssh" {
		w, h := 510, 194+extra
		if a.welcome != nil && a.files.glyphs != nil {
			hint, _, _ := a.remotePrompt()
			w = max(w, 46+a.width(&a.small, hint), 68+a.width(&a.files, a.field.text))
		}
		l.panel = a.centeredPanel(w, h, 16)
		x, y, w := l.panel.x, l.panel.y, l.panel.w
		l.parts[queryField] = box{x + 22, y + 60, w - 44, fieldH}
		l.parts[closeCancel] = box{x + w - 226, y + h - 57, 88, 36}
		l.parts[connectRemote] = box{x + w - 128, y + h - 57, 106, 36}
		return l
	}
	if a.dialog == "saveAs" {
		return a.saveAsLayout(fieldH)
	}
	if a.gotoOpen() {
		p := a.statusPopup(a.status.cursor, 94+extra)
		l.panel = p
		l.parts[dismissPanel] = box{p.x + p.w - 37, p.y + 7, 28, 28}
		l.parts[queryField] = box{p.x + 14, p.y + 44, p.w - 100, fieldH}
		l.parts[jumpLine] = box{p.x + p.w - 76, p.y + 44 + extra/2, 62, 36}
		return l
	}
	if a.confirming() {
		l.panel = a.centeredPanel(a.confirmationWidth(), 160, 16)
		x, y, w := l.panel.x, l.panel.y, l.panel.w
		if a.dialog == "keepBranch" {
			l.parts[closeDiscard] = box{x + 15, y + 102, 134, 36}
			l.parts[closeCancel] = box{x + w - 303, y + 102, 78, 36}
			l.parts[closeSave] = box{x + w - 215, y + 102, 200, 36}
		} else if a.dialog == "closeGroup" {
			l.parts[closeDiscard] = box{x + 16, y + 102, 116, 36}
			l.parts[closeCancel] = box{x + w - 240, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 144, y + 102, 128, 36}
		} else if a.dialog == "switch" {
			l.parts[closeCancel] = box{x + w - 302, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 204, y + 102, 182, 36}
		} else if a.dialog == "stage" || a.dialog == "restoreRevision" || a.dialog == "download" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 162, y + 102, 140, 36}
		} else if a.dialog == "trash" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[moveToTrash] = box{x + w - 162, y + 102, 140, 36}
		} else {
			width := 94
			if a.sharedClose() {
				width = min(206, w-232)
			}
			l.parts[closeDiscard] = box{x + 22, y + 102, width, 36}
			l.parts[closeCancel] = box{x + w - 202, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 106, y + 102, 84, 36}
		}
		return l
	}
	return a.findBar(a.findBarHeight(), fieldH)
}

func (l *dialogLayout) hit(x, y int) dialogPart {
	for id, b := range l.parts {
		if b.has(x, y) {
			return dialogPart(id)
		}
	}
	return noPart
}

func (l *dialogLayout) textBox(id dialogPart) box {
	b := l.parts[id]
	pad := 10
	if id == queryField {
		b.w -= l.count
		if l.parts[toggleReplace].w > 0 && b.w >= findQueryWithIcon {
			pad = 32
		}
	}
	return box{b.x + pad, b.y + 2, b.w - pad - 9, b.h - 4}
}

func (a *app) gotoOpen() bool { return a.dialog == "goto" || a.dialog == "ex" || a.dialog == "saveAs" }
func (a *app) confirming() bool {
	return a.dialog == "closeGroup" || a.dialog == "restoreRevision" || a.dialog == "download" || a.dialog == "stage" || a.dialog == "close" || a.dialog == "trash" || a.dialog == "switch" || a.dialog == "keepBranch"
}

// Reveal the replacement preview without changing the selection.
func (a *app) uncoverMatch() {
	d := a.doc()
	if d == nil {
		return
	}
	hit := d.main()
	preview := false
	if a.focus == "replacement" {
		if f := a.matchSummary(); f.preview() {
			hit, preview = f.target, true
		}
	}
	if hit.empty() {
		return
	}
	s := a.editorList()
	var line int
	if d.binary() {
		line = d.hexOffset() / d.hexCols
	} else if a.handlers == &wrappedEditor {
		w := a.wrapGrid()
		at := hit.hi()
		row, ready := a.wrapPosition(w, at)
		if !ready {
			return
		}
		line = row
	} else {
		size := d.indent.size()
		x, y := d.root.xy(hit.hi(), size)
		columns := a.editorColumns()
		if preview {
			start, _ := d.root.xy(hit.lo(), size)
			directions := d.root.lineDirections(y, size)
			left, end := directions.edge(start), directions.edge(x)
			a.revealRange(columns, min(left, end)*a.cw, max(left, end)*a.cw, 1)
		}
		line = a.viewRow(y)
	}
	if preview {
		a.revealRow(s, line, 2)
	}
	top := s.top() + s.pad + line*a.lh - int(s.destination())
	// Expanding the bar can otherwise hide a preselected match.
	if top < s.top()+s.height+a.findBarHeight() && top+a.lh > s.top()+s.height {
		a.revealRow(s, line, 1)
	}
}

func (a *app) dialogAction(id dialogPart) {
	a.dialogPressed = noPart
	a.paint = true
	if a.dialog == "restoreRevision" {
		a.confirmRevision(id == closeSave)
		return
	}
	if a.dialog == "closeGroup" {
		group := a.pendingClose
		a.pendingClose, a.dialog, a.focus = tabGroup{}, "", "code"
		if id == closeDiscard || id == closeSave {
			if id == closeSave {
				for t, dirty := range group.targets {
					if dirty {
						delete(group.targets, t)
					}
				}
			}
			a.closeGroup(0, group.except, group.targets)
		}
		return
	}
	if a.dialog == "switch" || a.dialog == "keepBranch" {
		a.confirmCheckout(id)
		return
	}
	if a.dialog == "download" {
		a.confirmDownload(id == closeSave)
		return
	}
	if a.dialog == "stage" {
		a.confirmStage(id == closeSave)
		return
	}
	if a.dialog == "trash" {
		if a.trashing() {
			return
		}
		switch id {
		case dismissPanel, closeCancel:
			a.trash, a.dialog, a.focus = nil, "", "tree"
		case moveToTrash:
			t := a.trash
			t.done = make(chan error, 1)
			var writer *timelineWriter
			if a.state != "" {
				writer = a.timelineWriter()
			}
			go func(s *session, p preferences) { t.done <- t.move(s, p, writer) }(a.session, a.prefs)
		}
		return
	}
	switch id {
	case regexOption:
		a.toggleSearch(regularExpression)
	case caseOption:
		a.toggleSearch(matchCase)
	case wordOption:
		a.toggleSearch(wholeWord)
	case pinFind:
		p := a.prefs
		p.KeepFind = !p.KeepFind
		a.applyPreferences(p)
	case dismissPanel, closeCancel:
		if a.findOpen() {
			a.recordFind()
			a.kept = nil
			a.finder.selection, a.finder.hex = false, false
			a.finder.summary = findSummary{}
		}
		a.dialog, a.focus = "", "code"
	case jumpLine:
		if a.dialog == "saveAs" {
			a.finishSaveAs()
			return
		}
		if a.dialog == "ex" {
			a.exCommand()
			return
		}
		if target, ok := a.lineTarget(); ok {
			a.goTo(target, a.location())
			a.dialog, a.focus = "", "code"
		}
	case closeSave:
		a.dialog, a.focus = "", "code"
		if t := a.current(); t != nil && t.Untitled {
			a.promptSaveAs(true)
		} else if a.saveFiles(false) {
			a.saving.closeAfter = a.current()
		}
	case closeDiscard:
		a.removeTab(a.Active, true)
	case toggleReplace:
		if !a.doc().canReplace() {
			return
		}
		if a.findMode() == "replace" {
			a.dialog, a.focus = "find", "dialog"
		} else {
			a.dialog, a.focus = "replace", "replacement"
		}
		a.uncoverMatch()
	case prevMatch:
		if a.canFind() && !a.finder.selection && a.findQuery() != "" {
			a.rememberFind()
			a.searchFile(a.findQuery(), true)
		}
	case nextMatch, replaceOne, replaceEvery:
		a.find(id != nextMatch, id == replaceEvery)
	}
}

func (a *app) disabledPart(id dialogPart) bool {
	if a.dialog == "ssh" {
		return (id == queryField || id == connectRemote) && a.welcome.pending != nil || id == connectRemote && a.field.text == ""
	}
	if a.trashing() {
		return true
	}
	if id == jumpLine && a.dialog == "ex" {
		return false
	}
	if id == jumpLine && a.dialog == "saveAs" {
		return strings.TrimSpace(a.field.text) == ""
	}
	if id == jumpLine {
		_, ok := a.lineTarget()
		return !ok
	}
	switch id {
	case prevMatch, nextMatch, replaceOne, replaceEvery:
		return a.findQuery() == "" || a.matchSummary().noMatches
	}
	return false
}

func (a *app) dialogButton(id dialogPart, b box, label string) {
	disabled := a.disabledPart(id)
	over := !disabled && b.has(a.mx, a.my)
	kind := plainAction
	switch id {
	case caseOption, wordOption, regexOption:
		a.dialogToggle(id, b, label, over)
		return
	case closeSave, jumpLine, replaceOne, connectRemote:
		kind = primaryAction
	case closeDiscard, moveToTrash:
		kind = dangerAction
	}
	if disabled {
		kind = disabledAction
	}
	if (a.confirming() || a.dialog == "ssh" && a.focus == "button") && a.closeFocus == id && id != closeSave && !disabled {
		a.focusRing(b, actionRadius)
	}
	a.actionButton(b, label, kind, over, over && a.dialogPressed == id)
}

// The same options and icons as project search.
func (a *app) dialogToggle(id dialogPart, b box, label string, over bool) {
	icon, on := iconMatchCase, !a.options.IgnoreCase
	if id == wordOption {
		icon, on = iconWholeWord, a.options.WholeWord
	} else if id == regexOption {
		icon, on = iconRegexp, a.finder.regex
	}
	a.toolFace(b, over, on)
	fg := a.toolInk(over, on)
	w := a.width(&a.small, label)
	x, mid := b.x+(b.w-w)/2, b.y+b.h/2
	if b.w == 30 {
		a.icon(icon, b.x+b.w/2, mid, fg)
		return
	}
	a.icon(icon, x-2, mid, fg)
	a.note(x+11, mid+4, label, fg)
}

func (a *app) dialogField(l dialogLayout, id dialogPart, placeholder string) {
	b := l.parts[id]
	f, focused := &a.field, a.focus == "dialog"
	if id == replaceField {
		f, focused = &a.replacement, a.focus == "replacement"
	}
	edge := a.thumb
	if focused {
		edge = a.blue
		if a.dialog == "saveAs" && a.saveAs.failed(f.text) || a.dialog == "goto" && f.text != "" && a.disabledPart(jumpLine) || a.findOpen() && a.finder.hex && f.text != "" && a.findQuery() == "" {
			edge = a.red
		}
	}
	a.well(b, 6, edge, focused)
	text := l.textBox(id)
	if text.x-b.x > 10 {
		a.icon(iconSearch, b.x+17, b.y+b.h/2, a.dim)
	}
	a.inputBox(f, text, placeholder, focused)
}

func (a *app) dialogIcon(id dialogPart, b box, icon symbol) {
	b = b.toolSquare()
	if a.disabledPart(id) {
		a.iconIn(b, icon, a.muted.opacity(155))
		return
	}
	over := b.has(a.mx, a.my)
	if icon == iconClose {
		a.closeButton(b, over)
		return
	}
	a.toolIcon(b, icon, over, false)
}

func (a *app) gotoPanel(l dialogLayout) {
	p, d := l.panel, a.doc()
	a.panel(p, 10)
	title, placeholder := "Go to line", "Line, line:column or %"
	close := l.parts[dismissPanel]
	hint, color := strconv.Itoa(d.root.lines())+" lines", a.dim
	switch {
	case a.dialog == "ex":
		title, placeholder, hint = "Vim command", ":", ":w   :q   :wq"
	case d.binary():
		title, placeholder, hint = "Go to offset", "Hex offset or %", "Hexadecimal"
		if a.field.text != "" && a.disabledPart(jumpLine) {
			hint, color = "Invalid offset", a.red
		}
	case a.field.text != "" && a.disabledPart(jumpLine):
		hint, color = "Invalid position", a.red
	case d.src.ready != nil:
		hint = "Indexing…"
	case d.root.lines() == 1:
		hint = "1 line"
	}
	a.panelHeading(p, close.x-8, title, hint, color)
	a.dialogIcon(dismissPanel, close, iconClose)
	a.dialogField(l, queryField, placeholder)
	a.dialogButton(jumpLine, l.parts[jumpLine], "Go")
}

func (a *app) findPanel(l dialogLayout) {
	b := l.panel
	a.fill(b.x, b.y, b.w, b.h, a.top)
	a.topLine(b.x, b.y, b.w, a.border)
	if l.parts[caseOption].w != 0 {
		a.dialogButton(caseOption, l.parts[caseOption], findCaseLabel)
		a.dialogButton(wordOption, l.parts[wordOption], findWordLabel)

	}
	if b := l.parts[regexOption]; b.w > 0 {
		a.dialogButton(regexOption, b, findRegexLabel)
	}
	hint := "Find in file"
	if a.diffSource() != (diffSource{}) {
		hint = "Find in diff"
	}
	if a.finder.selection {
		a.note(l.parts[queryField].x-74, l.parts[queryField].y+l.parts[queryField].h/2+4, "Selection", a.blue)
		hint = "Find"
	} else if a.finder.hex {
		a.note(l.panel.x+11, l.parts[queryField].y+l.parts[queryField].h/2+4, "HEX", a.blue)
		hint = "41 00 FF"
	} else if a.doc().binary() {
		hint = "Find text in file"
	}
	a.dialogField(l, queryField, hint)
	if l.count > 0 {
		b := l.parts[queryField]
		summary := a.matchSummary()
		label := summary.label
		if a.width(&a.small, label) > l.count-14 {
			label = a.fitLabel(&a.small, summary.label, l.count-14, ellipsisEnd)
		}
		a.noteRight(b.x+b.w-12, b.y+b.h/2+4, label, a.dim)
	}
	toggle := iconRight
	if a.findMode() == "replace" {
		toggle = iconDown
		a.dialogField(l, replaceField, "Replace with")
		if !a.finder.selection {
			a.dialogButton(replaceOne, l.parts[replaceOne], a.replaceOneLabel())
		}
		a.dialogButton(replaceEvery, l.parts[replaceEvery], "Replace all")
	}
	divider := l.parts[dismissPanel].x - 5
	if pin := l.parts[pinFind]; pin.w != 0 {
		divider = pin.x - 5
		a.toolIcon(pin, iconPin, pin.has(a.mx, a.my), a.prefs.KeepFind)
	}
	a.leftLine(divider, l.parts[dismissPanel].y+6, 18, a.border)
	for i, icon := range []symbol{toggle, iconUp, iconDown, iconClose} {
		id := toggleReplace + dialogPart(i)
		if l.parts[id].w != 0 {
			a.dialogIcon(id, l.parts[id], icon)
		}
	}
}

// Preserve both ends of a long filename, including its extension.
func (p *painter) fitName(f *face, name string, width int) string {
	return p.fitLabel(f, name, width, ellipsisMiddle)
}

type ellipsisPosition int

const (
	ellipsisStart ellipsisPosition = iota
	ellipsisMiddle
	ellipsisEnd
)

func (p *painter) fitLabel(f *face, name string, width int, at ellipsisPosition) string {
	if p.width(f, name) <= width {
		return name
	}
	width = width*64 - p.exactWidth(f, "…")
	if width < 0 {
		return ""
	}
	left, right := 0, len(name)
	front := at != ellipsisStart
	for left < right {
		i := left
		if !front {
			i = right - previousUnit(name[left:right])
		}
		n, w := p.labelUnit(f, name[i:right])
		width -= w
		if width < 0 {
			break
		}
		if front {
			left += n
		} else {
			right = i
		}
		if at == ellipsisMiddle {
			front = !front
		}
	}
	return name[:left] + "…" + name[right:]
}

func (a *app) drawModal(l dialogLayout) {
	b := l.panel
	a.clipWindow()
	a.fill(0, 0, a.windowWidth(), a.h, ink(0).opacity(102))
	a.panel(b, 13)
	a.ensureDialogTitle()
}

const confirmationTitleInset = 84 // 61 before the title and 23 after it

func (t *trashRequest) title() (string, string, string) {
	if t.sftp != nil {
		return "Move “", filepath.Base(t.name), "” to .quack-trash?"
	}
	return "Move “", filepath.Base(t.name), "” to Trash?"
}

func (a *app) restoreTitle() (string, string, string) {
	c := a.revision.commit
	version := c.id[:7]
	if c.file != nil && c.file.local {
		version = time.Unix(c.when, 0).Format("02 Jan 15:04:05")
	}
	name := strings.ReplaceAll(filepath.Base(a.activeName()), "\n", " ")
	return "Restore “", name, "” to " + version + "?"
}

func (a *app) ensureDialogTitle() {
	if a.dialogTitle.Face == nil && a.systemFonts.sans != nil {
		a.dialogTitle = a.systemFonts.strongFace(a.px(18))
	}
}

func (a *app) confirmationWidth() int {
	// Leave enough space for the button row, then grow to fit either line.
	w := 440
	if a.dialog == "keepBranch" {
		w = 514
	}
	a.ensureDialogTitle()
	if a.dialogTitle.glyphs != nil || a.dialogTitle.Face != nil {
		prefix, name, suffix, hint, _, _ := a.confirmationText()
		w = max(w, confirmationTitleInset+a.width(&a.dialogTitle, prefix+suffix)+a.width(&a.dialogTitle, name), 44+a.width(&a.ui, hint))
	}
	return w
}

func (a *app) confirmationText() (prefix, name, suffix, hint string, id symbol, accent ink) {
	prefix, suffix = "Save changes to “", "”?"
	name = filepath.Base(a.activeName())
	hint = "Closing without saving will discard your changes."
	if a.sharedClose() {
		hint = "The other window will keep the unsaved draft."
	}
	id, accent = iconSave, a.blue
	if a.dialog == "restoreRevision" {
		prefix, name, suffix = a.restoreTitle()
		hint = "Replace local edits and save this file. Undo is available."
		id, accent = iconUndo, a.gold
	}
	if a.dialog == "switch" {
		name = a.checkout.target()
		prefix = "Save and switch to “"
		hint = "Save all edited files in this window before switching."
		if r := a.checkout.ref; r.track == "" && (r.name == "" || !r.branch()) {
			hint = "Save all edited files and switch to detached HEAD."
		}
	}
	if a.dialog == "keepBranch" {
		id, accent = iconBranch, a.gold
		prefix, name, suffix = "Keep commit ", a.checkout.head[:7], " on a new branch?"
		hint = "Switching now would leave this commit without a branch."
	}
	if a.dialog == "download" {
		id, accent = iconDown, a.gold
		prefix, name = "Download “", filepath.Base(a.download.name)
		hint = "This file is " + fileSize(int(a.download.size)) + ". It needs that much free disk space."
	}
	if a.dialog == "stage" {
		name = filepath.Base(a.pendingStage.item.name)
		hint = "Save the file and stage all its changes."
		if a.pendingStage.selection != nil {
			hint = "Save all edits and stage only the selected lines."
		}
	}
	if a.dialog == "trash" {
		id, accent = iconTrash, a.red
		prefix, name, suffix = a.trash.title()
		hint = "You can restore this file from the system Trash."
		if a.trash.sftp != nil {
			hint = "Keep a recoverable copy inside the remote project."
		} else if a.trash.remote != nil {
			hint = "Move to the system Trash on " + a.trash.remote.project.authority() + "."
		} else if a.trash.info.IsDir() {
			hint = "The folder and all its contents will move to Trash."
		} else if a.trash.info.Mode()&os.ModeSymlink != 0 {
			hint = "Only the link will move. Its target stays in place."
		}
	}
	if a.dialog == "closeGroup" {
		id, accent = iconClose, a.red
		prefix, name, suffix = "Close tabs with unsaved changes?", "", ""
		hint = "Discard All will lose edits in " + strconv.Itoa(a.pendingClose.dirty) + " tabs."
		if a.pendingClose.dirty == 1 {
			hint = "Discard All will lose edits in one tab."
		}
	}
	name = strings.ReplaceAll(name, "\n", " ")
	return
}

func (a *app) drawConfirmation(l dialogLayout) {
	a.drawModal(l)
	b := l.panel
	prefix, name, suffix, hint, id, accent := a.confirmationText()
	a.badge(b.x+36, b.y+33, 15, id, accent)
	name = a.fitName(&a.dialogTitle, name, b.w-confirmationTitleInset-a.width(&a.dialogTitle, prefix+suffix))
	a.label(&a.dialogTitle, b.x+61, b.y+39, prefix+name+suffix, a.fg)
	a.text(b.x+22, b.y+68, a.fitLabel(&a.ui, hint, b.w-44, ellipsisEnd), a.dim)
	a.divider(b.x+20, b.y+85, b.w-40)
	a.dialogButton(closeCancel, l.parts[closeCancel], "Cancel")
	if a.dialog == "restoreRevision" {
		a.dialogButton(closeSave, l.parts[closeSave], "Restore and Save")
		return
	}
	if a.dialog == "switch" {
		a.dialogButton(closeSave, l.parts[closeSave], "Save All and Switch")
		return
	}
	if a.dialog == "keepBranch" {
		a.dialogButton(closeDiscard, l.parts[closeDiscard], "Switch Anyway")
		a.dialogButton(closeSave, l.parts[closeSave], "Create Branch and Switch")
		return
	}
	if a.dialog == "trash" {
		label := "Move to Trash"
		if a.trash.sftp != nil {
			label = "Move"
		}
		if a.trashing() {
			label = "Moving…"
		}
		a.dialogButton(moveToTrash, l.parts[moveToTrash], label)
		return
	}
	if a.dialog == "download" {
		a.dialogButton(closeSave, l.parts[closeSave], "Download")
		return
	}
	if a.dialog == "stage" {
		a.dialogButton(closeSave, l.parts[closeSave], "Save and Stage")
		return
	}
	if a.dialog == "closeGroup" {
		a.dialogButton(closeDiscard, l.parts[closeDiscard], "Discard All")
		a.dialogButton(closeSave, l.parts[closeSave], "Close Saved")
		return
	}
	discard := "Discard"
	if a.sharedClose() {
		discard = "Close Without Saving"
	}
	a.dialogButton(closeDiscard, l.parts[closeDiscard], discard)
	a.dialogButton(closeSave, l.parts[closeSave], "Save")
}
