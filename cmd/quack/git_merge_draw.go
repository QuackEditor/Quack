package main

import (
	"sort"
	"strconv"
	"strings"
)

type mergeAction int

const (
	useCurrent mergeAction = iota
	useIncoming
	useBoth
	prevConflict
	nextConflict
	saveMerge
	resolveMerge
	undoMerge
)

type mergeButton struct {
	box
	icon            symbol
	label, tip, key string
	kind            actionKind
	action          mergeAction
	region          int // -1 for the conflict at the caret
	small           bool
}

const mergeButtonIcon = 17

func (a *app) mergeButtonWidth(label string) int {
	if label == "" {
		return 24
	}
	return a.width(&a.small, label) + mergeButtonIcon + 15
}

func (c *mergeEditor) sideNames() (names [2]string, uses [2]string) {
	d := c.record.Conflict
	if d.Stage != "merge" {
		return [2]string{"Updated file", "Local " + d.Stage}, [2]string{"Use updated", "Use local"}
	}
	if c.snap.Operation == "Rebase" {
		names = [2]string{"Updated branch", "Commit being replayed"}
		if i := d.gone(); i >= 0 {
			names[i] += " · deleted"
		}
		return names, [2]string{"Use branch", "Use commit"}
	}
	names, uses = [2]string{"Current", "Incoming"}, [2]string{"Use current", "Use incoming"}
	switch c.snap.Operation {
	case "Cherry-pick":
		names[1], uses[1] = "Picked commit", "Use commit"
	case "Revert":
		names[1], uses[1] = "Without commit", "Use reverted"
	case "":
		names[1], uses[1] = "Stashed", "Use stashed"
	}
	if i := d.gone(); i >= 0 {
		names[i], names[1-i] = "Deleted", "Changed"
	}
	for i, name := range []string{c.snap.Branch, c.incoming} {
		if name != "" {
			names[i] += " · " + name
		}
	}
	return names, uses
}

