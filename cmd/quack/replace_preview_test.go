package main

import (
	"strings"
	"testing"
)

func TestLiveReplaceEditor(t *testing.T) {
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a := scrollApp()
		prepareBracketPainter(a)
		a.h, a.Font = 600, 16
		a.selectionMask = box{w: 4 * a.selectionRadius()}
		d := a.doc()
		d.root = tiny("x+x!")
		d.saved = d.root
		d.set(cursor{0, 1})
		a.prefs.WordWrap = wrap
		a.bindEditor()
		a.prompt("replace")
		a.focus = "replacement"
		draw := func(text string, strikes int, want string) {
			t.Helper()
			a.replacement.set(text)
			a.list, a.replacementGaps = nil, nil
			a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
			got := []byte(strings.Repeat(" ", len(want)))
			for _, q := range a.list {
				if q.u == -1 && q.color == a.red && q.h == 1 {
					strikes--
				}
				if q.u < 512 || int(q.x) < a.codeX() {
					continue
				}
				col := (int(q.x) - a.codeX()) / a.cw
				if col >= len(got) || got[col] != ' ' {
					t.Fatalf("wrap=%v: glyph outside preview or overlapping at %d: %v", wrap, col, q)
				}
				got[col] = byte(q.u - 512)
				if got[col] == 'y' && q.color != a.gitNew {
					t.Fatal("insertion color", q)
				}
			}
			if strikes != 0 || string(got) != want || d.root != d.saved || d.main() != (cursor{0, 1}) {
				t.Fatalf("wrap=%v: got %q, want %q, missing strikes %d, selection %v", wrap, got, want, strikes, d.main())
			}
		}
		draw("y", 2, "xy+xy!")
		draw("yy", 2, "xyy+xyy!")
		for col, want := range []int{0, 1, 1, 1, 2, 3, 3, 3, 4} {
			x := a.previewSourceX(a.codeX()+col*a.cw, a.editorList().origin()+1)
			if x != a.codeX()+want*a.cw {
				t.Fatal("click", col, x, want)
			}
		}
		draw("", 2, "x+x!")
		a.finder.selection = true
		draw("y", 1, "xy+x!")
		// A selection encompassing two matches should grow around both.
		d.set(cursor{0, 4})
		a.list = nil
		a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
		found := false
		for _, q := range a.list {
			if q.color == a.selection && q.u == -1 && int(q.x) == a.codeX() && int(q.w) == 6*a.cw {
				found = true
			}
		}
		if !found {
			t.Fatal("selection lost its edges", a.list)
		}
		d.set(cursor{0, 1})
		a.finder.selection = false
		a.dialog = "find"
		draw("y", 0, "x+x!")
	}
}

func TestLiveReplaceProject(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "id:12 id:34\n"})
	a.open("a.go")
	a.options.Regexp = true
	a.openProjectReplace()
	a.search.set(`id:(?P<n>\d+)`)
	a.scheduleSearch()
	settleWorld(t, a)
	if a.matchCount != 2 {
		t.Fatal(a.results)
	}
	a.focus = replaceFocus
	typeKeys(a, "$1")
	for i, want := range []string{"12", "34"} {
		v := a.results[i+1]
		if got := a.resultReplacement(v); !got.show || got.text != want {
			t.Fatal(v, got)
		}
	}
	typeKeys(a, "-${n}$$")
	if got := a.resultReplacement(a.results[2]).text; got != "34-34$" {
		t.Fatal(got)
	}
	if a.doc().dirty() || a.searchBusy() || a.matchCount != 2 {
		t.Fatal("preview edited or searched the project again")
	}
	press(a, "Return", 0)
	press(a, "Return", 0)
	checkText(t, a, "12-12$ 34-34$\n")
}

func TestLiveReplaceExcerpt(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	for _, text := range []string{"new", "", strings.Repeat("long", 40)} {
		a.list = nil
		a.drawExcerpt(matchExcerpt([]byte("before old after"), 7, 3), 0, 12, 70, replacementPreview{text, true})
		strike, insert := false, false
		for _, q := range a.list {
			if q.color == a.red && q.u == -1 && q.w == 21 {
				strike = true
			}
			if q.color == a.gitNew {
				insert = true
			}
			if q.x+q.w > 70 {
				t.Fatal("clipped excerpt", q)
			}
		}
		if !strike || insert != (text != "") {
			t.Fatal("preview", text, a.list)
		}
	}
}

func TestLiveReplaceBackgrounds(t *testing.T) {
	for _, scale := range []scale{1, 1.25, 1.5, 1.75} {
		a := scrollApp()
		prepareBracketPainter(a)
		a.scale, a.Font = scale, 16
		a.full()
		p := inlinePreview{file: replacementPreview{"new", true}}
		for _, current := range []bool{false, true} {
			a.list = nil
			p.match(a, cursor{0, 3}, nil, selectionSpan{0, 3}, 30, 51, current, false, true)
			p.draw(a, 0, 51, 70, 4)
			var old, next quad
			for _, q := range a.list {
				switch q.color {
				case a.bg.mix(a.red, 43):
					old = q
				case a.bg.mix(a.gitNew, 43):
					next = q
				}
			}
			if old.h == 0 || old.y != next.y || old.h != next.h || old.x+old.w != next.x {
				t.Fatalf("scale %v: old %v new %v", scale, old, next)
			}
		}
	}
}
