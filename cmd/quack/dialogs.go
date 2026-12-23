package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	partCount
)

type dialogLayout struct {
	panel box
	parts [partCount]box
}

// Use the same rectangles for drawing, pointer feedback and clicks.
func (a *app) dialogLayout() dialogLayout {
	var l dialogLayout
	extra := max(0, a.fieldLine()+8-36)
	fieldH := 36 + extra
	if a.dialog == "ssh" {
		w, h := min(510, a.w-32), 194+extra
		x, y := (a.w-w)/2, (a.h-h)/2
		l.panel = box{x, y, w, h}
		l.parts[queryField] = box{x + 22, y + 60, w - 44, fieldH}
		l.parts[closeCancel] = box{x + w - 226, y + h - 57, 88, 36}
		l.parts[connectRemote] = box{x + w - 128, y + h - 57, 106, 36}
		return l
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
		w, h := min(440, a.w-32), 160
		if a.dialog == "keepBranch" {
			w = min(514, a.w-24)
		}
		x, y := (a.w-w)/2, (a.h-h)/2
		l.panel = box{x, y, w, h}
		if a.dialog == "keepBranch" {
			l.parts[closeDiscard] = box{x + 15, y + 102, 134, 36}
			l.parts[closeCancel] = box{x + w - 303, y + 102, 78, 36}
			l.parts[closeSave] = box{x + w - 215, y + 102, 200, 36}
		} else if a.dialog == "switch" {
			l.parts[closeCancel] = box{x + w - 302, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 204, y + 102, 182, 36}
		} else if a.dialog == "stage" || a.dialog == "restoreRevision" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 162, y + 102, 140, 36}
		} else if a.dialog == "trash" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[moveToTrash] = box{x + w - 162, y + 102, 140, 36}
		} else {
			l.parts[closeDiscard] = box{x + 22, y + 102, 94, 36}
			l.parts[closeCancel] = box{x + w - 202, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 106, y + 102, 84, 36}
		}
		return l
	}
	w := min(458, a.w-a.Width-26)
	h := 54 + extra
	if !a.doc().binary() {
		h += 30
	}
	if a.finder.selection {
		h += 44 + extra
	} else if a.dialog == "replace" {
		h += 44 + extra
		if w < 396 {
			h += 42
		}
	}
	x, y := a.w-w-16, a.barHeight()+12
	if a.findBottom {
		y = a.contentBottom() - h - 12
	}
	l.panel = box{x, y, w, h}
	if !a.doc().binary() {
		l.parts[caseOption] = box{x + 10, y + h - 33, 107, 26}
		l.parts[wordOption] = box{x + 123, y + h - 33, 113, 26}
	}
	if a.finder.selection {
		l.parts[dismissPanel] = box{x + w - 36, y + 12 + extra/2, 28, 30}
		l.parts[queryField] = box{x + 86, y + 9, w - 130, fieldH}
		l.parts[replaceField] = box{x + 10, y + 53 + extra, w - 128, fieldH}
		l.parts[replaceEvery] = box{x + w - 110, y + 54 + extra + extra/2, 100, 34}
		return l
	}
	l.parts[toggleReplace] = box{x + 6, y + 12 + extra/2, 28, 30}
	l.parts[queryField] = box{x + 38, y + 9, w - 151, fieldH}
	if d := a.doc(); d == nil || d.binary() || d.readOnly {
		l.parts[toggleReplace] = box{}
		l.parts[queryField] = box{x + 10, y + 9, w - 123, fieldH}
		if a.finder.hex {
			l.parts[queryField] = box{x + 44, y + 9, w - 157, fieldH}
		}
	}
	l.parts[prevMatch] = box{x + w - 106, y + 12 + extra/2, 30, 30}
	l.parts[nextMatch] = box{x + w - 75, y + 12 + extra/2, 30, 30}
	l.parts[dismissPanel] = box{x + w - 36, y + 12 + extra/2, 28, 30}
	if a.dialog == "replace" {
		buttonY := y + 54 + extra + extra/2
		fieldW := w - 38 - 10 - 200
		if w < 396 {
			fieldW = w - 38 - 10
			buttonY = y + 96 + 2*extra
		}
		l.parts[replaceField] = box{x + 38, y + 53 + extra, fieldW, fieldH}
		l.parts[replaceOne] = box{x + w - 202, buttonY, 84, 34}
		l.parts[replaceEvery] = box{x + w - 112, buttonY, 102, 34}
	}
	return l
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
	if id == queryField && l.parts[toggleReplace].w > 0 && b.w >= 152 {
		pad = 32
	}
	return box{b.x + pad, b.y + 2, b.w - pad - 9, b.h - 4}
}

