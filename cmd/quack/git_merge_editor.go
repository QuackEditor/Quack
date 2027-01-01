package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Result storage is independent of the tab underneath and never shares the
// ordinary editor's save or stage commands.
type mergeEditor struct {
	workspace *workspaceMerge
	draftPath string
	snap      syncSnapshot
	record    *syncRecord
	incoming  string // the branch or commit being merged
	field     input
	problem   string
	saveAt    time.Time // when to store what was typed

	view   *mergeView
	indent indentation
	start  bool // show the first conflict once there is a layout

	// The first row on screen of the result and of the versions above it, and
	// which of them the other follows.
	at, above    position
	versionsLead bool
	col          position

	previous  bool // the caret is at the end of a wrapped row, not on the next
	goal      int  // the column that Up and Down return to, or -1
	selecting bool
	words     cursor // the word or line that a double or triple click picked
	unit      int    // clicks that began the selection
}

// The merge view while it fills the editor.
func (a *app) merging() *mergeEditor {
	if a.settings != nil || a.welcome != nil {
		return nil
	}
	return a.syncUI.editor
}

// Storing a large file takes too long to do for every key.
const mergeSaveDelay = 400 * time.Millisecond

func (a *app) pollMerge(now time.Time) {
	if c := a.syncUI.editor; c != nil && !c.saveAt.IsZero() && !now.Before(c.saveAt) {
		a.storeMerge()
	}
}

// The recovery record is about to be read, or typing paused.
func (a *app) storeMerge() {
	if c := a.syncUI.editor; c != nil && !c.saveAt.IsZero() {
		c.save()
		a.paint = a.paint || c.problem != ""
	}
}

func (c *mergeEditor) save() bool {
	c.saveAt = time.Time{}
	d := c.record.Conflict
	d.Result.Data = []byte(c.field.text)
	d.Cursor = c.field.at
	d.Anchor = c.field.anchor
	if v := c.view; v != nil {
		d.Scroll, d.WrapSub = v.lineAt(true, int(c.at))
		d.Horizontal = int(c.col)
	}
	if e := c.saveDraft(); e != nil {
		c.problem = e.Error()
		return false
	}
	c.problem = ""
	return true
}

// A conflict in the result. The marker lines start at from, base, mid and
// end. Without the original text base is mid.
type mergeBlock struct {
	from, to       int
	base, mid, end int
	left, right    string
	unsure         bool // which line is the separator
}

// A file can have lines that look like the separator, for example under a
// heading. The real one splits the conflict into text of the two versions.
func (b mergeBlock) fits(d *conflictDraft) bool {
	in := func(part string, v syncFile) bool {
		plain := strings.NewReplacer("\r\n", "\n")
		return strings.Contains(plain.Replace("\n"+string(v.Data)+"\n"), plain.Replace("\n"+part))
	}
	return d != nil && in(b.left, d.Left) && in(b.right, d.Right)
}

func mergeBlocks(text string, d *conflictDraft) []mergeBlock {
	var list []mergeBlock
	start, left, base := -1, 0, -1
	var mids [][2]int // the lines that can be the separator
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
			start, left, base, mids = pos, end, -1, nil
		case start >= 0 && strings.HasPrefix(line, "||||||| "):
			base, mids = pos, nil
		case start >= 0 && line == "=======":
			mids = append(mids, [2]int{pos, end})
		case start >= 0 && len(mids) > 0 && strings.HasPrefix(line, ">>>>>>> "):
			block := func(mid [2]int) mergeBlock {
				b := mergeBlock{from: start, to: end, base: base, mid: mid[0], end: pos, right: text[mid[1]:pos]}
				if base < 0 {
					b.base = mid[0]
				}
				b.left = text[left:b.base]
				return b
			}
			b := block(mids[0])
			if len(mids) > 1 {
				i := slices.IndexFunc(mids, func(mid [2]int) bool { return block(mid).fits(d) })
				b = block(mids[max(0, i)])
				b.unsure = i < 0
			}
			list = append(list, b)
			start = -1
		}
		pos = end
	}
	return list
}

