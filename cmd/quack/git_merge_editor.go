package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Result storage is independent of the tab underneath and never shares the
// ordinary editor's save or stage commands.
type mergeEditor struct {
	wrap      *mergeWrap
	skipZ     bool
	snap      syncSnapshot
	record    *syncRecord
	field     input
	row, x    int
	problem   string
	selecting bool
}

func (c *mergeEditor) save() bool {
	d := c.record.Conflict
	d.Result.Data = []byte(c.field.text)
	d.Cursor = c.field.at
	d.Anchor = c.field.anchor
	d.Scroll = c.row
	d.Horizontal = c.x
	d.WrapSub = 0
	if c.wrap != nil {
		d.WrapSub = c.wrap.sub
	}
	if e := c.record.save(); e != nil {
		c.problem = e.Error()
		return false
	}
	c.problem = ""
	return true
}

type mergeBlock struct {
	from, to    int
	left, right string
}

func mergeBlocks(text string) []mergeBlock {
	var list []mergeBlock
	start, left, mid, right := -1, 0, -1, -1
	for pos := 0; pos < len(text); {
		end := strings.IndexByte(text[pos:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += pos + 1
		}
		line := strings.TrimRight(text[pos:end], "\r\n")
		switch {
		case strings.HasPrefix(line, "<<<<<<< "):
			start, left, mid, right = pos, end, -1, -1
		case start >= 0 && strings.HasPrefix(line, "||||||| "):
			mid = pos
		case start >= 0 && line == "=======":
			if mid < 0 {
				mid = pos
			}
			right = end
		case start >= 0 && right >= 0 && strings.HasPrefix(line, ">>>>>>> "):
			list = append(list, mergeBlock{start, end, text[left:mid], text[right:pos]})
			start = -1
		}
		pos = end
	}
	return list
}

// Accepting a side needs a complete block. Before staging, also catch what
// is left of a half-edited one and the longer markers Git can be set to use.
func hasConflictMarker(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		for _, c := range "<|>" {
			rest := strings.TrimLeft(line, string(c))
			if len(line)-len(rest) >= 7 && strings.HasPrefix(rest, " ") {
				return true
			}
		}
	}
	return false
}