// Every button on screen, for drawing, clicks and hints alike.
func (a *app) mergeButtons(c *mergeEditor, v *mergeView, f mergeFrame) []mergeButton {
	var list []mergeButton
	mid := func(b box) int { return b.y + (b.h-toolHeight)/2 }
	_, uses := c.sideNames()
	tips := [2]string{uses[0] + " version", uses[1] + " version"}
	left := len(v.regions)
	if left > 0 {
		for side, head := range f.heads {
			label := uses[side]
			w := a.mergeButtonWidth(label)
			if head.w < w+90 {
				label, w = "", 24
			}
			list = append(list, mergeButton{box: box{head.x + head.w - w - 6, mid(head), w, toolHeight}, icon: iconArrowDown, label: label,
				tip: tips[side] + " for this conflict", key: []string{"Alt+1", "Alt+2"}[side], action: mergeAction(side), region: -1})
		}
	}
	d := c.record.Conflict
	save, resolve := "Save", "Mark resolved"
	saveTip, resolveTip := "Save the result without marking it resolved", "Save the result and mark the file resolved"
	if d.Stage != "merge" {
		save, resolve = "Keep draft", "Apply result"
		saveTip, resolveTip = "Keep this result for later", "Restore the file with this result"
	}
	both, undo := "Use both", "Undo"
	if v.gone >= 0 {
		save, resolve, both = "Save", "Keep file", "Delete file"
		resolveTip = "Keep the result and mark the file resolved"
	}
	room := f.bar.w - 150
	fit := func(labels ...*string) {
		used := 30
		if left > 0 {
			used += 2 * 24
		} else if v.gone < 0 {
			used -= a.mergeButtonWidth(both) + 4 // not shown
		}
		if v.gone < 0 {
			used += a.mergeButtonWidth(undo) + 4
		}
		for _, l := range []string{save, resolve, both} {
			used += a.mergeButtonWidth(l) + 4
		}
		for _, l := range labels {
			if used > room {
				used += 24 - a.mergeButtonWidth(*l)
				*l = ""
			}
		}
	}
	if v.gone < 0 {
		fit(&undo)
	}
	fit(&save, &both, &resolve)
	right := f.bar.x + f.bar.w - 6
	add := func(b mergeButton) {
		w := a.mergeButtonWidth(b.label)
		right -= w
		b.box = box{right, mid(f.bar), w, toolHeight}
		right -= 4
		list = append(list, b)
	}
	kind := primaryAction
	if v.unresolved {
		kind = disabledAction
	}
	add(mergeButton{icon: iconCheck, label: resolve, tip: resolveTip, key: "Ctrl+Enter", kind: kind, action: resolveMerge, region: -1})
	add(mergeButton{icon: iconSave, label: save, tip: saveTip, key: "Ctrl+S", action: saveMerge, region: -1})
	if v.gone >= 0 {
		add(mergeButton{icon: iconTrash, label: both, tip: "Accept the deletion and mark the file resolved", key: []string{"Alt+1", "Alt+2"}[v.gone],
			kind: dangerAction, action: mergeAction(v.gone), region: -1})
	}
	// Always there, so the buttons beside it stay in place.
	// A deleted file has no choices to undo, only edits.
	addUndo := func() {
		if v.gone >= 0 {
			return
		}
		kind := plainAction
		if len(c.field.undo) == 0 {
			kind = disabledAction
		}
		add(mergeButton{icon: iconUndo, label: undo, tip: "Undo the last choice or edit", key: "Ctrl+Z", kind: kind, action: undoMerge, region: -1})
	}
	if left == 0 {
		addUndo()
		return list
	}
	add(mergeButton{icon: iconUseBoth, label: both, tip: "Use both versions for this conflict", key: "Alt+3", action: useBoth, region: -1})
	addUndo()
	right -= 6
	add(mergeButton{icon: iconDown, tip: "Next conflict", key: "F7", action: nextConflict, region: -1})
	add(mergeButton{icon: iconUp, tip: "Previous conflict", key: "Shift+F7", action: prevConflict, region: -1})

	// Each conflict in the result has its own choices beside its first line.
	s := a.mergeList(c, v, f, true)
	pane := f.panes[resultPane]
	for i, r := range v.regions {
		y := s.origin() + v.screenRow(true, r.line)*s.stride
		if y+s.stride <= pane.y {
			continue
		} else if y >= pane.y+pane.h {
			break
		}
		labels := [3]string{strings.TrimPrefix(uses[0], "Use "), strings.TrimPrefix(uses[1], "Use "), "both"}
		icons := [3]symbol{iconCheck, iconCheck, iconUseBoth}
		total := 0
		for k := range labels {
			labels[k] = strings.ToUpper(labels[k][:1]) + labels[k][1:]
			total += a.mergeButtonWidth(labels[k]) + 2
		}
		if total > pane.w-f.gutter[resultPane]-14*a.cw {
			labels = [3]string{}
		}
		x := pane.x + pane.w - 4
		h := min(toolHeight, s.stride-2)
		for k := 2; k >= 0; k-- {
			w := a.mergeButtonWidth(labels[k])
			x -= w
			tip := "Use both versions here"
			if k < 2 {
				tip = tips[k] + " here"
			}
			list = append(list, mergeButton{box: box{x, y + (s.stride-h)/2, w, h}, icon: icons[k], label: labels[k], tip: tip, action: mergeAction(k), region: i, small: true})
			x -= 2
		}
	}
	return list
}

func (a *app) mergeButtonAt(x, y int) (mergeButton, bool) {
	c := a.merging()
	if c == nil {
		return mergeButton{}, false
	}
	v, f := a.mergeView(c)
	if !f.area.has(x, y) {
		return mergeButton{}, false
	}
	for _, b := range a.mergeButtons(c, v, f) {
		if b.has(x, y) && (!b.small || f.panes[resultPane].has(x, y)) {
			return b, true
		}
	}
	return mergeButton{}, false
}

func (a *app) drawMergeButton(b mergeButton) {
	over := a.overTool(b.box)
	ink := a.fg
	switch {
	case b.kind != plainAction:
		ink = a.actionFace(b.box, inlineRadius, b.kind, over, false)
	case b.label == "":
		a.toolIcon(b.box, b.icon, over, false)
		return
	default:
		if !over {
			a.fillBox(b.box, a.toolRest())
		}
		a.toolFace(b.box, over, false)
	}
	mid := b.y + b.h/2
	if b.label == "" {
		a.icon(b.icon, b.x+b.w/2, mid, ink)
		return
	}
	tint := ink
	if b.kind == plainAction {
		switch b.action {
		case useCurrent:
			tint = a.mergeInk(mergeCurrent)
		case useIncoming:
			tint = a.mergeInk(mergeIncoming)
		case useBoth, saveMerge, undoMerge:
			tint = a.dim
		}
	}
	a.icon(b.icon, b.x+7+6, mid, tint)
	a.note(b.x+7+mergeButtonIcon, mid+4, b.label, ink)
}

func (p *painter) mergeInk(t mergeTint) ink {
	switch t {
	case mergeCurrent:
		return p.gitNew
	case mergeIncoming:
		return p.incoming
	case mergeEdited:
		return p.gitChanged
	}
	return p.dim
}