// Accepting a side needs a complete block. Before staging, also catch what
// is left of a half-edited one and the longer markers Git can be set to use.
func hasConflictMarker(text string) bool {
	for line := range strings.SplitSeq(text, "\n") {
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
	if c.record.Conflict.gone() >= 0 {
		return false
	}
	return len(c.blocks()) > 0 || c.record.Conflict.Stage == "merge" && hasConflictMarker(c.field.text)
}

// The conflict at the caret or after it. After the last one, start over.
func activeBlock(blocks []mergeBlock, at int) int {
	for i, b := range blocks {
		if at < b.to {
			return i
		}
	}
	return 0
}

func (c *mergeEditor) blocks() []mergeBlock {
	if c.record == nil {
		return mergeBlocks(c.field.text, nil)
	}
	return mergeBlocks(c.field.text, c.record.Conflict)
}

func (c *mergeEditor) accept(which int) {
	blocks := c.blocks()
	if len(blocks) == 0 {
		c.problem = "No more marked conflicts · edit the result or mark resolved"
		return
	}
	c.acceptBlock(blocks[activeBlock(blocks, c.field.at)], which)
}

func (c *mergeEditor) acceptBlock(b mergeBlock, which int) {
	if b.unsure {
		c.problem = "Several ======= lines in this conflict · undo your edit or remove the markers by hand"
		return
	}
	value := []string{b.left, b.right, b.left + b.right}[which]
	c.field.splice(b.from, b.to, value, false)
	c.previous, c.goal = false, -1
}

func (a *app) runMergeAction(c *mergeEditor, action mergeAction, region int) {
	v, _ := a.mergeView(c)
	if d := c.record.Conflict; d.gone() >= 0 && action <= useBoth {
		a.paint = true
		switch action {
		case mergeAction(d.gone()):
			if c.save() {
				d.Result = syncFile{}
				a.resolveFile(c.snap, c.record, true)
			}
		case useCurrent, useIncoming:
			a.finishMergeEdit(c, 5)
		}
		return
	}
	switch action {
	case useCurrent, useIncoming, useBoth:
		c.problem = ""
		if region >= 0 && region < len(v.regions) {
			c.acceptBlock(v.regions[region].mergeBlock, int(action))
		} else {
			c.accept(int(action))
			a.revealMerge(c)
		}
		if c.problem == "" {
			c.save()
		}
	case prevConflict, nextConflict:
		n := len(v.regions)
		if n == 0 {
			break
		}
		i := activeBlock(v.blocks(), c.field.at)
		if at := v.regions[i].from; action == prevConflict {
			i--
		} else if c.field.at >= at && c.field.at < v.regions[i].to {
			i++
		}
		a.showConflict(c, (i+n)%n)
	case undoMerge:
		if len(c.field.undo) == 0 {
			break
		}
		c.field.history(false)
		a.mergeEdited(c)
	case saveMerge:
		a.finishMergeEdit(c, 4)
	case resolveMerge:
		a.finishMergeEdit(c, 5)
	}
	a.paint = true
}

func (a *app) finishMergeEdit(c *mergeEditor, action int) {
	if !c.save() {
		return
	}
	if action == 6 && a.mergeTabOpen() {
		if a.current().Preview {
			a.removeTab(a.Active, false)
		}
		return
	}
	if action == 6 || action == 4 && c.record.Conflict.Stage != "merge" {
		a.closeMerge()
		return
	}
	if action == 5 && c.unresolved() {
		c.problem = "Resolve the remaining conflict markers first"
		return
	}
	a.resolveFile(c.snap, c.record, action == 5)
}

// Take over the editor from whatever filled it, as a newly opened tab would.
func (a *app) openMerge(c *mergeEditor) {
	a.closeRevision()
	a.closeReview()
	if v := a.inspection(); v != nil {
		if a.history.fromBlame {
			a.closeHistory()
		} else {
			a.endInspection()
		}
	}
	a.endComparison()
	a.closeHunk()
	a.cancelScan()
	a.stopScroll()
	a.keys.resetFocus()
	a.dismissCommitHint()
	if a.lsp != nil {
		a.dismissHover()
	}
	c.goal = -1
	a.drag = ""
	if c.tabbed() {
		a.selectMergeTab(c.record.Conflict.Name)
	}
	a.syncUI.editor = c
	a.bindEditor()
	a.focus, a.paint = "code", true
}

func (a *app) closeMerge() {
	if a.syncUI.editor == nil {
		return
	}
	a.stopScroll()
	if strings.HasPrefix(a.drag, "merge") {
		a.drag = ""
	}
	if t := a.current(); t.merges() {
		t.diff.asked = false
	}
	if c := a.syncUI.editor; c.tabbed() {
		if a.syncUI.fields == nil {
			a.syncUI.fields = make(map[string]input)
		}
		a.syncUI.fields[c.record.Conflict.Name] = c.field
	}
	a.syncUI.editor = nil
	a.syncUI.next = time.Time{}
	a.bindEditor()
	a.paint = true
}

// Keep the draft when something else opens in the editor. If it can't be
// saved, the merge view stays and shows why.
func (a *app) leaveMerge() bool {
	if c := a.syncUI.editor; c != nil {
		if !c.save() {
			return false
		}
		a.closeMerge()
	}
	return true
}

// Handle input meant for the merge view. The sidebar, tabs, status bar and
// shortcuts that don't edit text work as they do beside any file.
func (a *app) mergeEvent(e event) bool {
	c := a.merging()
	if c == nil {
		return false
	}
	switch e.kind {
	case evMouse, evDown, evUp:
		if e.kind == evDown {
			a.keys.stroke = ""
		}
		return a.mergeMouse(c, e)
	case evText, evKey:
		if a.focus != "code" || a.dialog != "" || a.popupOpen() || a.confirming() {
			return false
		}
		if e.kind == evText {
			a.mergeText(c, e.key)
			return true
		}
		if a.keys.stroke != "" {
			return false
		}
		if k := e.stroke(); k != "Ctrl+Enter" { // always resolves the file
			m := a.keymap()
			i, bound := m.keys[k]
			native, usual := nativeCommands[k]
			if m.starts[k] || bound != usual || i != native {
				// The key has another meaning now. Its command comes back here.
				return false
			}
		}
		return a.mergeKey(c, e)
	}
	return false
}

func (a *app) mergeText(c *mergeEditor, s string) {
	skip := a.keys.skipText
	a.keys.skipText = ""
	if a.suppressText || skipsText(skip, s) {
		a.suppressText = false
		return
	}
	c.field.insert(s)
	a.mergeEdited(c)
}

func (a *app) mergeEdited(c *mergeEditor) {
	c.previous, c.goal = false, -1
	a.revealMerge(c)
	c.saveAt = time.Now().Add(mergeSaveDelay)
	a.paint = true
}

func (a *app) mergeKey(c *mergeEditor, e event) bool {
	a.keys.skipText = ""
	f := &c.field
	plain := !e.ctrl && !e.alt
	switch e.key {
	case "Escape":
		if !plain {
			return false
		}
		a.finishMergeEdit(c, 6)
	case "F7":
		if !plain {
			return false
		}
		action := nextConflict
		if e.shift {
			action = prevConflict
		}
		a.runMergeAction(c, action, -1)
	case "1", "2", "3":
		if !e.alt || e.altGr || e.ctrl || e.shift {
			return false
		}
		a.keys.skipText = e.key
		a.runMergeAction(c, mergeAction(e.key[0]-'1'), -1)
	case "Z":
		if e.alt && !e.altGr && !e.ctrl && !e.shift {
			a.keys.skipText = "Z"
			a.setWrap(c.wrapName(), false)
			break
		}
		if !e.ctrl || e.alt {
			return false
		}
		f.key(e)
		a.mergeEdited(c)
	case "S":
		if !e.ctrl || e.shift || e.alt {
			return false
		}
		a.finishMergeEdit(c, 4)
	case "A", "C", "X", "V", "Y":
		if !e.ctrl || e.alt || e.shift && e.key != "V" {
			return false
		}
		f.key(e)
		if e.key == "X" || e.key == "V" || e.key == "Y" {
			a.mergeEdited(c)
		}
	case "Return", "Keypad Enter":
		if e.alt {
			return false
		}
		if e.ctrl {
			a.finishMergeEdit(c, 5)
			break
		}
		c.newLine()
		a.mergeEdited(c)
	case "Tab":
		if !plain {
			return false
		}
		if !e.shift {
			f.insert(c.indent.unit())
			a.mergeEdited(c)
		}
	case "Up", "Down", "PageUp", "PageDown", "Home", "End":
		if e.alt || e.ctrl && e.key != "Home" && e.key != "End" {
			return false
		}
		if e.ctrl {
			f.key(e)
			c.previous, c.goal = false, -1
		} else {
			a.moveMerge(c, e)
		}
		a.revealMerge(c)
	case "Left", "Right", "Backspace", "Delete":
		if e.alt {
			return false
		}
		before := f.text
		f.key(e)
		if f.text != before {
			a.mergeEdited(c)
			break
		}
		c.previous, c.goal = false, -1
		a.revealMerge(c)
	default:
		return false
	}
	a.paint = true
	return true
}

// Keep the indentation, and the line ending the file uses.
func (c *mergeEditor) newLine() {
	f := &c.field
	from := min(f.at, f.anchor)
	start := strings.LastIndexByte(f.text[:from], '\n') + 1
	indent := start
	for indent < from && (f.text[indent] == ' ' || f.text[indent] == '\t') {
		indent++
	}
	f.insert("\n" + f.text[start:indent])
}

func (a *app) mergeMouse(c *mergeEditor, e event) bool {
	if c.selecting {
		a.mx, a.my, a.paint = e.x, e.y, true
		switch e.kind {
		case evUp:
			if e.button == 1 {
				c.selecting = false
				c.save()
			}
		case evMouse:
			a.selectMerge(c, e, true)
		}
		return true
	}
	if e.kind != evDown || a.drag != "" || a.popupOpen() || a.confirming() || a.dialog != "" || a.onSplit(e.x) {
		return false
	}
	v, f := a.mergeView(c)
	handle := a.mergeHandle(f)
	if !f.area.has(e.x, e.y) {
		return false
	}
	a.mx, a.my, a.paint = e.x, e.y, true
	a.focus = "code"
	a.dismissCommitHint()
	if e.button != 1 {
		return true
	}
	a.link, a.quickClick, a.quickCommit = editorLink{}, "", ""
	if b, ok := a.mergeButtonAt(e.x, e.y); ok {
		a.stopScroll()
		c.problem = ""
		a.runMergeAction(c, b.action, b.region)
		return true
	}
	if handle.has(e.x, e.y) || f.bar.has(e.x, e.y) {
		if e.clicks == 2 {
			a.syncUI.mergeShare = 0
		} else {
			a.drag, a.grab = "mergeSplit", e.y-f.bar.y
		}
		return true
	}
	for _, result := range []bool{false, true} {
		s, mode := a.mergeList(c, v, f, result), "mergeTopScroll"
		if result {
			mode = "mergeScroll"
		}
		if a.mergeTrack(s).has(e.x, e.y) {
			a.stopScroll()
			c.versionsLead = !result
			a.startDrag(s, e.y, mode)
			return true
		}
	}
	if f.panes[resultPane].has(e.x, e.y) {
		c.selecting, c.unit = true, e.clicks
		a.selectMerge(c, e, false)
		a.stopScroll()
		return true
	}
	// Pick the conflict under the pointer.
	if f.panes[0].has(e.x, e.y) || f.panes[1].has(e.x, e.y) {
		row, _ := v.lineAt(false, a.mergeList(c, v, f, false).index(e.y))
		for _, r := range v.regions {
			if row >= r.rows[0] && row < r.rows[1] {
				c.field.lastType = time.Time{}
				c.field.at, c.field.anchor, c.previous, c.goal = r.from, r.from, false, -1
			}
		}
	}
	return true
}

func (a *app) selectMerge(c *mergeEditor, e event, extend bool) {
	v, frame := a.mergeView(c)
	f, pane := &c.field, frame.panes[resultPane]
	s := a.mergeList(c, v, frame, true)
	y := e.y
	if extend {
		y = clamp(y, pane.y-s.stride, pane.y+pane.h+s.stride-1)
	}
	row := int(math.Floor(float64(y-s.origin()) / float64(s.stride)))
	f.lastType = time.Time{}
	c.goal = -1
	a.hitMergeRow(c, v, max(0, row), e.x-pane.x-frame.gutter[resultPane]+c.col.pixels(a.cw))
	span := point(f.at)
	switch {
	case c.unit == 2:
		at := f.at
		if at == f.len() || f.text[at] == '\n' || f.text[at] == '\r' {
			at = f.prev(at)
		}
		if f.len() > 0 {
			span = cursor{runStart(f, at, 0), runEnd(f, at, f.len())}
		}
	case c.unit >= 3:
		m := &v.panes[resultPane]
		line := m.lineAt(f.at)
		span = cursor{m.starts[line], f.len()}
		if line+1 < m.lines() {
			span.Head = m.starts[line+1]
		}
	}
	if !extend {
		c.words = span
		f.at = span.Head
		if c.unit > 1 || !e.shift {
			f.anchor = span.Anchor
		}
		return
	}
	if c.unit > 1 {
		span = c.words.through(span)
		f.anchor = span.Anchor
	}
	f.at = span.Head
	a.revealMerge(c)
}

func (a *app) mergePointer(x, y int) (icon int, ok bool) {
	c := a.merging()
	if c == nil || a.drag != "" && a.drag != "mergeSplit" {
		return cursorArrow, false
	}
	if a.drag == "mergeSplit" {
		return cursorNS, true
	}
	_, f := a.mergeView(c)
	if !f.area.has(x, y) {
		return cursorArrow, false
	}
	if _, ok := a.mergeButtonAt(x, y); ok {
		return cursorHand, true
	}
	if a.mergeHandle(f).has(x, y) {
		return cursorNS, true
	}
	if pane := f.panes[resultPane]; pane.has(x, y) && x >= pane.x+f.gutter[resultPane] {
		return cursorText, true
	}
	return cursorArrow, true
}