// Restored local work is not staged and may contain such lines on purpose.
func (c *mergeEditor) unresolved() bool {
	return len(mergeBlocks(c.field.text)) > 0 || c.record.Conflict.Stage == "merge" && hasConflictMarker(c.field.text)
}
func (c *mergeEditor) accept(which int) {
	f := &c.field
	blocks := mergeBlocks(f.text)
	if len(blocks) == 0 {
		c.problem = "No more marked conflicts · edit the result or mark resolved"
		return
	}
	block := blocks[0]
	for _, b := range blocks {
		if f.at < b.to {
			block = b
			break
		}
	}
	value := []string{block.left, block.right, block.left + block.right}[which]
	f.splice(block.from, block.to, value, false)
}
func mergeLine(text string, row int) (int, string) {
	start := 0
	for i := 0; i < row; i++ {
		n := strings.IndexByte(text[start:], '\n')
		if n < 0 {
			return len(text), ""
		}
		start += n + 1
	}
	line, _, ended := strings.Cut(text[start:], "\n")
	if ended {
		line = strings.TrimSuffix(line, "\r")
	}
	return start, line
}
func mergePosition(f *input) (int, int) {
	return strings.Count(f.text[:f.at], "\n"), f.at - 1 - strings.LastIndexByte(f.text[:f.at], '\n')
}
func (a *app) mergeButtons(c *mergeEditor, hit *event) {
	d := c.record.Conflict
	y := a.barHeight() + (a.h-a.barHeight())/2
	actions := []string{"Use left", "Use right", "Both", "Next", "Save", "Mark resolved", "Back"}
	if d.Stage != "merge" {
		actions[4] = "Keep draft"
		actions[5] = "Apply result"
	}
	right := a.w - 6
	for i := len(actions) - 1; i >= 0; i-- {
		label := actions[i]
		width := a.width(&a.small, label) + 16
		right -= width
		b := box{right, y, width - 2, 26}
		if hit == nil {
			face := box{b.x, y + 3, b.w, toolHeight}
			if over := a.overTool(b); i == 5 {
				a.toolText(face, label, false, a.actionFace(face, actionRadius, primaryAction, over, false))
			} else {
				a.toolButton(face, label, false, over)
			}
			continue
		}
		if !b.has(hit.x, hit.y) {
			continue
		}
		switch i {
		case 0, 1, 2:
			c.accept(i)
		case 3:
			blocks := mergeBlocks(c.field.text)
			if len(blocks) > 0 {
				k := blocks[0].from
				for _, p := range blocks {
					if p.from > c.field.at {
						k = p.from
						break
					}
				}
				c.field.lastType = time.Time{}
				c.field.at = k
				c.field.anchor = k
			}
		case 4, 5, 6:
			a.finishMergeEdit(c, i)
		}
		return
	}
}
func (a *app) finishMergeEdit(c *mergeEditor, action int) {
	if !c.save() {
		return
	}
	if action == 6 || action == 4 && c.record.Conflict.Stage != "merge" {
		a.syncUI.editor = nil
		a.syncUI.next = time.Time{}
		return
	}
	if action == 5 && c.unresolved() {
		c.problem = "Resolve the remaining conflict markers first"
		return
	}
	a.resolveFile(c.snap, c.record, action == 5)
}
func (a *app) mergeEvent(e event) bool {
	c := a.syncUI.editor
	if c == nil || a.picker != nil || e.kind == evQuit || e.kind == evWindow || e.kind == evRaise {
		return false
	}
	f := &c.field
	top := a.barHeight() + (a.h-a.barHeight())/2 + 28
	line := max(18, a.fieldLine()+2)
	rows := max(1, (a.h-top-24)/line)
	a.paint = true
	if e.kind == evKey {
		c.skipZ = false
		if e.alt && !e.altGr && !e.shift && !e.ctrl && e.key == "Z" {
			c.skipZ = true
			a.setWrap(c.wrapName(), false)
			return true
		}
		if e.ctrl && e.shift && e.key == "P" {
			a.showPicker(&commandPalette{focus: a.focus, hint: "Type a command", all: []command{{"Toggle Word Wrap", "Z", alt, toggleWordWrap}, {"Use Default Word Wrap", "", 0, defaultWordWrap}}})
			return true
		}
	}
	if e.kind == evText && c.skipZ {
		c.skipZ = false
		if strings.EqualFold(e.key, "Z") {
			return true
		}
	}
	if e.kind == evDown && e.button == 1 && a.mergeWrapBox().has(e.x, e.y) {
		a.setWrap(c.wrapName(), false)
		return true
	}
	w := a.mergeLayout(c)
	switch e.kind {
	case evWheel:
		if w != nil {
			if e.shift || e.dy == 0 {
				return true
			}
			side := 2
			if e.y < top {
				side = 0
			}
			pos := a.stepMerge(w, side, mergePoint{c.row, w.sub}, -int(e.dy*3))
			c.row, w.sub = pos.line, pos.sub
		} else if e.shift || e.dx != 0 {
			c.x = max(0, c.x+int((e.dx-e.dy)*42))
		} else {
			c.row = clamp(c.row-int(e.dy*3), 0, strings.Count(f.text, "\n"))
		}
		c.save()
		return true
	case evMouse, evDown, evUp:
		a.mx, a.my = e.x, e.y
		if e.kind == evUp {
			c.selecting = false
			return true
		}
		if e.kind == evMouse && !c.selecting {
			return true
		}
		if e.kind == evDown && e.y < top {
			a.mergeButtons(c, &e)
			if a.syncUI.editor == nil || a.syncUI.writing {
				return true
			}
		} else {
			f.lastType = time.Time{}
			if w != nil {
				w.goal = -1
				a.hitMerge(c, a.stepMerge(w, 2, mergePoint{c.row, w.sub}, (e.y-top)/line), e.x-12)
			} else {
				start, body := mergeLine(f.text, max(0, c.row+(e.y-top)/line))
				col := a.inputHit(&input{text: body}, e.x-12+c.x)
				f.at = start + col.Head
			}
			if e.kind == evDown {
				c.selecting = true
				if !e.shift {
					f.anchor = f.at
				}
			}
		}
	case evText:
		f.insert(e.key)
	case evKey:
		switch e.key {
		case "Escape":
			a.finishMergeEdit(c, 6)
			return true
		case "S":
			if e.ctrl {
				a.finishMergeEdit(c, 4)
				return true
			}
		case "Return", "Keypad Enter":
			if e.ctrl {
				a.finishMergeEdit(c, 5)
				return true
			}
			f.insert("\n")
		case "Tab":
			f.insert("\t")
		case "Up", "Down", "PageDown", "PageUp", "Home", "End":
			f.lastType = time.Time{}
			if w != nil {
				a.moveMerge(c, e, rows)
				break
			}
			row, col := mergePosition(f)
			row += map[string]int{"Up": -1, "Down": 1, "PageUp": -rows, "PageDown": rows}[e.key]
			start, l := mergeLine(f.text, max(0, row))
			col = min(len(l), col)
			if e.key == "Home" {
				col = 0
			} else if e.key == "End" {
				col = len(l)
			}
			for col > 0 && col < len(l) && !utf8.RuneStart(l[col]) {
				col--
			}
			f.at = start + col
			if !e.shift {
				f.anchor = f.at
			}
		default:
			if w != nil {
				w.previous = false
				w.goal = -1
			}
			f.key(e)
		}
	}
	if w != nil {
		a.revealMerge(c, rows)
	} else {
		row, col := mergePosition(f)
		c.row = clamp(c.row, max(0, row-rows+1), row)
		px := a.width(&a.files, f.text[f.at-col:f.at])
		c.x = clamp(c.x, max(0, px-a.w+36), px)
	}
	if c.problem == "" || e.kind == evText || e.kind == evKey {
		c.save()
	}
	return true
}

