package main

import (
	"strings"
	"time"
)

// The parts of an open commit to copy. All but the date have a button.
type inspectField int

const (
	noField inspectField = iota
	subjectField
	bodyField
	authorField
	dateField
)

const (
	fieldCopyWidth  = 22
	fieldCopyHeight = 18
)

// Select text in the message, author and date of the open commit. Like the tooltips, this
// copies on release, and a double click copies a word at once.
type messageSelection struct {
	cursor                 // byte offsets in selectable
	field     inspectField // whose button shows the checkmark
	copied    time.Time    // until when it shows
	wordUntil time.Time    // how long a copied word stays highlighted
}

const messageDrag = "messageSelect"

// The top of a message line. Lines meet without a gap, so a selection
// across them is one shape.
func (v *commitInspector) messageTop(i int) int { return v.messageLine(i) - 14 }

func (a *app) messageFace(v *commitInspector, i int) *face {
	if i < v.subjectLines {
		return &a.ui
	}
	return &a.small
}

// The field in a row of the list, wherever the pointer is across it.
func (a *app) inspectFieldAt(x, y int) inspectField {
	v := a.inspection()
	if a.overMessage(x, y) {
		if y-a.sidebarList().origin() < v.messageTop(v.subjectLines) {
			return subjectField
		}
		return bodyField
	}
	if !a.overByline(x, y) {
		return noField
	}
	if x >= a.bylineLayout(v, a.sidebarList()).dateX {
		return dateField
	}
	return authorField
}

func (a *app) overByline(x, y int) bool {
	v := a.inspection()
	if v == nil || v.loading != nil || v.identity == nil && v.when == 0 || a.sidebarResults() != nil || x < 0 || x >= a.Width-splitGrab {
		return false
	}
	s := a.sidebarList()
	top := s.origin() + v.messageRows*s.stride
	return y >= max(top, s.top()) && y < min(top+s.stride, s.top()+s.height) && !a.sidebarTrack(s).has(x, y)
}

func (v *commitInspector) fieldText(f inspectField) string {
	if v.identity == nil {
		return "" // a comparison only has a title
	}
	subject, body, _ := strings.Cut(v.message, "\n")
	switch f {
	case subjectField:
		return strings.TrimSpace(subject)
	case bodyField:
		return strings.TrimSpace(body)
	case authorField:
		return authorCopy(v.identity.name, v.identity.email)
	}
	return ""
}

// A button follows the text of its field. When a long message ends below
// the list, it follows the last line in view.
func (a *app) fieldButton(v *commitInspector, s scrollList, f inspectField) box {
	first, end := 0, v.subjectLines
	switch f {
	case noField, dateField:
		return box{}
	case authorField:
		x := a.bylineLayout(v, s).buttonX
		return box{x, s.origin() + v.messageRows*s.stride + (s.stride-fieldCopyHeight)/2, fieldCopyWidth, fieldCopyHeight}
	case bodyField:
		first, end = v.subjectLines, len(v.lines)
	}
	i := end - 1
	for i > first && (v.lines[i] == "" || s.origin()+v.messageTop(i+1) > s.top()+s.height) {
		i--
	}
	if i < first {
		return box{}
	}
	top, bottom := v.messageTop(i), v.messageTop(i+1)
	return box{12 + a.width(a.messageFace(v, i), v.lines[i]) + 2, s.origin() + (top+bottom-fieldCopyHeight)/2, fieldCopyWidth, fieldCopyHeight}
}

// The button under the pointer. It shows while its field is hovered.
func (a *app) fieldButtonAt(x, y int) inspectField {
	f := a.inspectFieldAt(x, y)
	if f == noField {
		return noField
	}
	v := a.inspection()
	if v.fieldText(f) == "" || !a.fieldButton(v, a.sidebarList(), f).has(x, y) {
		return noField
	}
	return f
}

