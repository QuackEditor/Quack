package main

import (
	"strings"
	"testing"
	"unicode"
)

func TestSearchPreviewEnd(t *testing.T) {
	// The preview buffer cuts off a word before the sidebar runs out of room.
	for _, tc := range []struct{ tail, want string }{
		{"discovery continues", "…"},
		{"discover", " discover"},
		{"discover   \nmore", " discover"},
		{"discover 👨‍👩‍👧‍👦", " discover…"},
	} {
		line := "hit " + strings.Repeat("a", excerptSize-len("hit  discover"))
		r := matchExcerpt([]byte(line+" "+tc.tail), 0, len("hit"))
		before, hit, after := r.excerptParts()
		if before != "" || hit != "hit" || after != line[3:]+tc.want {
			t.Errorf("tail %q: got %q %q %q", tc.tail, before, hit, after)
		}
	}
}

func TestSearchLinePosition(t *testing.T) {
	v := resultList{results: []result{
		{group: true, path: "first.go"},
		{path: "first.go", line: 32}, {path: "first.go", line: 32}, {path: "first.go", line: 32},
		{path: "first.go", line: 33}, {path: "second.go", line: 33},
	}}
	for i, want := range [][2]int{{0, 0}, {1, 3}, {2, 3}, {3, 3}, {1, 1}, {1, 1}, {0, 0}} {
		v.resultSelect = i
		if index, count := v.linePosition(); index != want[0] || count != want[1] {
			t.Errorf("row %d: got %d of %d, want %d of %d", i, index, count, want[0], want[1])
		}
	}
}

func TestSearchExcerptContext(t *testing.T) {
	// Uppercase marks the highlighted occurrence in a 24-column row.
	for _, tc := range []struct{ line, want string }{
		{"open HIT then hit elsewhere", "open HIT then hit elsew…"},
		{"open hit then HIT elsewhere", "open hit then HIT elsew…"},
		{"src/go/mod/trees/HIT.message(info)", "…trees/HIT.message(info)"},
		{"tools/libs/HIT_remote.go the ssh form", "…libs/HIT_remote.go the…"},
		{"…foo bar HIT ends", "…foo bar HIT ends"},
	} {
		p := painter{palette: &themes[0], scale: 1, clip: box{w: 240, h: 24}}
		v := result{preview: strings.ToLower(tc.line), previewAt: strings.Index(tc.line, "HIT"), length: 3}
		p.small.glyphs = make(map[rune]glyph)
		for _, r := range v.preview + "…" {
			p.small.glyphs[r] = glyph{at: box{x: int(r), w: 8, h: 10}, advance: 8}
		}
		p.drawExcerpt(v, 0, 8, 24*8, replacementPreview{})
		var got []rune
		for _, q := range p.list {
			r := rune(q.u)
			if q.color == p.searchHit {
				r = unicode.ToUpper(r)
			}
			got = append(got, r)
		}
		if string(got) != tc.want {
			t.Errorf("%q: got %q, want %q", tc.line, string(got), tc.want)
		}
	}
}

func TestSearchNumberColumn(t *testing.T) {
	a := &app{painter: &painter{scale: 1}}
	a.small.glyphs = make(map[rune]glyph)
	for _, r := range "0123456789" {
		a.small.glyphs[r] = glyph{advance: 8}
	}
	v := resultList{results: []result{{group: true}, {line: 7}, {line: 12345}, {line: 109}}}
	want := 5*8 + 22
	for _, r := range v.results[1:] {
		if got := a.excerptLeft(r, v.maxLine()); got != want {
			t.Errorf("line %d: text starts at %d, want %d", r.line, got, want)
		}
	}
}

func TestSearchStepButtons(t *testing.T) {
	a := previewApp(t)
	a.h, a.Width = 600, 240
	if a.searchSteps().w != 0 {
		t.Fatal("arrows without a search")
	}
	a.search.set("world")
	a.focus = "search"
	if a.searchSteps().w != 0 {
		t.Fatal("arrows without matches")
	}
	a.results = []result{{path: "b.go", group: true}, {path: "b.go", pos: 6}, {path: "c.go", group: true}, {path: "c.go", pos: 6}}
	a.matchCount = 2
	b, first := a.searchSteps(), a.searchFilterButtons()[0]
	if filter := a.globButton(); filter.x != 0 || filter.w == 0 || filter.x+filter.w >= b.x {
		t.Fatal("file filter should precede the count", filter, b)
	}
	if b.w == 0 || b.x+b.w > first.x {
		t.Fatal("arrows should sit left of the options", b, first)
	}
	if row := a.searchFilters(); b.y != row.y || b.h != row.h || first.h != b.h || b.x+b.w != first.x || a.searchFilterButtons()[2].x+first.w != row.w {
		t.Fatal("buttons should fill the row", row, b, first)
	}
	options := a.options
	for _, tc := range []struct {
		x    int
		name string
	}{{b.x + b.w - 1, "b.go"}, {b.x + b.w - 1, "c.go"}, {b.x + b.w - 1, "b.go"}, {b.x, "c.go"}, {b.x, "b.go"}} {
		a.mouse(event{kind: evDown, button: 1, x: tc.x, y: b.y + b.h/2})
		if a.activeName() != tc.name || a.doc().main() != (cursor{6, 11}) || a.options != options || len(a.results) != 4 {
			t.Fatal("arrow opened", a.activeName(), a.doc().main(), "want", tc.name)
		}
	}
	a.Width = minSidebarWidth
	if a.searchSteps().w != 0 {
		t.Fatal("arrows need room beside the options")
	}
}
