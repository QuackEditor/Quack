package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBracketHighlight(t *testing.T) {
	a := scrollApp()
	prepareBracketPainter(a)
	d := a.doc()
	for _, tc := range []struct {
		text string
		head int
		want cursor
	}{
		{"{a{b}\r\nc}", 0, cursor{0, 8}},
		{"{a{b}\r\nc}", 9, cursor{8, 0}},
		{"(x)[y]", 3, cursor{3, 5}},
		{"(x)[y]", 2, cursor{2, 0}},
		{"[abc]", 1, cursor{0, 4}},
		{"[abc]", 2, cursor{}},
		{"(\")\")", 0, cursor{0, 2}}, // Jumps also count quoted brackets.
		{"(x", 0, cursor{}},
		{"", 0, cursor{}},
	} {
		d.root = tiny(tc.text)
		d.set(point(tc.head))
		if got := a.highlightBrackets(d, true); got != tc.want {
			t.Errorf("%q at %d: got %v, want %v", tc.text, tc.head, got, tc.want)
		}
	}

	d.root = tiny("() []")
	d.carets = []cursor{point(3), point(0)}
	if got := a.highlightBrackets(d, true); got != (cursor{0, 1}) {
		t.Fatal("primary caret", got)
	}
	d.apply([]change{{1, 1, "(z)"}}, false)
	d.set(point(0))
	if got := a.highlightBrackets(d, true); got != (cursor{0, 4}) {
		t.Fatal("stale pair after edit", got)
	}
	d.history(false)
	if got := a.highlightBrackets(d, true); got != (cursor{0, 1}) || !a.highlightBrackets(d, false).empty() {
		t.Fatal("undo or inactive pane", got)
	}
	d.set(cursor{1, 0})
	if !a.highlightBrackets(d, true).empty() {
		t.Fatal("highlighted a selection")
	}
}

func TestBracketHighlightLimits(t *testing.T) {
	a := scrollApp()
	prepareBracketPainter(a)
	d := a.doc()
	for _, gap := range []int{bracketReach - 1, bracketReach, 2 << 20} {
		d.root = tiny("[" + strings.Repeat("x", gap) + "]")
		for _, head := range []int{0, gap + 1} {
			d.set(point(head))
			got := a.highlightBrackets(d, true)
			if got.empty() != (gap >= bracketReach) || a.scanning != nil {
				t.Fatal("paint budget", gap, head, got)
			}
			press(a, "\\", ctrl|shift)
			if gap > 1<<20 && a.scanning == nil {
				t.Fatal("large jump should run in the background")
			}
			awaitScan(t, a)
			if d.main() != point(gap+1-head) {
				t.Fatal("jump", gap, head, d.main())
			}
		}
	}
	d.root = tiny("()")
	for range bracketSpans {
		d.root = d.root.replace(1, 1, "x")
	}
	d.set(point(0))
	if !a.highlightBrackets(d, true).empty() {
		t.Fatal("scanned too many fragments")
	}
	d.root = join(tiny(strings.Repeat("(", 300)), tiny(strings.Repeat(")", 300)))
	for _, head := range []int{0, 599} {
		d.set(point(head))
		if got := a.highlightBrackets(d, true); got != (cursor{head, 599 - head}) {
			t.Fatal("lost depth between fragments", got)
		}
	}
}

func TestBracketHighlightResidentPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pair")
	must(t, os.WriteFile(path, []byte(strings.Repeat("x", pageSize-1)+"{}"), 0600))
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	a := scrollApp()
	a.focus, a.focused = "code", true
	d.set(point(pageSize - 1))
	s := d.src
	s.get(0)
	s.cache.pages[1] = nil
	if !a.highlightBrackets(d, true).empty() || s.cache.lookup(1) != nil {
		t.Fatal("paint loaded a cold page")
	}
	s.get(1)
	s.mu.Lock()
	got := a.highlightBrackets(d, true)
	s.mu.Unlock()
	if !got.empty() || a.highlightBrackets(d, true) != (cursor{pageSize - 1, pageSize}) {
		t.Fatal("failed to retry after a busy page")
	}
	d.set(point(pageSize))
	if got := a.highlightBrackets(d, true); got != (cursor{pageSize, pageSize - 1}) {
		t.Fatal("reverse across page boundary", got)
	}
}

func TestBracketHighlightDrawing(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		const text = "\t界(abc def ghi jkl)"
		a := wrapApp("a.go", text, 12)
		if !wrap {
			a.key(event{alt: true, key: "Z"})
			a.w = 900
		}
		prepareBracketPainter(a)
		a.code.glyphs['界'] = a.code.glyphs['x']
		a.scale = 1.5
		d := a.doc()
		for _, head := range []int{len("\t界"), 7, len(text)} {
			d.set(point(head))
			a.list = a.list[:0]
			a.codeView()
			var marks, glyphs []quad
			for _, q := range a.list {
				if q.color == a.blue.opacity(48) {
					marks = append(marks, q)
				}
				if q.u == 512+'(' || q.u == 512+')' {
					glyphs = append(glyphs, q)
				}
			}
			if head == 7 {
				if len(marks) != 0 {
					t.Fatal("cached highlight after moving away")
				}
				continue
			}
			if len(marks) != 2 || len(glyphs) != 2 || (marks[0].y != marks[1].y) != wrap {
				t.Fatalf("wrap %t: marks %v, glyphs %v", wrap, marks, glyphs)
			}
			for i, m := range marks {
				g := glyphs[i]
				if m.x != g.x || m.y > g.y || m.y+m.h < g.y+g.h || g.color != a.fg {
					t.Fatalf("misaligned mark %v and glyph %v", m, g)
				}
			}
		}
	}
}

func prepareBracketPainter(a *app) {
	a.focus, a.focused = "code", true
	a.palette, a.scale = &themes[0], 1
	a.prefs.Minimap = false
	a.doc().src = &source{}
	a.code.glyphs = make(map[rune]glyph)
	for r := ' '; r <= '~'; r++ {
		a.code.glyphs[r] = glyph{at: box{512 + int(r), 0, 5, 9}, dy: -8}
	}
}

// Include the editor draw list and row cache, excluding GL. Move on each
// frame so a cached answer can't hide the cost of checking a new position.
func BenchmarkBracketFrames(b *testing.B) {
	for _, tc := range []struct {
		name, text string
		head       int
	}{
		{"text", "function(text)\n", 2},
		{"pair", "function(text)\n", 8},
		{"unmatched", "{\n", 0},
		{"typeUndo", "function(text)\n", 13},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a := scrollApp()
			prepareBracketPainter(a)
			a.h = bar + statusHeight + 50*a.lh
			d := a.doc()
			d.root = tiny(tc.text + strings.Repeat("    function(text)\n", 3000))
			d.set(point(tc.head))
			a.codeView()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if tc.name == "typeUndo" {
					if i%2 == 0 {
						d.typeText("x", true)
					} else {
						d.history(false)
					}
				} else {
					d.carets[0] = point(tc.head + i%2)
				}
				a.list = a.list[:0]
				a.codeView()
			}
		})
	}
}

func BenchmarkBracketLookup(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"text", "identifier"},
		{"pair", "{call({x})}"},
		{"unmatched", "{" + strings.Repeat("x", 1<<20)},
		{"dense", strings.Repeat("{", 1<<20)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := tiny(tc.text)
			b.ReportAllocs()
			for b.Loop() {
				root.nearbyBrackets(0)
			}
		})
	}
}