func (a *app) copyField(v *commitInspector, f inspectField) {
	m := &v.picked
	m.cursor, m.wordUntil = cursor{}, time.Time{}
	if !copyText(v.fieldText(f)) {
		a.message("Could not copy the text")
		return
	}
	m.copiedAt(f, false, time.Now())
	a.paint = true
}

func (a *app) drawFieldButtons(v *commitInspector, s scrollList) {
	m, hovered := &v.picked, noField
	if a.sidebarHover() {
		hovered = a.inspectFieldAt(a.mx, a.my)
	}
	for f := subjectField; f <= authorField; f++ {
		copied := m.field == f && !m.copied.IsZero()
		if !copied && (hovered != f || v.fieldText(f) == "") {
			continue
		}
		b := a.fieldButton(v, s, f)
		over := hovered == f && b.has(a.mx, a.my)
		icon, color := iconDuplicate, a.toolInk(over, false)
		if copied {
			icon, color = iconCheck, a.green
		}
		if over {
			a.inlineFace(b)
		}
		a.icon(icon, b.x+b.w/2, b.y+b.h/2, color)
	}
}

func (a *app) overMessage(x, y int) bool {
	v := a.inspection()
	if v == nil || v.loading != nil || len(v.lines) == 0 || a.sidebarResults() != nil || x < 0 || x >= a.Width-splitGrab {
		return false
	}
	s := a.sidebarList()
	if y < s.top() || y >= s.top()+s.height || a.sidebarTrack(s).has(x, y) {
		return false
	}
	y -= s.origin()
	return y >= v.messageTop(0) && y < v.messageTop(len(v.lines))
}

// The nearest line and position to a point, which can be outside the list
// while dragging.
func (a *app) messageHit(v *commitInspector, x, y int) (line, at int) {
	s := a.sidebarList()
	y = clamp(y, s.top(), s.top()+s.height-1) - s.origin()
	for line < len(v.lines)-1 && y >= v.messageTop(line+1) {
		line++
	}
	return line, v.starts[line] + a.labelHit(a.messageFace(v, line), v.lines[line], x-12)
}

// The position in a label nearest to x, measured from its start.
func (a *app) labelHit(face *face, text string, x int) (at int) {
	for left := x * 64; at < len(text); {
		n, w := a.labelUnit(face, text[at:])
		if left < w/2 {
			break
		}
		left -= w
		at += n
	}
	return at
}

// One text for the whole selection, as in the tooltip, so a drag can run from
// the message through the author to the date.
func (v *commitInspector) selectable() string {
	text := v.message + "\n" + v.byline
	if v.when != 0 {
		text += " " + localDateTime(v.when)
	}
	return text
}

func (v *commitInspector) bylineStarts() (name, date int) {
	name = len(v.message) + 1
	return name, name + len(v.byline) + 1
}

// A label can be shortened in the middle. Positions refer to the whole
// text, so selecting across the ellipsis copies what it hides.
func (a *app) fittedHit(label, text string, x int) int {
	at := a.labelHit(&a.small, label, x)
	if label != text && at > strings.Index(label, "…") {
		at += len(text) - len(label)
	}
	return at
}

// The position nearest to a point, and the field it is in.
func (a *app) selectionHit(v *commitInspector, x, y int) (inspectField, int) {
	s := a.sidebarList()
	if len(v.lines) > 0 && clamp(y, s.top(), s.top()+s.height-1) < s.origin()+v.messageRows*s.stride {
		line, at := a.messageHit(v, x, y)
		return v.lineField(line), at
	}
	l := a.bylineLayout(v, s)
	name, date := v.bylineStarts()
	if l.stamp != "" && (l.name == "" || x >= l.dateX) {
		return dateField, date + a.fittedHit(l.stamp, localDateTime(v.when), x-l.stampX)
	}
	return authorField, name + a.fittedHit(l.name, v.byline, x-l.x)
}