func (a *app) gotoOpen() bool { return a.dialog == "goto" || a.dialog == "ex" }
func (a *app) findOpen() bool { return a.dialog == "find" || a.dialog == "replace" }
func (a *app) confirming() bool {
	return a.dialog == "restoreRevision" || a.dialog == "stage" || a.dialog == "close" || a.dialog == "trash" || a.dialog == "switch" || a.dialog == "keepBranch"
}

// Keep the panel in place while stepping through matches. Only move it
// to the opposite edge when it would cover the current selection.
func (a *app) uncoverMatch() {
	d := a.doc()
	if d == nil || d.main().empty() {
		return
	}
	s := a.editorList()
	var right, line int
	if d.binary() {
		right, line = a.codeRight(), d.hexOffset()/d.hexCols
	} else if a.handlers == &wrappedEditor {
		w := a.wrapGrid()
		at := d.main().hi()
		row, ready := a.wrapPosition(w, at)
		if !ready {
			return
		}
		seg := w.segment(row, a.wrapSide())
		right, line = a.codeX()+(seg.indent+seg.cells(at))*a.cw, row
	} else {
		x, y := d.root.xy(d.main().hi(), d.indent.size())
		right, line = a.codeX()+x*a.cw-int(a.editorColumns().destination()), a.viewRow(y)
	}
	top := s.top() + s.pad + line*a.lh - int(s.destination())
	b := a.dialogLayout().panel.inset(-6)
	if right > b.x && top < b.y+b.h && top+a.lh > b.y {
		a.findBottom = !a.findBottom
	}
}