func (a *app) drawMergeEditor(c *mergeEditor) {
	v, f := a.mergeView(c)
	a.full()
	a.fillBox(f.area, a.bg)
	active := -1
	if len(v.regions) > 0 {
		active = activeBlock(v.blocks(), c.field.at)
	}
	for side := 0; side < 2; side++ {
		a.drawMergeVersion(c, v, f, side, active)
	}
	a.drawMergeResult(c, v, f, active)
	a.full()

	names, _ := c.sideNames()
	for side, head := range f.heads {
		heading := a.beginPanelHeader(head)
		mid := heading.mid
		tint := a.mergeInk(mergeCurrent + mergeTint(side))
		if side == v.gone {
			tint = a.red
		}
		a.icon(iconDot, head.x+revisionInset+4, mid, tint)
		room := head.w - revisionInset - 26
		if active >= 0 {
			_, uses := c.sideNames()
			w := a.mergeButtonWidth(uses[side])
			if head.w < w+90 {
				w = 24
			}
			room -= w + 6
		}
		a.note(head.x+revisionInset+15, mid+4, a.fitName(&a.small, names[side], room), a.fg)
		heading.finish()
	}
	a.rightLine(f.heads[1].x, f.area.y, f.bar.y-f.area.y, a.border)
	resultHeader := a.beginPanelHeader(f.bar)
	a.topLine(f.bar.x, f.bar.y, f.bar.w, a.border)
	a.full() // Buttons span both source headings and the result pane.
	buttons := a.mergeButtons(c, v, f)
	end := f.bar.x + f.bar.w
	for _, b := range buttons {
		if b.small {
			a.clip = f.panes[resultPane]
		} else if b.y > f.bar.y {
			end = min(end, b.x)
		}
		a.drawMergeButton(b)
		a.full()
	}
	mid := resultHeader.mid
	x := f.bar.x + revisionInset
	a.icon(iconMerge, x+5, mid, a.dim)
	x = a.note(x+18, mid+4, "Result", a.fg) + 12
	label, tint := "", a.dim
	switch {
	case c.problem != "":
		label, tint = c.problem, a.red
	case active >= 0:
		label = strconv.Itoa(active+1) + " of " + plural(len(v.regions), "conflict")
	case v.unresolved:
		label, tint = "Leftover conflict markers", a.red
	case v.gone >= 0:
		label, tint = "Keep or delete this file", a.gitChanged
	case c.record.Conflict.Stage == "merge":
		label, tint = "No conflicts left", a.gitNew
	}
	if end-8 > x+20 {
		a.note(x, mid+4, a.fitName(&a.small, label, end-8-x), tint)
	}
	resultHeader.finish()
	if a.drag == "mergeSplit" || a.overTool(a.mergeHandle(f)) {
		a.highlightPanelHandle(f.bar)
	}
	for _, result := range []bool{false, true} {
		s, mode := a.mergeList(c, v, f, result), "mergeTopScroll"
		if result {
			mode = "mergeScroll"
		}
		a.drawScrollbar(s, a.w, a.drag == mode || a.overTool(a.mergeTrack(s)))
	}
	a.full()
}

func (a *app) mergeTrack(s scrollList) box {
	if s.limit() == 0 {
		return box{}
	}
	return box{a.w - scrollW, s.top(), scrollW, s.height}
}

// The top edge of the bar resizes the two halves, and so does the rest of it.
func (a *app) mergeHandle(f mergeFrame) box {
	return box{f.bar.x + splitGrab + 1, f.bar.y - splitGrab, f.bar.w - splitGrab - 1, 2*splitGrab + 1}
}

func (v *mergeView) blocks() []mergeBlock {
	list := make([]mergeBlock, len(v.regions))
	for i, r := range v.regions {
		list[i] = r.mergeBlock
	}
	return list
}

