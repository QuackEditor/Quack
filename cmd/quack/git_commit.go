package main

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// The message belongs to the project, not the temporary filtered tree.
type commitField struct {
	input
	top                  int
	lastText             string
	lastAt               int
	width, font, visible int
	lines                []cursor // byte ranges, including soft wraps
	submitted            string
}

type commitLayout struct {
	height, line, visible, row int
	frame, field               box
	button, amend              box
}

// The message fills the sidebar. Its lines stop short of the buttons in
// the bottom right corner of the frame.
func (a *app) commitLayout() commitLayout {
	if a.changesRepo() != nil {
		return commitLayout{}
	}
	bottom := a.contentBottom() - a.searchFooterHeight()
	// Leave room for both headers and at least one file in each tree.
	search := a.searchRow()
	room := bottom - a.changesHeader() - search.y - search.h - a.searchFilters().h - 2*(gitHeaderHeight+a.sidebarStride()+2*treePad) - 26
	frame := box{x: 10, w: a.Width - 21}
	button := box{frame.x + frame.w - 28, bottom - 33, 24, toolHeight}
	amend := box{button.x - 26, button.y, 24, toolHeight}
	l := a.messageLayout(&a.commit, bottom, room, amend.x-2-16)
	l.button, l.amend = button, amend
	return l
}

// Wrap a message and place it above bottom. It grows with its text for as
// long as there is room.
func (a *app) messageLayout(f *commitField, bottom, room, width int) commitLayout {
	line := max(18, a.fieldLine())
	if f.lines == nil || f.lastText != f.text || f.width != width || f.font != line {
		f.lines = f.lines[:0]
		start, x, word := 0, 0, 0
		for i := 0; i < len(f.text); {
			if f.text[i] == '\n' {
				f.lines = append(f.lines, cursor{start, i})
				i++
				start, x = i, 0
				continue
			}
			n, w := a.labelUnit(&a.files, f.text[i:])
			if x+w > (width-4)*64 && i > start {
				if word > start {
					i = word
				}
				f.lines = append(f.lines, cursor{start, i})
				start, x = i, 0
				continue
			}
			if f.text[i] == ' ' || f.text[i] == '\t' {
				word = i + n
			}
			x += w
			i += n
		}
		f.lines = append(f.lines, cursor{start, len(f.text)})
	}
	row := 0
	for row+1 < len(f.lines) && f.lines[row+1].Anchor <= f.at {
		row++
	}
	visible := min(max(2, len(f.lines)), 6, max(1, room/line))
	if f.at != f.lastAt || f.lastText != f.text || f.width != width || f.font != line || f.visible != visible {
		f.top = clamp(f.top, row-visible+1, row)
	}
	f.top = clamp(f.top, 0, max(0, len(f.lines)-visible))
	f.lastAt, f.lastText, f.width, f.font, f.visible = f.at, f.text, width, line, visible
	height := visible*line + 26
	field := box{16, bottom - height + 13, width, visible * line}
	frame := box{10, field.y - 6, a.Width - 21, field.h + 12}
	return commitLayout{height: height, line: line, visible: visible, row: row, frame: frame, field: field}
}

// Say how much the commit would hold.
func (a *app) commitCount() string {
	n := len(a.git.staged)
	if n == 0 {
		return ""
	}
	if n == 1 {
		return " 1 file"
	}
	return " " + strconv.Itoa(n) + " files"
}

func (a *app) canCommit() bool {
	some := len(a.git.staged) > 0
	if a.amend.Head != "" {
		some = a.amending() && (some || a.commit.text != a.amend.Message)
	}
	return a.gitView != nil && !a.git.conflicts && some && strings.TrimSpace(a.commit.text) != "" && a.gitJob == nil && a.syncUI.busy == nil && a.saving == nil && a.pendingStage == nil
}

