package main

import (
	"slices"
	"testing"
	"unsafe"
)

func TestCachedRowsMatchDirectDrawing(t *testing.T) {
	if unsafe.Sizeof(quad{}) != 16 || unsafe.Offsetof(quad{}.color) != 12 {
		t.Fatal("GL attribute layout changed")
	}
	a := scrollApp()
	a.scale = 163.0 / 96
	a.palette = &themes[0]
	a.clip = box{28, 30, 300, 120}
	a.monoPath = "test"
	seed := func(offset int) {
		a.code.glyphs = make(map[rune]glyph)
		for _, c := range "x->y*/" {
			a.code.glyphs[c] = glyph{at: box{offset + int(c), 2, 11, 17}, dy: -14}
		}
		a.operators = map[string]glyph{"->": {at: box{offset, 20, 30, 18}, dy: -15}}
	}
	seed(0)
	state := syntax{kind: tsCode}
	check := func(text string, baseline int) {
		t.Helper()
		a.list = nil
		got := a.drawCodeRow(0, []byte(text), 30, 30, baseline, 4, state, 0, nil, nil)
		list := a.list
		a.list = nil
		want := a.codeText([]byte(text), 30, 30, baseline, 4, state, true)
		if got != want || !slices.Equal(list, a.list) {
			t.Fatalf("cached %q at %d: %v vs %v", text, baseline, list, a.list)
		}
	}
	for _, y := range []int{32, 78, 79, 31, 42, 149, 150, 95} {
		check("x->y", y)
	}
	a.palette = &themes[1]
	check("x->y", 93)
	a.prefs.FontLigatures = false
	check("x->y", 91)
	a.shiftX = scrollShift{physical: 9}
	check("x->y", 89)
	check("x->y/*", 89)
	state.js.comment = true
	check("x->y/*", 89)
	a.resetAtlas()
	seed(100)
	check("x->y/*", 88)
}

func TestClippedSyntaxContinuation(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.palette = &themes[0]
	a.clip = box{0, 0, 10, 60}
	a.code.glyphs = map[rune]glyph{'x': {at: box{0, 0, 9, 10}}}
	next := a.codeText([]byte("x /* comment"), 0, 0, 32, 4, syntax{kind: tsCode}, true)
	if !next.js.comment {
		t.Fatal("clipped short line lost comment state")
	}
	list := a.list
	a.list = nil
	a.codeText([]byte("x /* comment"), 0, 0, 32, 4, syntax{kind: tsCode}, false)
	if len(list) != 1 || !slices.Equal(a.list, list) {
		t.Fatal("partial line drew different glyphs")
	}
}
