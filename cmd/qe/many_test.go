package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestManyCursors(t *testing.T) {
	for _, n := range []int{1, 128, 129, 1000, 10000} {
		orig := strings.Repeat("x\r\n", n)
		d := &document{root: tiny(orig), carets: []cursor{{0, len(orig)}}}
		must(t, d.splitLines())
		if len(d.carets) != n {
			t.Fatal(n)
		}
		before := d.snapshot()
		d.typeText("!", true)
		if contents(d.root) != strings.Repeat("x!\r\n", n) {
			t.Fatal(n)
		}
		if n >= 32 && len(d.visibleCursors(0, 5)) != 1 {
			t.Fatal("culling")
		}
		d.history(false)
		if contents(d.root) != orig || !reflect.DeepEqual(before, d.snapshot()) {
			t.Fatal("undo")
		}
		d.history(true)
		if len(d.carets) != n || d.main().Head != 4*n-2 {
			t.Fatal("redo")
		}
	}
}
func TestCursorOrderPacked(t *testing.T) {
	cs := []cursor{{12345, 0}, {0, 500}, {2, 4}, point(1)}
	if !reflect.DeepEqual(cs, unpackCursors(packCursors(cs))) {
		t.Fatal(cs)
	}
}
func TestManyReplace(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny(strings.Repeat("one ", 10000))
	d.set(point(5))
	a.prompt("replace")
	a.field.set("one")
	a.replacement.set("two")
	a.find(true, true)
	if len(d.carets) != 1 || contents(d.root) != strings.Repeat("two ", 10000) {
		t.Fatal("bulk replace")
	}
	d.history(false)
	if d.main() != point(5) || contents(d.root) != strings.Repeat("one ", 10000) {
		t.Fatal("undo")
	}
}
