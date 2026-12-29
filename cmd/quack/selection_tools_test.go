package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMultiClickDrag(t *testing.T) {
	a := scrollApp()
	a.h = 480
	d := a.doc()
	d.root = tiny("α_1 += beta;  two\r\nnext word\r\n\r\nlast")
	s := a.editorList()
	mouse := func(kind, clicks, col, line int) {
		a.mouse(event{kind: kind, button: 1, clicks: clicks,
			x: a.codeX() + (col+1)*a.cw - 1, y: s.origin() + line*a.lh + 2})
	}
	check := func(want string, backward bool) {
		t.Helper()
		if got, c := d.selection(), d.main(); got != want || (c.Head < c.Anchor) != backward {
			t.Fatalf("got %q at %v, want %q (backward %v)", got, c, want, backward)
		}
	}
	mouse(evDown, 2, 8, 0)
	check("beta", false)
	mouse(evMouse, 0, 10, 0)
	check("beta", false)
	mouse(evMouse, 0, 11, 0)
	check("beta;", false)
	mouse(evMouse, 0, 14, 0)
	check("beta;  two", false)
	mouse(evMouse, 0, 5, 0)
	check("+= beta", true)
	mouse(evMouse, 0, 2, 0)
	check("α_1 += beta", true)
	mouse(evMouse, 0, 7, 0)
	check("beta", false)
	mouse(evMouse, 0, 1, 1)
	check("beta;  two\r\nnext", false)
	mouse(evUp, 2, 1, 1)
	mouse(evMouse, 0, 0, 3)
	check("beta;  two\r\nnext", false)

	mouse(evDown, 3, 5, 1)
	check("next word\r\n", false)
	mouse(evMouse, 0, 20, 2)
	check("next word\r\n\r\n", false)
	mouse(evMouse, 0, 0, 3)
	check("next word\r\n\r\nlast", false)
	mouse(evMouse, 0, 2, 0)
	check("α_1 += beta;  two\r\nnext word\r\n", true)
	mouse(evMouse, 0, 0, 1)
	check("next word\r\n", false)
	mouse(evUp, 3, 0, 1)
	mouse(evDown, 1, 0, 0)
	mouse(evMouse, 0, 1, 0)
	check("_", false)
}

func TestMultiClickDragScroll(t *testing.T) {
	for _, clicks := range []int{2, 3} {
		a := scrollApp()
		d := a.doc()
		d.root = tiny(strings.Repeat("one two three\n", 100))
		s := a.editorList()
		x := a.codeX() + 5*a.cw
		a.mouse(event{kind: evDown, button: 1, clicks: clicks, x: x, y: s.origin() + 1})
		a.mouse(event{kind: evMouse, x: x, y: a.h + 100})
		now := time.Now()
		a.animateScroll(now)
		a.animateScroll(now.Add(50 * time.Millisecond))
		row := s.index(s.top() + s.height - 1)
		want := cursor{4, d.root.start(row) + 7}
		if clicks == 3 {
			want = cursor{0, d.root.start(row + 1)}
		}
		if s.offset() == 0 || d.main() != want {
			t.Fatalf("%d clicks after scrolling got %v, want %v", clicks, d.main(), want)
		}
	}
}

func TestWordDragTabs(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.indent.Size = 4
	d.root = tiny("first\n\tword\t\n\nnext")
	y := a.editorList().origin() + a.lh + 2
	a.mouse(event{kind: evDown, button: 1, clicks: 2, x: a.codeX() + 2*a.cw, y: y})
	if got := d.selection(); got != "\t" {
		t.Fatal("tab selected neighboring lines", got)
	}
	a.mouse(event{kind: evMouse, x: a.codeX() + 9*a.cw, y: y})
	if got := d.selection(); got != "\tword\t" {
		t.Fatal("trailing tab selected neighboring lines", got)
	}
}

func TestTripleClickHexDrag(t *testing.T) {
	a := binaryApp(t, strings.Repeat("\x00", 101))
	d := a.doc()
	s := a.editorList()
	x, y := a.hexGrid().hexX(2), s.origin()+1
	a.mouse(event{kind: evDown, button: 1, clicks: 3, x: x, y: y + a.lh})
	a.mouse(event{kind: evMouse, x: x, y: y + (s.count-1)*a.lh})
	if d.main() != (cursor{d.hexCols, d.root.len()}) {
		t.Fatal("partial last row", d.main())
	}
	a.mouse(event{kind: evMouse, x: x, y: y})
	if d.main() != (cursor{2 * d.hexCols, 0}) {
		t.Fatal("reverse hex row drag", d.main())
	}
}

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

func TestWrapOverlappingSelections(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		carets    []cursor
		after     string
		want      []cursor
	}{
		{"same start", "(", []cursor{{2, 0}, {5, 0}}, "(abcde)fgh", []cursor{point(6)}},
		{"empty at the start", "(", []cursor{point(0), {5, 0}}, "(abcde)fgh", []cursor{point(6)}},
		{"empty inside", "[", []cursor{point(2), {0, 5}}, "[abcde]fgh", []cursor{point(6)}},
		{"partial", "\"", []cursor{{1, 4}, {3, 6}}, "a\"bcdef\"gh", []cursor{point(7)}},
		{"chain and separate", "{", []cursor{{6, 7}, {3, 5}, {0, 2}, {1, 4}}, "{abcde}f{g}h", []cursor{point(6), point(10)}},
		{"touching", "(", []cursor{{3, 5}, {0, 3}}, "(abc)(de)fgh", []cursor{point(8), point(4)}},
		{"empty at the end", "(", []cursor{{0, 5}, point(5)}, "(abcde)()fgh", []cursor{point(6), point(8)}},
		{"same empty", "(", []cursor{point(2), point(2)}, "ab()cdefgh", []cursor{point(3)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := keyApp(t, regularMode, "abcdefgh")
			d := a.doc()
			d.carets, d.cursorView = slices.Clone(tc.carets), cursorIndex{}
			a.typed(tc.key)
			if got := contents(d.root); got != tc.after || !slices.Equal(d.carets, tc.want) {
				t.Fatalf("got %q %v, want %q %v", got, d.carets, tc.after, tc.want)
			}
			press(a, "Z", ctrl)
			if got := contents(d.root); got != "abcdefgh" || !slices.Equal(d.carets, tc.carets) {
				t.Fatalf("undo: %q %v", got, d.carets)
			}
		})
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

func TestCursorHistoryWrap(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.root = tiny(strings.Repeat("x", 100))
	for i := range 80 {
		d.set(point(i))
		d.rememberSelection()
		d.rememberSelection()
	}
	d.set(point(80))
	for i := 79; i >= 48; i-- {
		if !a.restoreSelection() || d.main() != point(i) {
			t.Fatalf("step %d: %v", i, d.carets)
		}
	}
	if a.restoreSelection() {
		t.Fatal("history did not discard old steps")
	}
	d.carets = make([]cursor, 300)
	d.rememberSelection()
	d.set(point(1))
	if !a.restoreSelection() || len(d.carets) != 300 {
		t.Fatal("lost packed selection")
	}
	d.set(point(2))
	d.rememberSelection()
	d.typeText("x", true)
	if a.restoreSelection() {
		t.Fatal("restored a selection from another revision")
	}
}
