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
	field, button              box
}

// Give the message the full width with the button below. Short windows and
// narrow sidebars keep both on one row.
func (a *app) commitLayout() commitLayout {
	f := &a.commit
	line := max(18, a.fieldLine())
	bottom := a.contentBottom() - a.searchFooterHeight()
	// Leave room for both headers and at least one file in each tree.
	search := a.searchRow()
	room := bottom - a.syncHeight() - search.y - search.h - a.searchFilters().h - 2*(gitHeaderHeight+a.sidebarStride()+2*treePad) - 26
	const buttonRow = 40
	stacked := a.Width >= 215 && room >= buttonRow+4*line
	button := box{10, bottom - 42, a.Width - 21, 32}
	width, least := a.Width-33, 2
	if stacked {
		room -= buttonRow
	} else {
		w := 32
		if a.Width >= 260 {
			w = 80
		}
		button = box{a.Width - w - 7, bottom - 39, w, 32}
		width, least = max(30, a.Width-w-36), 1
	}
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
	visible := min(max(least, len(f.lines)), 6, max(1, room/line))
	if f.at != f.lastAt || f.lastText != f.text || f.width != width || f.font != line || f.visible != visible {
		f.top = clamp(f.top, row-visible+1, row)
	}
	f.top = clamp(f.top, 0, max(0, len(f.lines)-visible))
	f.lastAt, f.lastText, f.width, f.font, f.visible = f.at, f.text, width, line, visible
	height := visible*line + 26
	if stacked {
		height += buttonRow
	}
	return commitLayout{height, line, visible, row, box{16, bottom - height + 13, width, visible * line}, button}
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
	return a.gitView != nil && !a.git.conflicts && len(a.git.staged) > 0 && strings.TrimSpace(a.commit.text) != "" && a.gitJob == nil && a.syncUI.busy == nil && a.saving == nil && a.pendingStage == nil
}

func (a *app) submitCommit() {
	if !a.canCommit() {
		return
	}
	if s := a.syncUI.snap; s.Operation != "" {
		r, err := loadSyncRecord(s.Root)
		if err != nil {
			a.message(err.Error())
			return
		}
		a.finishIntegration(s, r, false)
		return
	}
	status, msg := a.git.gitStatus, a.commit.text
	a.commit.submitted = msg
	a.runGitJob("Committed staged changes", true, func(ctx context.Context, root string) error {
		return commitStaged(ctx, root, status, msg)
	})
}

func (a *app) drawCommit() {
	l, f := a.commitLayout(), &a.commit
	focused := a.focus == "commit"
	b := l.field.inset(-6)
	a.clip = box{0, b.y - 7, a.Width, l.height}
	a.fill(0, b.y-7, a.Width, 1, a.border)
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.rounded(b, 6, edge)
	a.rounded(b.inset(1), 5, a.bg)
	button := l.button
	label, icon := "Commit", iconCheck
	if button.w > 80 {
		label += a.commitCount()
	}
	bg, fg := a.pane, a.muted
	if a.canCancelGit() {
		label, icon, bg, fg = "Cancel", iconClose, a.bg.mix(a.red, 35), a.red
	} else if a.canCommit() {
		bg, fg = a.blue, a.bg
	}
	if a.syncUI.snap.Operation != "" && icon == iconCheck {
		label = "Continue"
	}
	if (a.canCommit() || icon == iconClose) && button.has(a.mx, a.my) && !a.popupOpen() {
		bg = bg.mix(a.fg, 42)
	}
	if bg == a.pane {
		a.rounded(button, 6, a.border)
		a.rounded(button.inset(1), 5, bg)
	} else if icon == iconCheck {
		a.accentFace(button, 6, bg, false)
	} else {
		a.rounded(button, 6, bg)
	}
	if button.w > 32 {
		a.text(button.x+(button.w-a.width(&a.ui, label))/2, button.y+21, label, fg)
	} else {
		a.icon(icon, button.x+16, button.y+16, fg)
	}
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
			label, fg = "Commit message…", a.muted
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

func (a *app) commitHit(row, x int) int {
	f := &a.commit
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
			row := f.top + (e.y-l.field.y)/l.line
			if e.y < l.field.y {
				row = f.top - 1
			}
			f.at = a.commitHit(row, e.x-l.field.x-1)
			a.paint = true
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
			icon := cursorText
			if button {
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
		a.focus, a.drag = "commit", "commitText"
		f.multiline = true
		f.lastType = time.Time{}
		row := f.top + clamp((e.y-l.field.y)/l.line, 0, l.visible-1)
		f.at = a.commitHit(row, e.x-l.field.x-1)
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
	return true
}

func (a *app) commitKey(e event) bool {
	if a.focus != "commit" {
		return false
	}
	f := &a.commit
	f.multiline = true
	switch e.key {
	case "Escape", "Tab":
		a.focus = "tree"
	case "Return", "Keypad Enter":
		if e.ctrl {
			a.submitCommit()
		} else {
			f.insert("\n")
		}
	case "Up", "Down", "Home", "End":
		l := a.commitLayout()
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
			f.at = a.commitHit(l.row+delta, a.width(&a.files, f.text[c.Anchor:f.at]))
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
