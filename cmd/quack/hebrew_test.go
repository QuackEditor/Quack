package main

import (
	"slices"
	"testing"
)

func TestHebrewGrid(t *testing.T) {
	const text = "中\tשָׁלוֹם עולם 123 אב"
	root := tiny(text)
	rtl := root.lineDirections(0, 4)
	if !slices.Equal(rtl, hebrewRuns{{6, 15}, {20, 22}}) {
		t.Fatal(rtl)
	}
	for i := 0; i <= 22; i++ {
		if rtl.edge(rtl.edge(i)) != i || rtl.cell(rtl.cell(i)) != i {
			t.Fatalf("round trip at column %d", i)
		}
	}
	if rtl.cell(6) != 14 || rtl.edge(6) != 15 || rtl.edge(15) != 6 || rtl.cell(16) != 16 {
		t.Fatal("incorrect Hebrew or numeric order")
	}
	for _, tc := range []struct {
		selected selectionSpan
		want     []selectionSpan
	}{
		{selectionSpan{6, 10}, []selectionSpan{{11, 15}}},
		{selectionSpan{2, 8}, []selectionSpan{{2, 6}, {13, 15}}},
		{selectionSpan{12, 21}, []selectionSpan{{6, 9}, {15, 20}, {21, 22}}},
		{selectionSpan{0, 22}, []selectionSpan{{0, 22}}},
	} {
		var got []selectionSpan
		rtl.spans(tc.selected, func(p selectionSpan) { got = append(got, p) })
		if !slices.Equal(got, tc.want) {
			t.Fatalf("%v painted as %v", tc.selected, got)
		}
	}
}

func TestHebrewDrawingAndHits(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.palette = &themes[0]
	a.full()
	a.code.glyphs = map[rune]glyph{}
	const text = "AשָׁלוֹםB"
	for _, r := range text {
		a.code.glyphs[r] = glyph{at: box{0, 0, 9, 10}}
	}
	a.codeText([]byte(text), 10, 10, 40, 4, syntax{}, true)
	// The lexer still sees source order. The first Hebrew cluster paints
	// at the right edge, including its vowel and shin dot.
	want := []uint16{10, 50, 40, 30, 20, 60}
	if len(a.list) != len(want) {
		t.Fatal(a.list)
	}
	for i, x := range want {
		if a.list[i].x != x {
			t.Fatalf("glyph %d at %d, want %d", i, a.list[i].x, x)
		}
	}
	d := a.doc()
	d.root = tiny(text)
	y := a.editorList().origin() + a.lh/2
	hit := func(col int) int { return a.at(a.codeX()+col*a.cw, y) }
	if hit(5) != 1 || hit(4) != len("Aשָׁ") || hit(1) != len(text)-1 {
		t.Fatal("hit inside or outside Hebrew cluster", hit(5), hit(4), hit(1))
	}
	d.set(cursor{hit(5), hit(4)})
	if d.selection() != "שָׁ" {
		t.Fatal(d.selection())
	}
	d.typeText("X", false)
	if contents(d.root) != "AXלוֹםB" {
		t.Fatal(contents(d.root))
	}
	d.history(false)
	if contents(d.root) != text {
		t.Fatal("undo")
	}
}
