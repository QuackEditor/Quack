package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSelectCommitMessage(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40)}
	a := historyHintApp(c, 1)
	a.files = a.small
	const message = "Fix scrolling in long commit messages here\n\nBody text"
	v := &commitInspector{commitDetails: commitDetails{id: c.id, message: message, paths: []string{"a.go"}}, selected: -1}
	a.history.inspect = v
	a.Width = 200
	s := a.sidebarList()
	if v.subjectLines < 2 || len(v.starts) != len(v.lines) {
		t.Fatal("expected a wrapped subject", v.lines)
	}
	for i, line := range v.lines {
		if !strings.HasPrefix(message[v.starts[i]:], line) {
			t.Fatalf("line %d %q starts at %q", i, line, message[v.starts[i]:])
		}
	}
	at := func(line, n int) (int, int) {
		return 12 + a.width(a.messageFace(v, line), v.lines[line][:n]) + 1, s.origin() + v.messageLine(line) - 4
	}
	mouse := func(kind int, line, n, clicks int) {
		x, y := at(line, n)
		a.mouse(event{kind: kind, button: 1, clicks: clicks, x: x, y: y})
	}
	last := len(v.lines) - 1

	// Drag backward and across a soft wrap and a blank line.
	mouse(evDown, last, 4, 1)
	if a.drag != messageDrag || a.focus != "tree" {
		t.Fatal("no drag", a.drag, a.focus)
	}
	mouse(evMouse, 0, 4, 0)
	if got := message[v.picked.lo():v.picked.hi()]; got != "scrolling in long commit messages here\n\nBody" {
		t.Fatalf("selected %q", got)
	}
	// Past the edges it stops at the ends of the visible text.
	a.mouse(event{kind: evMouse, x: a.w - 1, y: a.h - 1})
	if v.picked.Head != len(v.selectable()) {
		t.Fatal("drag outside the sidebar", v.picked.Head)
	}
	mouse(evUp, last, 4, 1)
	if a.drag != "" {
		t.Fatal("release did not end the drag")
	}

	now := time.Now()
	v.picked.cursor = cursor{0, 3}
	v.picked.copiedAt(subjectField, true, now)
	a.tickInspector(v, now.Add(200*time.Millisecond))
	if !v.picked.empty() || v.picked.copied.IsZero() {
		t.Fatal("the word should clear before the checkmark")
	}
	a.tickInspector(v, now.Add(time.Second))
	if !v.picked.copied.IsZero() {
		t.Fatal("checkmark stayed")
	}

	// The files below still open, and the message isn't one of them.
	x, y := at(0, 2)
	if !a.overMessage(x, y) || a.overMessage(x, s.origin()+v.fileRow(0)*s.stride+4) || a.overMessage(x, s.header+4) {
		t.Fatal("wrong message area")
	}
	// Each field has a button after its text, which only shows on hover.
	v.identity = &avatarAuthor{"Test", "test@example.com"}
	v.byline = "Test"
	for _, tc := range []struct {
		field inspectField
		want  string
	}{{subjectField, "Fix scrolling in long commit messages here"}, {bodyField, "Body text"}, {authorField, "Test <test@example.com>"}} {
		b := a.fieldButton(v, s, tc.field)
		if v.fieldText(tc.field) != tc.want || b.w == 0 || a.fieldButtonAt(b.x+b.w/2, b.y+b.h/2) != tc.field {
			t.Fatal("wrong button", tc, b, v.fieldText(tc.field))
		}
		drawn := func() bool {
			a.list = nil
			a.drawInspector(v, s)
			return slices.ContainsFunc(a.list, func(q quad) bool { return int(q.u) == a.icons[iconDuplicate].x })
		}
		a.mx, a.my = b.x+b.w/2, b.y+b.h/2
		if !drawn() {
			t.Fatal("no button on hover", tc.field)
		}
		a.mx, a.my = -1, -1
		if drawn() {
			t.Fatal("button without the pointer", tc.field)
		}
	}
	if v.message = "Only a subject"; v.fieldText(bodyField) != "" {
		t.Fatal("body without text")
	}
	v.message = message
	mouse(evDown, 0, 2, 1)
	a.history.inspect = nil
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.drag != "" {
		t.Fatal("drag outlived the commit")
	}
}

