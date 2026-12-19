package main

import (
	"strings"
	"testing"
)

func TestIndentDepth(t *testing.T) {
	for _, tt := range []struct {
		text       string
		size, want int
	}{
		{"unindented", 2, 0}, {"  x", 4, 0}, {"  x", 2, 1},
		{"    \t   y", 4, 2}, {"\t  \tz", 2, 3}, {"\t\t}", 8, 2},
		{strings.Repeat(" ", 1<<20), 8, guidePrefix / 8},
		{strings.Repeat("\t", 1<<20), 1, guideLevels},
	} {
		if got := indentDepth([]byte(tt.text), tt.size); got != tt.want {
			t.Errorf("size %d, prefix %.12q: got %d, want %d", tt.size, tt.text, got, tt.want)
		}
	}
}

func TestGuideGaps(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		for _, gap := range []int{1, guideGap, guideGap + 1, 200} {
			root := tiny("    x" + strings.Repeat(eol, gap+1) + "  y")
			want := 1
			if gap > guideGap {
				want = 0
			}
			// A gap must look the same when scrolling into its middle.
			var run guideRun
			run.levels(root, 0, 0, 2, root.read(0, root.end(0)))
			for line := 1; line <= gap; line++ {
				left := root.start(line)
				var fresh guideRun
				if run.levels(root, left, left, 2, nil) != want || fresh.levels(root, left, left, 2, nil) != want {
					t.Fatalf("gap %d, row %d, eol %q: got %d and %d, want %d", gap, line, eol, run.depth, fresh.depth, want)
				}
			}
		}
	}
	root := tiny("  x" + strings.Repeat(" ", 1<<20) + "\n\n  y")
	left := root.start(1)
	var run guideRun
	if run.levels(root, left, left, 2, nil) != 0 {
		t.Fatal("inferred indentation from a truncated line")
	}
}

func TestGuidePositions(t *testing.T) {
	dpi := scale(163.0 / 96)
	p := painter{palette: &themes[0], scale: dpi, cw: 7, lh: 15, clip: box{100, 0, 100, 100}}
	p.shiftX = scrollShift{logical: 17, physical: 29}
	p.shiftY = scrollShift{logical: 3, physical: 5}
	for _, y := range []int{7, 22} {
		p.drawGuides(83, y, 2, 3)
	}
	if len(p.list) != 2 || p.list[0].x != float32(dpi.px(128)-29) || p.list[0].w != 1 || p.list[0].y+p.list[0].h != p.list[1].y {
		t.Fatal("clipped or misaligned guides", p.list)
	}
	root := tiny(strings.Repeat("\t", 10) + "token")
	if got := root.lineIndent(0, 9, 4, root.read(9, root.len())); got != 10 {
		t.Fatal("horizontal slice lost leading tabs", got)
	}
}

// Exercise the actual editor draw list with cached glyphs, excluding GL.
func BenchmarkIndentGuides(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"nested", strings.Repeat("  x\n    x\n      x\n\n      x\n    x\n  x\nx\n", 12)},
		{"longLine", strings.Repeat(" ", 1<<20) + "x"},
	} {
		a := scrollApp()
		a.h = bar + statusHeight + 80*a.lh
		a.palette, a.scale = &themes[0], 1
		a.doc().root = tiny(tc.text)
		a.doc().src = &source{}
		a.doc().indent.Size = 2
		a.code.glyphs = make(map[rune]glyph)
		for _, r := range "x0123456789" {
			a.code.glyphs[r] = glyph{at: box{0, 0, 5, 9}}
		}
		for _, mode := range []string{"off", "on"} {
			a.prefs.IndentGuides = mode == "on"
			a.codeView()
			b.Run(tc.name+"/"+mode, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					a.list = a.list[:0]
					a.codeView()
				}
			})
		}
	}
}
