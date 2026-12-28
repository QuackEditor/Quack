package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestExtensionAnnotations(t *testing.T) {
	a := manifestApp(t, strings.Replace(testExtension, `"api":1`, `"api":5`, 1))
	c := connectExtension(a)
	d := a.doc()
	const method = "ui.setAnnotations"
	line := map[string]any{"line": 1, "color": "green", "label": "3 hits"}
	span := func(start, end extbridge.Position) map[string]any {
		return map[string]any{"range": extbridge.Range{Start: start, End: end}, "color": "red", "label": "Check"}
	}
	at := func(line, col int) extbridge.Position { return extbridge.Position{Line: line, Character: col} }
	batch := map[string]any{"path": "a.txt", "revision": a.extensionRevision(d), "marks": []any{line, span(at(0, 1), at(1, 6))}}
	if r := askQuack(t, a, c, method, batch); r.Error == nil || r.Error.Code != extbridge.PermissionDenied {
		t.Fatal("unapproved", r.Error)
	}
	a.allowTestExtension()
	a.keepPreview()
	a.open("b.txt")
	if r := askQuack(t, a, c, method, batch); r.Error != nil {
		t.Fatal(r.Error)
	}
	if a.doc() == d || len(d.annotations) != 1 || len(a.doc().annotations) != 0 {
		t.Fatal("changed the active tab")
	}
	marks := d.annotations[0].marks
	if len(marks) != 3 || marks[0].line != 0 || marks[0].span != (cursor{1, len("one\ntwo 🦆")}) || marks[1].label != "3 hits" || marks[2].label != "" {
		t.Fatalf("unordered marks or wrong UTF-16 offsets: %#v", marks)
	}
	for _, mark := range []any{span(at(1, 4), at(1, 5)), span(at(1, 0), at(1, 0)), span(at(2, 0), at(0, 0)),
		map[string]any{"color": "red", "line": 3}, map[string]any{"color": "pink", "line": 1}, map[string]any{"line": 0, "color": "blue", "label": "bad\nlabel"}} {
		batch["marks"] = []any{mark}
		if r := askQuack(t, a, c, method, batch); r.Error == nil || r.Error.Code != extbridge.InvalidArgument || !slices.Equal(d.annotations[0].marks, marks) {
			t.Fatal("invalid batch replaced good one", mark, r.Error)
		}
	}
	batch["marks"] = slices.Repeat([]any{line}, 33)
	if r := askQuack(t, a, c, method, batch); r.Error == nil || r.Error.Code != extbridge.TooLarge {
		t.Fatal("unbounded row", r.Error)
	}
	d.annotations = append(d.annotations, &annotationLayer{owner: "another"})
	if r := askQuack(t, a, c, method, nil); r.Error != nil || len(d.annotations) != 1 || d.annotations[0].owner != "another" {
		t.Fatal("clear affected another extension", r.Error)
	}
	batch["marks"] = []any{line}
	sendQuack(c, method, batch)
	c.take()(a)
	d.typeText("!", true)
	if r := quackReply(t, a, c); r.Error == nil || r.Error.Code != extbridge.StaleDocument || len(d.annotations) != 0 {
		t.Fatal("late annotations after typing", r.Error)
	}
	d.history(false)
	if r := askQuack(t, a, c, method, batch); r.Error == nil || r.Error.Code != extbridge.StaleDocument {
		t.Fatal("accepted after undo", r.Error)
	}
	batch["revision"] = a.extensionRevision(d)
	if r := askQuack(t, a, c, method, batch); r.Error != nil {
		t.Fatal(r.Error)
	}
	a.stopExtensions()
	if len(d.annotations) != 0 {
		t.Fatal("stale marks after host shutdown")
	}
}

func TestExtensionAnnotationsFirstFile(t *testing.T) {
	a := extensionApp(t)
	a.removeTab(0, true)
	c := connectExtension(a)
	a.pollExtensions(time.Now())
	a.open("b.txt")
	a.pollExtensions(time.Now())
	select {
	case m := <-c.out:
		if m.Method != "activate" || string(m.Data) != `{"path":"b.txt"}` {
			t.Fatal(m)
		}
	default:
		t.Fatal("no activation after starting a command without a tab")
	}
}

func TestExtensionAnnotationsWrap(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.palette = &palette{}
	a.full()
	segment := wrapSegment{wrapSource: wrapSource{t: tiny("abcdEFGH"), valid: true}, from: 4, to: 8, end: 8, size: 4, indent: 2}
	layer := &annotationLayer{marks: []annotationMark{{span: cursor{2, 6}, color: "blue", label: "note"}, {line: 1, color: "green"}}}
	label := a.drawAnnotations([]*annotationLayer{layer}, segment, 100, 500, 120, 40, nil)
	if label == nil || label.label != "note" || len(a.list) != 1 || a.list[0].x != 120 || a.list[0].w != 20 {
		t.Fatal("continuation tint", a.list)
	}
	segment.from, segment.to, segment.indent = 0, 4, 0
	layer.marks = append([]annotationMark{{span: cursor{5, 7}, color: "red"}}, layer.marks...)
	a.drawAnnotations([]*annotationLayer{layer}, segment, 100, 500, 100, 15, nil)
	if len(a.list) != 2 || a.list[1].x != 120 || a.list[1].w != 20 {
		t.Fatal("extra cell on a soft break", a.list)
	}
}
