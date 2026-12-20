package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestNewSelectionCommands(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("call(foo, bar)")
	d.set(point(6))
	for i, want := range []cursor{{5, 8}, {5, 13}, {4, 14}} {
		press(a, "Right", alt|shift)
		if d.main() != want {
			t.Fatal(i, d.main())
		}
	}
	press(a, "Left", alt|shift)
	if d.main() != (cursor{5, 13}) {
		t.Fatal(d.main())
	}
	press(a, "Right", 0)
	press(a, "U", ctrl|shift)
	if d.main() != (cursor{5, 13}) {
		t.Fatal(d.main())
	}
	d.set(point(0))
	a.typed("(")
	press(a, "Backspace", 0)
	if contents(d.root) != "call(foo, bar)" {
		t.Fatal(contents(d.root))
	}
	d.root = tiny("")
	d.set(point(0))
	a.typed("(")
	press(a, "Backspace", 0)
	if contents(d.root) != "" {
		t.Fatal("empty pair", contents(d.root))
	}
	d.root = tiny("getUserID_test")
	d.set(point(0))
	for _, end := range []int{3, 7, 9, 10, 14} {
		press(a, "Right", ctrl|alt)
		if d.main().Head != end {
			t.Fatal(d.main(), end)
		}
	}
	press(a, "Left", ctrl|alt|shift)
	if d.main() != (cursor{14, 10}) {
		t.Fatal(d.main())
	}
	d.root = tiny(strings.Repeat("x y\n", 400))
	d.set(cursor{0, 1})
	press(a, "D", ctrl|alt)
	if len(d.carets) != 400 {
		t.Fatal(len(d.carets))
	}
	a.typed("[")
	if contents(d.root) != strings.Repeat("[x] y\n", 400) {
		t.Fatal("wrap")
	}
	press(a, "Z", ctrl)
	if len(d.carets) != 400 {
		t.Fatal("undo")
	}
}
func TestRectangleIndent(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.indent.Size = 4
	d.root = tiny("abc\nx\n123\n")
	d.set(point(0))
	a.block = boxSelection{true, 0, 1, -1, -1}
	a.rectangle(2, 3)
	if !reflect.DeepEqual(d.carets, []cursor{{1, 3}, point(5), {7, 9}}) {
		t.Fatal(d.carets)
	}
	a.typed("Z")
	if contents(d.root) != "aZ\nxZ\n1Z\n" {
		t.Fatal(contents(d.root))
	}
	d.root = tiny("     x\tX\r\n\tz")
	d.set(cursor{0, d.root.len()})
	must(t, d.convertIndent(true))
	if contents(d.root) != "\t x\tX\r\n\tz" {
		t.Fatal(contents(d.root))
	}
	must(t, d.convertIndent(false))
	if contents(d.root) != "     x\tX\r\n    z" {
		t.Fatal(contents(d.root))
	}
}

func TestCursorHistoryActions(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("a(b)c\n12345\n")
	for _, action := range []func(){
		func() { press(a, "A", ctrl) },
		func() { press(a, "L", ctrl) },
		func() { press(a, "Down", ctrl|alt) },
		func() { a.jumpBracket(false) },
		func() { a.gotoPosition(2, 2) },
		func() { a.searchFile("123", false) },
	} {
		d.set(point(1))
		action()
		if d.main() == point(1) && len(d.carets) == 1 {
			t.Fatal("action did not move")
		}
		press(a, "U", ctrl|shift)
		if len(d.carets) != 1 || d.main() != point(1) {
			t.Fatal(d.carets)
		}
	}
}
