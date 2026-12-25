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
	if v.picked.Head != len(message) {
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
