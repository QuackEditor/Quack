package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestEmojiPositions(t *testing.T) {
	for _, e := range []string{"😀", "🦆", "❤️", "⚡", "👩‍💻", "👨‍👩‍👧‍👦", "🇩🇪", "👍🏾", "🏳️‍🌈", "1️⃣", "©️"} {
		s := "a" + e + "\tb"
		root := tiny(s)
		end := 1 + len(e)
		if emojiText(e+"!") != len(e) || root.next(1) != end || root.prev(end) != 1 {
			t.Errorf("%s is not a single character", e)
		}
		selection := document{root: root, carets: []cursor{{1, end}}}
		if _, detail := selection.cursorStatus(); detail != "1 selected" {
			t.Errorf("%s selection reads %q", e, detail)
		}
		if x, _ := root.xy(end, 4); x != 3 || root.offset(0, 3, 4) != end || root.offset(0, 2, 4) != end || root.widestLine(4) != 8 || measure([]byte(s)).cells(4) != 8 {
			t.Errorf("%s column %d, offset %d, width %d", e, x, root.offset(0, 3, 4), root.widestLine(4))
		}
		d := document{root: tiny("ab"), carets: []cursor{point(1)}}
		for _, c := range e {
			d.typeText(string(c), false)
		}
		if contents(d.root) != "a"+e+"b" || d.root.widestLine(4) != 4 || d.root.prev(end) != 1 {
			t.Errorf("split input %s: %q, width %d", e, contents(d.root), d.root.widestLine(4))
		}
		d.erase(true, false)
		if contents(d.root) != "ab" || d.main() != point(1) {
			t.Errorf("backspace split %s: %q", e, contents(d.root))
		}
		d.history(false)
		if contents(d.root) != "a"+e+"b" {
			t.Errorf("undo lost %s", e)
		}
		i := input{text: s, at: 1, anchor: 1}
		i.key(event{key: "Right"})
		if i.at != end {
			t.Errorf("field moved inside %s", e)
		}
		i.key(event{key: "Backspace"})
		if i.text != "a\tb" {
			t.Errorf("field split %s", e)
		}
	}
	for _, s := range []string{"π", "→", "a", "©", "❤︎", "=", "\t"} {
		if emojiText(s) > 0 {
			t.Errorf("text became emoji: %s", s)
		}
	}
}

func TestEmojiAcrossPages(t *testing.T) {
	const family = "👩🏽‍💻"
	for _, cut := range []int{1, 4, 7, 10, len(family) - 1} {
		start := initialPages*pageSize - cut
		text := strings.Repeat("x", start) + family + "!\nnext"
		d, err := loadDoc(fixture(t, "demo", text))
		must(t, err)
		waitForIndex(t, d)
		end := start + len(family)
		if x, _ := d.root.xy(end, 4); x != start+2 || d.root.widestLine(4) != start+3 || d.root.offset(0, start+2, 4) != end || d.root.prev(end) != start {
			t.Fatalf("split at byte %d: col %d width %d", cut, x, d.root.widestLine(4))
		}
		r := d.root.replace(0, start, "a")
		if r.widestLine(4) != 4 || r.offset(0, 3, 4) != 1+len(family) {
			t.Fatal("trimmed page lost cluster")
		}
		d.close()
	}
}

func TestDenseEmojiViewport(t *testing.T) {
	const emoji = "👩🏽‍💻"
	root := tiny(strings.Repeat(emoji, 200))
	for _, left := range []int{0, 100, 235} {
		from, b := root.visibleText(0, 0, root.len(), left, 80, 4)
		if from+len(b) < root.offset(0, left+80, 4) || len(b)%len(emoji) != 0 || len(b) > 60*len(emoji) {
			t.Fatalf("viewport at %d got bytes %d..%d", left, from, from+len(b))
		}
	}
}

func TestSearchExcerptEmoji(t *testing.T) {
	const family = "👨‍👩‍👧‍👦"
	const flag = "🏳️‍🌈"
	line := "👩‍💻 👍🏽 " + flag + strings.Repeat(" ", excerptBefore-len(" 🇩🇪 ")-1) + " 🇩🇪 " + family
	if got := excerpt([]byte(line), strings.Index(line, family)); got != "🇩🇪 "+family {
		t.Fatal("broken emoji at start of search result", got)
	}
	prefix := strings.Repeat("x", excerptSize-1)
	if got := excerpt([]byte(prefix+flag), 0); got != prefix {
		t.Fatal("broken emoji at end of search result", got)
	}
}

func TestCodeLigaturesAndColor(t *testing.T) {
	for _, path := range []string{jetBrainsPath(), firaCodePath, dejavuMonoPath} {
		t.Run(path, func(t *testing.T) {
			if _, err := os.Stat(path); err != nil {
				t.Skip("font unavailable")
			}
			var f runFont
			f.open(path, 20)
			defer f.close()
			for _, op := range []string{"->", "=>", "!=", "=="} {
				img, _ := f.operator(op, 24, 20)
				if path == dejavuMonoPath {
					if img != nil {
						t.Fatal("unexpected substitution", op)
					}
				} else if img == nil || img.Bounds().Dx() != 24 {
					t.Fatal("missing ligature", op)
				}
			}
		})
	}
	t.Run("color", func(t *testing.T) {
		path := emojiPath()
		if !strings.Contains(path, "NotoColorEmoji") {
			t.Skip("Noto Color Emoji unavailable")
		}
		var f runFont
		f.open(path, 24)
		defer f.close()
		for _, e := range []string{"🦆", "👩‍💻", "🇩🇪", "👍🏽"} {
			img := f.emoji(e, 24)
			if img == nil {
				t.Fatal("missing emoji", e)
			}
			color := false
			for i := 0; i < len(img.Pix); i += 4 {
				if img.Pix[i+3] > 128 && img.Pix[i] != img.Pix[i+2] {
					color = true
					break
				}
			}
			if !color {
				t.Fatal("no color", e)
			}
		}
	})
}