func (a *app) dialogAction(id dialogPart) {
	a.dialogPressed = noPart
	a.paint = true
	if a.dialog == "restoreRevision" {
		a.confirmRevision(id == closeSave)
		return
	}
	if a.dialog == "switch" || a.dialog == "keepBranch" {
		a.confirmCheckout(id)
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
			go func(root string) { t.done <- t.move(root) }(a.root)
		}
		return
	}
	switch id {
	case caseOption, wordOption:
		a.toggleSearch(id == caseOption)
	case dismissPanel, closeCancel:
		if a.findOpen() {
			if a.findQuery() != "" {
				a.lastFind, a.lastHex = a.findQuery(), a.finder.hex
			}
			a.finder.selection, a.finder.hex = false, false
			a.finder.summary = findSummary{}
		}
		a.dialog, a.focus = "", "code"
	case jumpLine:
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
		if a.saveFiles(false) {
			a.saving.closeAfter = a.current()
		}
	case closeDiscard:
		a.removeTab(a.Active, true)
	case toggleReplace:
		if d := a.doc(); d == nil || d.binary() || d.readOnly {
			return
		}
		if a.dialog == "replace" {
			a.dialog, a.focus = "find", "dialog"
		} else {
			a.dialog, a.focus = "replace", "replacement"
		}
		a.uncoverMatch()
	case prevMatch:
		if d := a.doc(); d != nil && !a.finder.selection && a.findQuery() != "" {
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
	if id == jumpLine {
		_, ok := a.lineTarget()
		return !ok
	}
	return (id == prevMatch || id == nextMatch || id == replaceOne || id == replaceEvery) && a.findQuery() == ""
}

func (a *app) dialogButton(id dialogPart, b box, label string) {
	disabled := a.disabledPart(id)
	over := !disabled && b.has(a.mx, a.my)
	bg, fg := a.buttonBase(over), a.fg
	switch id {
	case caseOption, wordOption:
		if id == caseOption && !a.options.IgnoreCase || id == wordOption && a.options.WholeWord {
			bg, fg = a.active, a.blue
		}
	case closeSave, jumpLine, replaceOne, connectRemote:
		bg, fg = a.blue, a.bg
		if over {
			bg = bg.mix(a.fg, 42)
		}
	case closeDiscard, moveToTrash:
		bg, fg = a.bg.mix(a.red, 35), a.red
		if over {
			bg, fg = a.red, a.bg
		}
	}
	if (a.confirming() || a.dialog == "ssh" && a.focus == "button") && a.closeFocus == id && id != closeSave && !disabled {
		a.focusRing(b, 6)
	}
	if disabled {
		a.rounded(b, 6, a.bg.mix(a.fg, 12))
		fg = a.muted
	} else {
		a.buttonFace(b, 6, bg, over && a.dialogPressed == id)
		if (id == caseOption || id == wordOption) && fg == a.blue {
			a.fill(b.x+9, b.y+b.h-3, b.w-18, 2, a.blue)
		}
	}
	a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+b.h/2+5, label, fg)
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
		if a.dialog == "goto" && f.text != "" && a.disabledPart(jumpLine) || a.findOpen() && a.finder.hex && f.text != "" && a.findQuery() == "" {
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
	color := a.dim
	if a.disabledPart(id) {
		color = a.muted.opacity(155)
	} else {
		over := b.has(a.mx, a.my)
		if over || id == prevMatch || id == nextMatch {
			color = a.fg
			a.buttonFace(b.inset(1), 6, a.buttonBase(over), over && a.dialogPressed == id)
		}
	}
	a.icon(icon, b.x+b.w/2, b.y+b.h/2, color)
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
	a.text(p.x+16, p.y+26, title, a.fg)
	a.note(close.x-8-a.width(&a.small, hint), p.y+25, hint, color)
	a.dialogIcon(dismissPanel, close, iconClose)
	a.dialogField(l, queryField, placeholder)
	a.dialogButton(jumpLine, l.parts[jumpLine], "Go")
}

func (a *app) findPanel(l dialogLayout) {
	a.panel(l.panel, 10)
	if l.parts[caseOption].w != 0 {
		a.dialogButton(caseOption, l.parts[caseOption], "Match case")
		a.dialogButton(wordOption, l.parts[wordOption], "Whole word")
		label := a.matchSummary().label
		x := l.panel.x + l.panel.w - 14 - a.width(&a.ui, label)
		if b := l.parts[wordOption]; x > b.x+b.w+8 {
			a.text(x, b.y+b.h/2+5, label, a.dim)
		}
	}
	hint := "Find in file"
	if a.finder.selection {
		a.note(l.panel.x+13, l.parts[queryField].y+l.parts[queryField].h/2+4, "Selection", a.blue)
		hint = "Find"
	} else if a.finder.hex {
		a.note(l.panel.x+11, l.parts[queryField].y+l.parts[queryField].h/2+4, "HEX", a.blue)
		hint = "41 00 FF"
	} else if a.doc().binary() {
		hint = "Find text in file"
	}
	a.dialogField(l, queryField, hint)
	toggle := iconRight
	if a.dialog == "replace" {
		toggle = iconDown
		a.dialogField(l, replaceField, "Replace with")
		if !a.finder.selection {
			a.dialogButton(replaceOne, l.parts[replaceOne], "Replace")
		}
		a.dialogButton(replaceEvery, l.parts[replaceEvery], "Replace all")
	}
	a.fill(l.parts[dismissPanel].x-5, l.parts[dismissPanel].y+6, 1, 18, a.border)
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
	width -= p.width(f, "…")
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
	a.fill(0, 0, a.w, a.h, ink(0).opacity(135))
	a.panel(b, 13)
	if a.dialogTitle.Face == nil {
		bold := readFont("/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf")
		if bold == nil {
			bold = a.systemFonts.sans
		}
		a.dialogTitle = newFace(bold, a.px(18))
	}
}

func (a *app) drawConfirmation(l dialogLayout) {
	a.drawModal(l)
	b := l.panel
	prefix, suffix := "Save changes to “", "”?"
	name := filepath.Base(a.activeName())
	hint := "Closing without saving will discard your changes."
	id, accent := iconSave, a.blue
	if a.dialog == "restoreRevision" {
		prefix, suffix = "Restore “", "” to "+a.revision.commit.id[:7]+"?"
		hint = "Replace local edits and save this file. Undo is available."
		id, accent = iconRestore, a.gold
	}
	if a.dialog == "switch" {
		name = a.checkout.target()
		prefix = "Save and switch to “"
		hint = "Save all edited files in this window before switching."
	}
	if a.dialog == "keepBranch" {
		id, accent = iconBranch, a.gold
		prefix, name, suffix = "Keep commit ", a.checkout.head[:7], " on a new branch?"
		hint = "Switching now would leave this commit without a branch."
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
		prefix, suffix = "Move “", "” to Trash?"
		name = a.trash.name
		hint = "You can restore this file from the system Trash."
		if a.trash.info.IsDir() {
			hint = "The folder and all its contents will move to Trash."
		} else if a.trash.info.Mode()&os.ModeSymlink != 0 {
			hint = "Only the link will move. Its target stays in place."
		}
	}
	name = strings.ReplaceAll(name, "\n", " ")
	a.badge(b.x+36, b.y+33, 15, id, accent)
	name = a.fitName(&a.dialogTitle, name, b.w-84-a.width(&a.dialogTitle, prefix+suffix))
	a.label(&a.dialogTitle, b.x+61, b.y+39, prefix+name+suffix, a.fg)
	a.text(b.x+22, b.y+68, hint, a.dim)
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
		if a.trashing() {
			label = "Moving…"
		}
		a.dialogButton(moveToTrash, l.parts[moveToTrash], label)
		return
	}
	if a.dialog == "stage" {
		a.dialogButton(closeSave, l.parts[closeSave], "Save and Stage")
		return
	}
	a.dialogButton(closeDiscard, l.parts[closeDiscard], "Discard")
	a.dialogButton(closeSave, l.parts[closeSave], "Save")
}