func (a *app) drawMergeVersion(c *mergeEditor, v *mergeView, f mergeFrame, side, active int) {
	pane := f.panes[side]
	s := a.mergeList(c, v, f, false)
	a.shiftY = s.shift(a.scale)
	defer func() { a.shiftY = scrollShift{} }()
	a.clip = pane
	tint := a.mergeInk(mergeCurrent + mergeTint(side))
	if side == v.gone {
		tint = a.red
	}
	origin, changes := s.origin(), v.changes[side]
	text := mergeLineDrawer{app: a, c: c, v: v, side: side, pane: pane, x0: pane.x + f.gutter[side], last: -2}
	first, _ := v.lineAt(false, s.index(s.top()-1))
	region := sort.Search(len(v.regions), func(i int) bool { return v.regions[i].rows[1] > first })
	for i := first; i < len(v.rows); i++ {
		y := origin + v.screenRow(false, i)*s.stride
		if y > pane.y+pane.h {
			break
		}
		height := (v.screenRow(false, i+1) - v.screenRow(false, i)) * s.stride
		line := v.rows[i][side]
		for region < len(v.regions) && v.regions[region].rows[1] <= i {
			region++
		}
		inside := region < len(v.regions) && i >= v.regions[region].rows[0]
		switch {
		case line < 0:
			a.fill(pane.x, y, pane.w, height, a.fg.opacity(9))
		case changes.lines[line]:
			a.fill(pane.x, y, pane.w, height, tint.opacity(30))
		}
		if inside {
			r := v.regions[region]
			strong := tint.opacity(110)
			if region == active {
				strong = tint
				if i == r.rows[0] {
					a.topLine(pane.x, y, pane.w, tint.opacity(150))
				}
				if i == r.rows[1]-1 {
					a.bottomLine(pane.x, y+height, pane.w, tint.opacity(150))
				}
			}
			a.fill(pane.x, y, 3, height, strong)
		}
		if line < 0 {
			continue
		}
		if changes.cuts[line] {
			a.fill(text.x0-12, y-1, 10, 2, a.red)
		}
		number := a.muted
		if changes.lines[line] {
			number = tint
		}
		text.draw(line, y, number, changes.words[line], tint, 0)
	}
}

func (a *app) drawMergeResult(c *mergeEditor, v *mergeView, f mergeFrame, active int) {
	pane := f.panes[resultPane]
	s := a.mergeList(c, v, f, true)
	a.shiftY = s.shift(a.scale)
	defer func() { a.shiftY = scrollShift{} }()
	a.clip = pane
	origin := s.origin()
	text := mergeLineDrawer{app: a, c: c, v: v, side: resultPane, pane: pane, x0: pane.x + f.gutter[resultPane], last: -2}
	caret, _ := c.caretRow(v)
	first, _ := v.lineAt(true, s.index(s.top()-1))
	region := sort.Search(len(v.regions), func(i int) bool { return v.regions[i].toLine > first })
	for i := first; i < v.panes[resultPane].lines(); i++ {
		y := origin + v.screenRow(true, i)*s.stride
		if y > pane.y+pane.h {
			break
		}
		height := (v.screenRow(true, i+1) - v.screenRow(true, i)) * s.stride
		for region < len(v.regions) && v.regions[region].toLine <= i {
			region++
		}
		inside := region < len(v.regions) && i >= v.regions[region].line
		t := v.tints[i]
		tint, plain := a.mergeInk(t), ink(0)
		var words []textSpan
		if t == mergeCurrent || t == mergeIncoming {
			words = v.changes[t-mergeCurrent].words[v.source[i]]
		}
		if inside {
			r := v.regions[region]
			fill := tint.opacity(30)
			bar := tint
			switch {
			case t == mergeBase:
				fill, plain = a.fg.opacity(12), a.muted
			case i == r.line:
				bar = a.mergeInk(mergeCurrent)
				fill, plain = bar.opacity(58), a.dim
			case i == r.endLine:
				bar = a.mergeInk(mergeIncoming)
				fill, plain = bar.opacity(58), a.dim
			case t == mergeMarker:
				fill, plain = a.fg.opacity(22), a.dim
			}
			a.fill(pane.x, y, pane.w, height, fill)
			if region != active {
				bar = bar.opacity(110)
			}
			a.fill(pane.x, y, 3, height, bar)
		} else if t != mergeSame {
			a.fill(pane.x, y, pane.w, height, tint.opacity(13))
			a.fill(pane.x, y, 2, height, tint)
		}
		number := a.muted
		if i == caret {
			number = a.fg
		} else if t != mergeSame && plain == 0 {
			number = tint
		}
		text.draw(i, y, number, words, tint, plain)
	}
	a.drawMergeCaret(c, v, f, origin)
}

func (a *app) drawMergeCaret(c *mergeEditor, v *mergeView, f mergeFrame, origin int) {
	if a.focus != "code" || !a.caretFocused() {
		return
	}
	line, sub := c.caretRow(v)
	p := v.fragments(resultPane, line)[sub]
	col := mergeCells(c.field.text[p.lo:max(p.lo, c.field.at)], v.key.tab)
	col = hebrewLayout([]byte(c.field.text[p.lo:p.hi]), v.key.tab).edge(col)
	pane := f.panes[resultPane]
	x0 := pane.x + f.gutter[resultPane]
	a.clip = box{x0 - 2, pane.y, pane.x + pane.w - x0 + 2, pane.h}
	y := origin + (v.screenRow(true, line)+sub)*a.lh
	a.caretLine(x0+(p.pad+col)*a.cw-c.col.pixels(a.cw), y, a.lh)
	a.clip = pane
}