// The other way around: where a position in the whole text is in the label.
// Anything hidden is at the start or end of the ellipsis.
func fittedOffset(label, text string, at int, end bool) int {
	if label == text {
		return at
	}
	first := max(0, strings.Index(label, "…"))
	last := min(len(label), first+len("…"))
	switch {
	case at <= first:
		return at
	case at >= len(text)-(len(label)-last):
		return len(label) - (len(text) - at)
	case end:
		return last
	}
	return first
}

// Losing the window's focus ends a drag without a release.
func (a *app) showsSelection(m *messageSelection) bool {
	return !m.empty() && (a.drag == messageDrag || !m.wordUntil.IsZero())
}

func (a *app) pressMessage(v *commitInspector, e event) {
	a.focus = "tree"
	f, at := a.selectionHit(v, e.x, e.y)
	m := &v.picked
	m.cursor, m.wordUntil = point(at), time.Time{}
	if e.clicks == 2 {
		m.cursor = wordAt(&input{text: v.selectable()}, at)
		a.copyMessage(v, f, true)
		return
	}
	a.drag = messageDrag
}

func (a *app) extendMessage() {
	if v := a.inspection(); v != nil {
		_, v.picked.Head = a.selectionHit(v, a.mx, a.my)
		a.paint = true
	}
}

// Keep the pointer until release, even outside the sidebar.
func (a *app) messageMouse(e event) bool {
	if a.drag != messageDrag {
		return false
	}
	v := a.inspection()
	if v == nil {
		a.drag = ""
		return false
	}
	switch e.kind {
	case evMouse:
		a.mx, a.my = e.x, e.y
		a.extendMessage()
	case evWheel:
		// Wheel coordinates can be stale during pointer capture.
		e.x, e.y = 0, a.sidebarList().top()
		a.scroll(e)
	case evUp:
		if e.button != 1 {
			return true
		}
		a.mx, a.my = e.x, e.y
		a.extendMessage()
		a.drag, a.selectionFrame = "", time.Time{}
		f, _ := a.selectionHit(v, e.x, e.y)
		if _, date := v.bylineStarts(); f == authorField && v.picked.lo() >= date {
			f = dateField // dragged from the date back past its start
		}
		a.copyMessage(v, f, false)
	}
	return true
}

func (v *commitInspector) lineField(line int) inspectField {
	if line < v.subjectLines {
		return subjectField
	}
	return bodyField
}

func (a *app) copyMessage(v *commitInspector, f inspectField, word bool) {
	m := &v.picked
	if m.empty() {
		return
	}
	if !copyText(v.selectable()[m.lo():m.hi()]) {
		m.cursor = cursor{}
		a.message("Could not copy the text")
		return
	}
	m.copiedAt(f, word, time.Now())
	a.paint = true
}

func (m *messageSelection) copiedAt(f inspectField, word bool, now time.Time) {
	m.field, m.copied = f, now.Add(time.Second)
	if word {
		m.wordUntil = now.Add(200 * time.Millisecond)
	} else {
		m.cursor = cursor{}
	}
}

func (a *app) tickMessage(m *messageSelection, now time.Time) {
	if !m.wordUntil.IsZero() && !now.Before(m.wordUntil) {
		m.cursor, m.wordUntil = cursor{}, time.Time{}
		a.paint = true
	}
	if !m.copied.IsZero() && !now.Before(m.copied) {
		m.copied = time.Time{}
		a.paint = true
	}
}

// Draw behind the text of one line, whose top is at y.
func (a *app) drawMessageSelection(v *commitInspector, i, y int) {
	m := &v.picked
	height := v.messageTop(i+1) - v.messageTop(i)
	if !a.showsSelection(m) {
		return
	}
	text, start := v.lines[i], v.starts[i]
	from, to := clamp(m.lo()-start, 0, len(text)), clamp(m.hi()-start, 0, len(text))
	if from < to {
		face := a.messageFace(v, i)
		left, right := a.width(face, text[:from]), a.width(face, text[:to])
		a.fill(12+left, y, right-left, height, a.selection)
	}
}
