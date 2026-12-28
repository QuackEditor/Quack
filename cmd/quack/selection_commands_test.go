package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestLanguageComments(t *testing.T) {
	for path, want := range map[string]string{
		"app.ini": "; select", "config.cfg": "; select", ".gitconfig": "# select", ".editorconfig": "# select", "a.desktop": "# select", "app.service": "# select",
		"a.sql": "-- select", "a.lua": "-- select", "Dockerfile": "# select", "Makefile": "# select", ".bashrc": "# select", "tmp.conf": "# select", "x.ps1": "# select", "a.tsx": "// select", "a.go": "// select", "a.css": "/* select */", "a.html": "<!-- select -->", "a.ml": "(* select *)",
	} {
		t.Run(path, func(t *testing.T) {
			d := &document{root: tiny("  select\r\n  select"), path: path, carets: []cursor{{0, 18}}}
			must(t, d.lineEdit(false, true))
			if got := contents(d.root); got != "  "+want+"\r\n  "+want {
				t.Fatal(got)
			}
			must(t, d.lineEdit(false, true))
			if got := contents(d.root); got != "  select\r\n  select" {
				t.Fatal(got)
			}
		})
	}
}

func TestSplitTrimAndSelectInside(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("top \r\n\r\nend\t\r\nlast \t")
	d.carets = []cursor{{14, 0}, {1, 4}}
	press(a, "L", ctrl|shift)
	if !reflect.DeepEqual(d.carets, []cursor{point(4), point(6), point(12)}) {
		t.Fatal(d.carets)
	}
	a.typed("X")
	if got := contents(d.root); got != "top X\r\nX\r\nend\tX\r\nlast \t" {
		t.Fatal(got)
	}
	press(a, "Z", ctrl)
	d.set(cursor{14, 0})
	choose(t, a, "Trim Trailing", trimSpaces)
	if contents(d.root) != "top\r\n\r\nend\r\nlast \t" || d.main() != (cursor{12, 0}) {
		t.Fatal(contents(d.root), d.main())
	}
	press(a, "Z", ctrl)
	if d.main() != (cursor{14, 0}) {
		t.Fatal("trim undo")
	}
	d.root = tiny(strings.Repeat("x\n", 10000))
	before := cursor{0, d.root.len()}
	d.set(before)
	press(a, "L", ctrl|shift)
	if len(d.carets) != 10000 || d.main() != point(19999) {
		t.Fatal("partial split")
	}
	d.root = tiny("((x)y) []")
	d.carets = []cursor{point(6), point(7)}
	choose(t, a, "Select Inside", selectBrackets)
	if !reflect.DeepEqual(d.carets, []cursor{{1, 5}, point(8)}) {
		t.Fatal(d.carets)
	}
}