// Draw consecutive lines of one pane, carrying the syntax from line to line.
type mergeLineDrawer struct {
	*app
	c     *mergeEditor
	v     *mergeView
	side  int
	pane  box
	x0    int
	last  int
	state syntax
}

// Longer lines are colored a row at a time, not from their start.
const mergeSyntaxLine = 4096

func (t *mergeLineDrawer) draw(line, y int, number ink, words []textSpan, tint, plain ink) {
	a, m := t.app, &t.v.panes[t.side]
	tab := t.v.key.tab
	baseline := y + a.codeBaseline(a.Font)
	if a.prefs.LineNumbers {
		a.lineNumberAt(t.x0, line, baseline, number, false)
	}
	if line != t.last+1 {
		t.state = m.doc.syntaxAt(t.v.kind, line, a.palette)
	}
	t.last = line
	lo, hi := m.line(line)
	start, next := t.state, t.state
	left := t.x0 - t.c.col.pixels(a.cw)
	parts := t.v.fragments(t.side, line)
	clip := t.pane
	defer func() {
		a.clip = clip
		t.state = next
	}()
	for i, p := range parts {
		top := y + i*a.lh
		last := i == len(parts)-1
		if top >= t.pane.y+t.pane.h {
			// Off screen, but the lines after it are too.
			break
		}
		if top+a.lh < t.pane.y && !last {
			continue
		}
		a.clip = box{t.x0, clip.y, max(0, clip.x+clip.w-t.x0), clip.h}
		x := left + p.pad*a.cw
		row := []byte(m.text[p.lo:p.hi])
		rtl := hebrewLayout(row, tab)
		mark := func(from, to int, draw func(x, w int)) {
			from, to = max(from, p.lo), min(to, p.hi)
			if from >= to {
				return
			}
			span := selectionSpan{left: mergeCells(m.text[p.lo:from], tab)}
			span.right = span.left + mergeCells(m.text[from:to], tab)
			rtl.spans(span, func(s selectionSpan) { draw(x+s.left*a.cw, (s.right-s.left)*a.cw) })
		}
		for _, w := range words {
			mark(lo+w.from, lo+w.to, func(x, w int) {
				a.drawInlineChange(x, top, w, tint)
			})
		}
		if t.side == resultPane {
			f := &t.c.field
			from, to := min(f.at, f.anchor), max(f.at, f.anchor)
			mark(from, to, func(x, w int) { a.fill(x, top, w, a.lh, a.selection) })
			if last && from <= hi && to > hi {
				a.fill(x+mergeCells(m.text[p.lo:p.hi], tab)*a.cw, top, max(4, a.cw/2), a.lh, a.selection)
			}
		}
		switch {
		case plain != 0:
			a.plainCodeText(row, x, t.x0, top-y+baseline, tab, plain)
		case hi-lo > mergeSyntaxLine || rtl != nil:
			s := a.codeText(row, x, t.x0, top-y+baseline, tab, start, i == 0)
			if len(parts) == 1 {
				next = s
			}
		default:
			// Color from the start of the line, which lies to the left of a
			// continuation, and show only this row.
			shown := x + mergeCells(m.text[p.lo:p.hi], tab)*a.cw
			a.clip.w = clamp(shown-a.clip.x, 0, a.clip.w)
			a.clip.x, a.clip.w = max(a.clip.x, x), a.clip.w-max(0, x-a.clip.x)
			behind := mergeCells(m.text[lo:p.lo], tab) * a.cw
			s := a.codeText([]byte(m.text[lo:hi]), x-behind, max(t.x0, x), top-y+baseline, tab, start, true)
			if last {
				next = s
			}
		}
	}
}

func (a *app) plainCodeText(b []byte, x, x0, baseline, tab int, color ink) {
	for len(b) > 0 && x < a.clip.x+a.clip.w {
		n, cells, _ := displayUnit(b)
		if b[0] == '\t' {
			cells = tab
		} else if b[0] > ' ' && x+cells*a.cw > x0 {
			r := []rune(string(b[:n]))[0]
			a.char(&a.code, r, x, baseline, color)
		}
		x += cells * a.cw
		b = b[n:]
	}
}
