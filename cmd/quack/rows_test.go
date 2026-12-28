package main

import (
	"math"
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

func TestResizeTextGrid(t *testing.T) {
	a := scrollApp()
	a.scale, a.palette, a.Font = 163.0/96, &themes[0], 16
	a.focus, a.focused = "code", true
	a.prefs.HighlightLine = false
	d := a.doc()
	d.src = &source{}
	d.root = tiny("  xxxxxxxxxxxxx")
	d.carets = []cursor{{Anchor: 3, Head: 9}}
	a.selectionMask = box{w: 4 * a.selectionRadius()}
	a.code.glyphs = map[rune]glyph{
		'1': {at: box{1, 0, 6, 12}},
		'x': {at: box{2, 0, 9, 12}},
	}
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a.prefs.WordWrap = wrap
		a.bindEditor()
		var first []quad
		start := 0
		for width := 1100; width < 1200; width++ {
			a.w = width
			a.fitSidebar()
			a.hasCaret = false
			a.list = a.list[:0]
			a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
			if len(a.list) == 0 || !a.hasCaret || a.shiftX != (scrollShift{}) {
				t.Fatal("incomplete text, selection or caret", a.list)
			}
			if first == nil {
				start = a.px(a.codeX())
				first = slices.Clone(a.list)
			}
			// Remove only the translation of the code pane.
			dx := uint16(a.px(a.codeX()) - start)
			for i := range a.list {
				a.list[i].x -= dx
			}
			if !slices.Equal(first, a.list) {
				t.Fatalf("spacing changed at width %d, wrap=%v", width, wrap)
			}
		}
	}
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

// Matches recolor the frame, never the cached row they were drawn from.
func TestMatchColorsLeaveRowCacheAlone(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.full()
	a.list = []quad{{x: 10, w: 8, color: a.muted}, {x: 20, w: 8, color: a.muted}, {x: 30, w: 8, color: a.muted}, {x: 40, w: 8, color: a.muted}}
	// Find paints over a changed word. The visible fill determines the ink.
	a.matchInks = []matchInk{{20, 30, a.fg}, {20, 30, a.bg}, {40, 50, a.fg}}
	a.colorMatches(1)
	want := []ink{a.muted, a.bg, a.muted, a.fg}
	for i, q := range a.list {
		if q.color != want[i] {
			t.Errorf("glyph %d: got %x, want %x", i, q.color, want[i])
		}
	}
	if len(a.matchInks) != 0 {
		t.Fatal("match colors leaked into the next row")
	}
	// A full atlas flushes the frame, so the mark can be past its end.
	a.list = a.list[:1]
	a.matchInks = append(a.matchInks, matchInk{0, 100, a.bg})
	a.colorMatches(4)
	if a.list[0].color != a.muted {
		t.Fatal("recolored a glyph from another row")
	}
	for i := range themes {
		p := &themes[i]
		if contrast(p.fg, p.match) < 4.5 || contrast(p.bg, p.blue) < 4.5 || contrast(p.fg, p.previewFill()) < 4.5 {
			t.Errorf("%s: match text is hard to read", p.name)
		}
		if ratio := contrast(p.filterText(), p.active); ratio < 4.5 {
			t.Errorf("%s: active search filter contrast %.2f", p.name, ratio)
		}
	}
}

// WCAG contrast ratio.
func contrast(a, b ink) float64 {
	light := func(c ink) (sum float64) {
		for i, weight := range [...]float64{0.2126, 0.7152, 0.0722} {
			v := float64(c>>(16-8*i)&255) / 255
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			sum += v * weight
		}
		return
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}