func (a *app) drawMergeEditor(c *mergeEditor) {
	d := c.record.Conflict
	height := max(18, a.fieldLine()+2)
	bar := a.barHeight()
	middle := bar + (a.h-bar)/2
	a.full()
	a.fill(0, bar, a.w, a.h-bar, a.bg)
	w := a.mergeLayout(c)
	pane := func(b box, side int) {
		editable := side == 2
		if w != nil {
			a.clip = b
			a.drawMergeRows(c, side, b, height)
			a.full()
			return
		}
		value := c.field.text
		if side == 0 {
			value = string(d.Left.Data)
		} else if side == 1 {
			value = string(d.Right.Data)
		}
		a.clip = b
		pos, _ := mergeLine(value, c.row)
		for y := b.y; y < b.y+b.h && pos <= len(value); y += height {
			l, _, _ := strings.Cut(value[pos:], "\n")
			x := b.x + 12 - c.x
			fg := a.fg
			if editable {
				if strings.HasPrefix(l, "<<<<<<<") || strings.HasPrefix(l, ">>>>>>>") || l == "=======" {
					fg = a.red
				}
				f := &c.field
				lo, hi := max(pos, min(f.at, f.anchor)), min(pos+len(l), max(f.at, f.anchor))
				if lo < hi {
					a.fill(x+a.width(&a.files, l[:lo-pos]), y, a.width(&a.files, value[lo:hi]), height, a.selection)
				}
				if pos <= f.at && f.at <= pos+len(l) {
					a.fill(x+a.width(&a.files, l[:f.at-pos]), y, 2, height, a.blue)
				}
			}
			a.label(&a.files, x, y+height/2+a.fileBaseline, l, fg)
			pos += len(l) + 1
		}
		a.full()
	}
	labels := [2]string{"Current · " + c.snap.Branch, "Incoming · " + c.snap.Pull.name()}
	if c.snap.Operation == "Rebase" {
		labels = [2]string{"Updated branch", "Commit being replayed"}
	}
	if d.Stage != "merge" {
		labels = [2]string{"Updated file", "Local " + d.Stage}
	}
	a.fill(0, bar, a.w, 26, a.top)
	half := a.w / 2
	for i := range labels {
		a.note(i*half+12, bar+17, a.fitName(&a.small, labels[i]+"   "+d.Name, half-22), a.blue)
		pane(box{i * half, bar + 26, half, middle - bar - 27}, i)
	}
	a.fill(half, bar, 1, middle-bar, a.border)
	a.fill(0, middle, a.w, 28, a.top)
	a.note(10, middle+18, "RESULT", a.dim)
	a.mergeButtons(c, nil)
	pane(box{0, middle + 28, a.w, a.h - middle - 52}, 2)
	a.fill(0, a.h-24, a.w, 24, a.top)
	n := len(mergeBlocks(c.field.text))
	word := "conflicts"
	if n == 1 {
		word = "conflict"
	}
	note := fmt.Sprintf("%s · %d %s remaining   ·   Ctrl+Enter to resolve", d.Name, n, word)
	if c.problem != "" {
		note = c.problem
	} else if a.notice != "" {
		note = a.notice
	}
	a.note(10, a.h-8, a.fitName(&a.small, note, a.w-76), a.fg)
	a.drawWrapButton(a.mergeWrapBox(), c.wrapName())
}
