package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInsertIndentedLines(t *testing.T) {
	for _, eol := range []string{"\r\n", "\n"} {
		a := previewApp(t)
		s := "  abc" + eol + "\tdef"
		must(t, os.WriteFile(filepath.Join(a.root, "lines"), []byte(s), 0600))
		a.open("lines")
		d := a.doc()
		for _, above := range []bool{false, true} {
			cs := []cursor{point(len(s) - 1), point(3), point(4)}
			d.carets = cs
			want := "  abc" + eol + "  " + eol + "\tdef" + eol + "\t"
			if above {
				choose(t, a, "insert line above", insertAbove)
				want = "  " + eol + "  abc" + eol + "\t" + eol + "\tdef"
			} else {
				choose(t, a, "insert line below", insertBelow)
			}
			if contents(d.root) != want || len(d.carets) != 2 {
				t.Fatalf("%q %v", contents(d.root), d.carets)
			}
			for _, c := range d.carets {
				if d.root.end(d.root.prefix(c.Head).lines) != c.Head {
					t.Fatal("caret after indent", c)
				}
			}
			press(a, "Z", ctrl)
			if contents(d.root) != s || !reflect.DeepEqual(d.carets, cs) {
				t.Fatal("undo")
			}
		}
	}
}

func TestVerticalCursorsAndDistributedPaste(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	s := "\tabc\nx\nabcdefgh"
	d.root = tiny(s)
	d.set(point(2))
	press(a, "Down", ctrl|alt)
	choose(t, a, "add cursor below", addBelow)
	x, _ := d.root.xy(2, d.indent.size())
	if !reflect.DeepEqual(d.carets, []cursor{point(2), point(6), point(7 + x)}) {
		t.Fatal("clipped column", d.carets)
	}
	press(a, "Up", ctrl|alt)
	if len(d.carets) != 3 {
		t.Fatal("duplicate cursor")
	}
	d.set(point(7 + x))
	press(a, "Up", ctrl|alt)
	press(a, "Up", ctrl|alt)
	cs := append([]cursor(nil), d.carets...)
	if err := d.pasteLines("no\nmatch"); err == nil || d.root.len() != len(s) {
		t.Fatal("line count")
	}
	must(t, d.pasteLines("1\r\n2\r\n3\r\n"))
	if contents(d.root) != "\ta3bc\nx2\n"+s[7:7+x]+"1"+s[7+x:] {
		t.Fatal(contents(d.root))
	}
	d.history(false)
	if contents(d.root) != s || !reflect.DeepEqual(d.carets, cs) {
		t.Fatal("undo")
	}
	d.carets = []cursor{{0, 3}, {1, 4}}
	if d.pasteLines("one\ntwo") == nil || contents(d.root) != s {
		t.Fatal("overlap")
	}
	d.root = tiny(strings.Repeat("a", 2<<20))
	d.carets = []cursor{{0, 1 << 20}, {2 << 20, 1 << 20}}
	original := d.root
	choose(t, a, "swap selection", swapEnds)
	if d.root != original || !reflect.DeepEqual(d.carets, []cursor{{1 << 20, 0}, {1 << 20, 2 << 20}}) {
		t.Fatal("swap")
	}
}

func TestDeleteAtFileEdgeKeepsCursors(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	for _, key := range []string{"Backspace", "Delete"} {
		d.root = tiny("abc\ndef")
		want, text := []cursor{point(0), point(3)}, "abcdef"
		d.carets = []cursor{point(0), point(4)}
		if key == "Delete" {
			d.carets = []cursor{point(3), point(7)}
			want = []cursor{point(3), point(6)}
		}
		press(a, key, 0)
		if contents(d.root) != text || !reflect.DeepEqual(d.carets, want) {
			t.Fatalf("%s: %q %v", key, contents(d.root), d.carets)
		}
	}
	d.set(point(0))
	undo := len(d.undo)
	press(a, "Backspace", 0)
	if len(d.undo) != undo {
		t.Fatal("deleting nothing added an undo step")
	}
}
