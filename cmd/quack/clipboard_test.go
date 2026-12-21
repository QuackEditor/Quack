package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestCopyCutLines(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	const s = "one\r\ntwo\r\nthree"
	cs := []cursor{point(11), point(1), point(2)}
	d.root, d.eol, d.carets = tiny(s), "\r\n", cs
	var copied string
	write := func(text string) bool { copied = text; return true }
	if d.copyOrCut(true, func(string) bool { return false }) == nil || contents(d.root) != s {
		t.Fatal("failed clipboard changed file")
	}
	must(t, d.copyOrCut(false, write))
	if copied != "three\r\none\r\n" || contents(d.root) != s {
		t.Fatalf("copy %q", copied)
	}
	must(t, d.copyOrCut(true, write))
	if contents(d.root) != "two" {
		t.Fatal(contents(d.root))
	}
	d.history(false)
	if contents(d.root) != s || !reflect.DeepEqual(d.carets, cs) {
		t.Fatal("undo")
	}
	d.carets = []cursor{{0, 3}, point(8)}
	must(t, d.copyOrCut(true, write))
	if copied != "one" || contents(d.root) != s[3:] {
		t.Fatal("mixed selections")
	}
	d.root = tiny(strings.Repeat("x", 8<<20+1))
	d.set(point(0))
	if d.copyOrCut(true, write) == nil || d.root.len() != 8<<20+1 {
		t.Fatal("unbounded line cut")
	}
}

func TestPasteIndentation(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	const text = "  if x {\n    a()\n\n  }\n"
	d.indent = indentation{Size: 2}
	d.eol = "\r\n"
	d.root = tiny("    \r\n  ")
	d.carets = []cursor{point(8), point(4)}
	must(t, d.paste(text, false))
	if got := contents(d.root); got != "    if x {\r\n      a()\r\n\r\n    }\r\n\r\n  if x {\r\n    a()\r\n\r\n  }\r\n" {
		t.Fatalf("indented %q", got)
	}
	d.history(false)
	if contents(d.root) != "    \r\n  " || len(d.carets) != 2 {
		t.Fatal("undo")
	}
	d.set(point(4))
	must(t, d.paste(text, true))
	if contents(d.root) != "    "+strings.ReplaceAll(text, "\n", "\r\n")+"\r\n  " {
		t.Fatal("literal")
	}
	d.root = tiny("\t")
	d.set(point(1))
	d.indent = indentation{Tabs: true, Size: 4}
	must(t, d.paste("    one\r\n        two", false))
	if contents(d.root) != "\tone\r\n\t\ttwo" {
		t.Fatal(contents(d.root))
	}
}