func (a *app) submitCommit() {
	if !a.canCommit() {
		return
	}
	if s := a.syncUI.snap; s.Operation != "" {
		a.storeMerge()
		r, err := loadSyncRecord(s.Root)
		if err != nil {
			a.message(err.Error())
			return
		}
		a.finishIntegration(s, r, stepContinue)
		return
	}
	status, msg := a.git.gitStatus, a.commit.text
	a.commit.submitted = msg
	amend, pushed, done := a.amending(), a.amend.Pushed, "Committed staged changes"
	if amend {
		done = "Amended the last commit"
	}
	a.runGitJob(done, true, func(ctx context.Context, root string) error {
		if amend && !pushed {
			if published, err := isPublished(ctx, root, status.head); err != nil {
				return err
			} else if published {
				return errAmendPushed
			}
		}
		return commitStaged(ctx, root, status, msg, amend)
	})
}

func (a *app) drawCommit() {
	l, f := a.commitLayout(), &a.commit
	b := l.frame
	a.clip = box{0, b.y - 7, a.Width, l.height}
	a.topLine(0, b.y-7, a.Width, a.border)
	a.drawMessage(f, l, "Commit message…", a.focus == "commit")
	a.clip = box{0, b.y - 7, a.Width, l.height}
	button := l.button
	icon, tint, ready := iconCheck, a.muted, true
	if a.canCancelGit() {
		icon, tint = iconClose, a.red
	} else if a.canCommit() {
		tint = a.blue
	} else {
		ready = false
	}
	if ready && button.has(a.mx, a.my) && !a.popupOpen() {
		a.inlineFace(button)
	}
	a.iconIn(button, icon, tint)
	if a.canAmend() {
		a.inlineIcon(l.amend, iconPencil, a.overSidebar(l.amend), a.amending())
	}
	a.full()
}

func (a *app) drawMessage(f *commitField, l commitLayout, hint string, focused bool) {
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.outlined(l.frame, 6, edge, a.bg)
	a.clip = l.field
	for i := 0; i < min(l.visible, len(f.lines)); i++ {
		row := i + f.top
		c := f.lines[row]
		y := l.field.y + i*l.line
		x := l.field.x + 1
		offset := func(at int) int { return a.width(&a.files, f.text[c.Anchor:clamp(at, c.Anchor, c.Head)]) }
		if focused && f.at != f.anchor {
			lo, hi := offset(min(f.at, f.anchor)), offset(max(f.at, f.anchor))
			if hi > lo {
				a.fill(x+lo, y, hi-lo, l.line, a.selection)
			}
		}
		label, fg := f.text[c.Anchor:c.Head], a.fg
		if f.text == "" {
			label, fg = hint, a.muted
			if focused {
				x += 3
			}
		}
		a.label(&a.files, x, y+l.line/2+a.fileBaseline, label, fg)
		if focused && row == l.row && a.caretFocused() {
			a.caretLine(l.field.x+1+offset(f.at), y, l.line)
		}
	}
	a.full()
}

func (a *app) fieldHit(f *commitField, row, x int) int {
	c := f.lines[clamp(row, 0, len(f.lines)-1)]
	x *= 64
	for i := c.Anchor; i < c.Head; {
		n, w := a.labelUnit(&a.files, f.text[i:])
		if x < w/2 {
			return i
		}
		i += n
		x -= w
	}
	return c.Head
}