func TestLigatureGrid(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.palette = &themes[0]
	a.full()
	// Exercise the actual lexer and draw positions without a GL context.
	a.code.glyphs = map[rune]glyph{}
	for _, r := range "x->y" {
		a.code.glyphs[r] = glyph{at: box{0, 0, 9, 10}}
	}
	a.monoPath = "test"
	a.operators = map[string]glyph{"->": {at: box{0, 0, 20, 10}}}
	for _, on := range []bool{true, false} {
		a.list = nil
		a.prefs.FontLigatures = on
		a.codeText([]byte("x->y"), 10, 10, 40, 4, syntax{}, true)
		n := 4
		if on {
			n = 3
		}
		if len(a.list) != n || a.list[n-1].x != 40 {
			t.Fatal("incorrect operator grid", on, a.list)
		}
	}
	if tiny("x->y").next(1) != 2 {
		t.Fatal("ligature changed cursor boundaries")
	}
}

func TestInternationalTextGrid(t *testing.T) {
	for _, tc := range []struct {
		text  string
		cells int
	}{
		{"é", 1}, {"e\u0301", 1}, {"a\u0308\u0301", 1}, {"α\u0301", 1}, {"क\u093c", 1}, {"中", 2}, {"の", 2}, {"한", 2}, {"한", 2}, {"Ａ", 2}, {"𠀋", 2}, {"か\u3099", 2}, {"❤︎", 1},
	} {
		t.Run(tc.text, func(t *testing.T) {
			text := "a" + tc.text + "\tb"
			d := &document{root: tiny("a\tb"), carets: []cursor{point(1)}}
			for _, r := range tc.text {
				d.typeText(string(r), false)
			}
			end := 1 + len(tc.text)
			for _, root := range []*tree{tiny(text), d.root} {
				if contents(root) != text || root.next(1) != end || root.prev(end) != 1 || root.stats().chars != 4 {
					t.Fatalf("boundaries %q %d %d %+v", contents(root), root.next(1), root.prev(end), root.stats())
				}
				x, y := root.xy(end, 4)
				if x != tc.cells+1 || y != 0 || root.offset(0, x, 4) != end || root.offset(0, 2, 4) != end || root.widestLine(4) != tc.cells+6 || measure([]byte(text)).cells(4) != tc.cells+6 {
					t.Fatal("wrong cells", x, y, root.stats(), root.widestLine(4))
				}
			}
			if previousUnit(text[:end]) != len(tc.text) || nextUnit(text[1:]) != len(tc.text) {
				t.Fatal("field split")
			}
			d.erase(true, false)
			if contents(d.root) != "a\tb" {
				t.Fatal("partial deletion")
			}
			d.history(false)
			if contents(d.root) != text {
				t.Fatal("undo")
			}
		})
	}
}

func TestCombiningAcrossPages(t *testing.T) {
	for _, cluster := range []string{"e\u0301", "か\u3099", "中"} {
		for cut := 1; cut < len(cluster); cut++ {
			start := initialPages*pageSize - cut
			text := strings.Repeat("x", start) + cluster + "!\nnext"
			d, err := loadDoc(fixture(t, "pages", "\ufeff"+text))
			must(t, err)
			waitForIndex(t, d)
			end := start + len(cluster)
			width := 2
			if cluster[0] == 'e' {
				width = 1
			}
			if d.root.next(start) != end || d.root.prev(end) != start || d.root.widestLine(4) != start+width+1 || d.root.offset(0, start+width, 4) != end {
				t.Fatalf("%q at %d: width %d", cluster, cut, d.root.widestLine(4))
			}
			d.close()
		}
	}
}

func TestInternationalDrawing(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.palette = &themes[0]
	a.full()
	a.code.glyphs = map[rune]glyph{}
	for _, r := range "xe中y" {
		a.code.glyphs[r] = glyph{at: box{0, 0, 9, 10}}
	}
	a.codeText([]byte("xe\u0301中y"), 10, 10, 40, 4, syntax{}, true)
	if len(a.list) != 4 || a.list[3].x != 50 {
		t.Fatal("drawing disagrees with cursor", a.list)
	}
	a.files.glyphs = map[rune]glyph{'e': {advance: 10}, '\u0301': {}, 'Z': {advance: 10}}
	field := input{text: "e\u0301Z"}
	if hit := a.inputHit(&field, 8); hit != point(len("e\u0301")) {
		t.Fatal("field click split accent", hit)
	}
}

func TestInternationalMask(t *testing.T) {
	var r textRuns
	defer r.close()
	r.monoFont.open(dejavuMonoPath, 20)
	if r.monoFont.face != nil {
		b, _ := r.monoFont.mask("e\u0301", 12, 20, shapeCluster)
		if b == nil || b.Rect.Dx() != 12 {
			t.Fatal("accent not shaped")
		}
	}
	b, _ := r.fallbackMask("中", 24, 20)
	if b == nil {
		t.Skip("no CJK font installed")
	}
	c, _ := r.fallbackMask("文", 24, 20)
	if c == nil || b.Rect.Dx() != 24 || bytes.Equal(b.Pix, c.Pix) {
		t.Fatal("missing CJK glyphs")
	}
}