func TestInspectorShowsFullHash(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40)}
	a := historyHintApp(c, 1)
	v := &commitInspector{commitDetails: commitDetails{id: c.id}}
	a.Width = 600
	if got := a.commitHashLabel(v); got != c.id {
		t.Fatal("wide sidebar", got)
	}
	a.Width = 122 + 10*a.width(&a.small, "a")
	if got := a.commitHashLabel(v); !strings.HasPrefix(got, c.id[:7]) || !strings.HasSuffix(got, "…") {
		t.Fatal("narrow sidebar", got)
	}
	a.Width = 122 + 7*a.width(&a.small, "a")
	if got := a.commitHashLabel(v); got != c.id[:7] {
		t.Fatal("room for the short hash only", got)
	}
}

func TestSelectCommitDate(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), when: time.Date(2026, time.August, 12, 14, 23, 12, 0, time.Local).Unix()}
	a := historyHintApp(c, 1)
	a.files = a.small
	date := localDateTime(c.when)
	v := &commitInspector{commitDetails: commitDetails{id: c.id, message: "Subject", byline: "Test", when: c.when,
		identity: &avatarAuthor{"Test", "test@example.com"}}, selected: -1}
	a.history.inspect = v
	drawn := func(id symbol, color ink) bool {
		a.list = nil
		a.drawInspector(v, a.sidebarList())
		return slices.ContainsFunc(a.list, func(q quad) bool { return int(q.u) == a.icons[id].x && q.color == color })
	}
	for _, width := range []int{400, 180} {
		a.Width, a.mx, a.my = width, -1, -1
		s := a.sidebarList()
		l := a.bylineLayout(v, s)
		y := s.origin() + v.messageRows*s.stride + s.stride/2
		if (l.stamp == date) != (width == 400) {
			t.Fatal("unexpected date", width, l.stamp)
		}
		// Only the author's side of the row shows the author's button.
		a.mx, a.my = l.stampX+20, y
		if a.inspectFieldAt(a.mx, y) != dateField || drawn(iconDuplicate, a.dim) || drawn(iconDuplicate, a.fg) {
			t.Fatal("the date shows the author's button", width)
		}
		a.mx = 14
		if b := a.fieldButton(v, s, authorField); !drawn(iconDuplicate, a.dim) || a.fieldButtonAt(b.x+2, y) != authorField || a.fieldButtonAt(b.x+b.w-1, y) != authorField {
			t.Fatal("cannot reach the author's button", width, b)
		}
		a.mx = -1
		end := l.stampX + a.width(&a.small, l.stamp)
		a.mouse(event{kind: evDown, button: 1, clicks: 1, x: l.stampX, y: y})
		a.mouse(event{kind: evMouse, x: end, y: a.h - 1})
		if got := v.selectable()[v.picked.lo():v.picked.hi()]; got != date || a.drag != messageDrag {
			t.Fatalf("width %d selected %q", width, got)
		}
		// On into the author, then up into the message.
		if width == 400 {
			a.mouse(event{kind: evDown, button: 1, clicks: 1, x: end, y: y})
			for _, tc := range []struct {
				x, y int
				want string
			}{{l.x, y, "Test " + date}, {l.x + a.width(&a.small, "Te") + 1, y, "st " + date}, {12, s.origin() + v.messageLine(0) - 4, "Subject\nTest " + date}} {
				a.mouse(event{kind: evUp, button: 1, x: -1, y: -1})
				a.drag = messageDrag
				v.picked.cursor = point(len(v.selectable()))
				a.mouse(event{kind: evMouse, x: tc.x, y: tc.y})
				if got := v.selectable()[v.picked.lo():v.picked.hi()]; got != tc.want {
					t.Fatalf("selected %q, want %q", got, tc.want)
				}
			}
			if f, _ := a.selectionHit(v, l.x+2, y); f != authorField {
				t.Fatal("the author's check should go to its button", f)
			}
		}
		a.drag = ""
		v.picked.copiedAt(dateField, false, time.Now())
		if drawn(iconClock, a.muted) || !drawn(iconCheck, a.green) {
			t.Fatal("the clock should turn into the check", width)
		}
		a.tickInspector(v, v.picked.copied)
		if !drawn(iconClock, a.muted) {
			t.Fatal("the clock should return", width)
		}
	}
	for _, tc := range []struct {
		at, lo, hi int
	}{{1, 1, 1}, {4, 2, 5}, {8, 5, 5}, {10, 7, 7}} {
		if lo, hi := fittedOffset("01…89", "0123456789", tc.at, false), fittedOffset("01…89", "0123456789", tc.at, true); lo != tc.lo || hi != tc.hi {
			t.Fatal("position in a shortened date", tc, lo, hi)
		}
	}
}