func (a *app) commitMouse(e event) bool {
	if a.sidebarResults() != nil || a.drag != "" && a.drag != "commitText" && a.drag != "commitButton" && a.drag != "commitCancel" {
		return false
	}
	l, f := a.commitLayout(), &a.commit
	button := l.button.has(e.x, e.y)
	if a.drag == "commitButton" || a.drag == "commitCancel" {
		if e.kind == evUp {
			if button && a.drag == "commitCancel" {
				a.cancelGit()
			} else if button {
				a.submitCommit()
			}
			a.drag = ""
		}
		a.paint = true
		return true
	}
	if a.drag == "commitText" {
		if e.kind == evUp {
			a.drag = ""
		}
		if e.kind == evMouse {
			a.dragMessage(f, l, e)
		}
		return true
	}
	if e.x >= a.Width-splitGrab || e.y < l.field.y-13 || e.y >= l.field.y-13+l.height {
		return false
	}
	a.paint = true
	switch e.kind {
	case evWheel:
		f.top = clamp(f.top-int(e.dy), 0, max(0, len(f.lines)-l.visible))
	case evMouse:
		if a.win != nil {
			icon := cursorArrow
			if l.frame.has(e.x, e.y) {
				icon = cursorText
			}
			if l.amend.has(e.x, e.y) && a.canAmend() {
				icon = cursorHand
			} else if button {
				icon = cursorArrow
				if a.canCommit() || a.canCancelGit() {
					icon = cursorHand
				}
			}
			a.win.pointer(icon)
		}
	case evDown:
		if e.button != 1 {
			return true
		}
		a.stopScroll()
		if l.amend.has(e.x, e.y) {
			if a.canAmend() && a.gitJob == nil {
				a.toggleAmend()
			}
			return true
		}
		if button {
			if a.canCommit() {
				// The second click on Cancel must not start a new commit.
				if e.clicks <= 1 {
					a.drag = "commitButton"
				}
			} else if a.canCancelGit() {
				a.drag = "commitCancel"
			}
			return true
		}
		if !l.frame.has(e.x, e.y) {
			return true
		}
		a.focus, a.drag = "commit", "commitText"
		a.clickMessage(f, l, e)
	}
	return true
}

func (a *app) dragMessage(f *commitField, l commitLayout, e event) {
	row := f.top + (e.y-l.field.y)/l.line
	if e.y < l.field.y {
		row = f.top - 1
	}
	f.at = a.fieldHit(f, row, e.x-l.field.x-1)
	a.paint = true
}

func (a *app) clickMessage(f *commitField, l commitLayout, e event) {
	f.multiline = true
	f.lastType = time.Time{}
	row := f.top + clamp((e.y-l.field.y)/l.line, 0, l.visible-1)
	f.at = a.fieldHit(f, row, e.x-l.field.x-1)
	if !e.shift {
		f.anchor = f.at
	}
	if e.clicks == 2 && f.text != "" {
		pos := min(f.at, f.prev(f.len()))
		f.anchor, f.at = runStart(&f.input, pos, 0), runEnd(&f.input, pos, f.len())
	}
	if e.clicks >= 3 {
		f.selectAll()
	}
}

func (a *app) commitKey(e event) bool {
	if a.focus != "commit" {
		return false
	}
	switch {
	case e.key == "Escape", e.key == "Tab":
		a.focus = "tree"
	case e.ctrl && (e.key == "Return" || e.key == "Keypad Enter"):
		a.submitCommit()
	default:
		if !a.messageKey(&a.commit, a.commitLayout, e) {
			return false
		}
	}
	a.paint = true
	return true
}

func (a *app) messageKey(f *commitField, layout func() commitLayout, e event) bool {
	f.multiline = true
	switch e.key {
	case "Return", "Keypad Enter":
		f.insert("\n")
	case "Up", "Down", "Home", "End":
		l := layout()
		c := f.lines[l.row]
		switch e.key {
		case "Home":
			f.at = c.Anchor
			if e.ctrl {
				f.at = 0
			}
		case "End":
			f.at = c.Head
			if e.ctrl {
				f.at = len(f.text)
			}
		default:
			delta := 1
			if e.key == "Up" {
				delta = -1
			}
			f.at = a.fieldHit(f, l.row+delta, a.width(&a.files, f.text[c.Anchor:f.at]))
		}
		if !e.shift {
			f.anchor = f.at
		}
		f.lastType = time.Time{}
	default:
		if e.key == "F8" || e.ctrl && (e.key == "G" && e.shift || e.key == "Q" || e.key == "P") {
			return false
		}
		f.key(e)
	}
	a.paint = true
	return true
}
