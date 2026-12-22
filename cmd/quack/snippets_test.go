package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnippetStops(t *testing.T) {
	for _, mode := range keyboardModes {
		a := previewApp(t)
		a.prefs.KeyboardMode = mode
		a.open("a.go")
		d := a.doc()
		d.root = tiny("  ")
		d.set(point(2))
		d.eol = "\r\n"
		d.indent = indentation{Size: 2}
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		path, _ := configFile("snippets.json")
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte("{\"go\":{\"Try\":\"${1:name}(${2:x})\\n\\t${3:body}$0\"}}"), 0600))
		a.insertSnippet()
		a.typed("Try")
		press(a, "Return", 0)
		if d.main() != (cursor{2, 6}) {
			t.Fatal(mode, d.main(), contents(d.root))
		}
		a.typed("function")
		press(a, "Tab", 0)
		a.typed("args")
		press(a, "Tab", shift)
		if a.querySelection() != "function" {
			t.Fatal(mode, d.main(), contents(d.root))
		}
		press(a, "Tab", 0)
		press(a, "Tab", 0)
		a.typed("new")
		press(a, "Tab", 0)
		if d.snippet != nil || contents(d.root) != "  function(args)\r\n    new" {
			t.Fatalf("%s %q", mode, contents(d.root))
		}
		a.expandSnippet("${1:test}")
		press(a, "Escape", 0)
		if d.snippet != nil {
			t.Fatal("escape")
		}
	}
}

func TestAdjacentSnippetFields(t *testing.T) {
	for template, want := range map[string]int{"$0$1": 0, "$1$0": 1, "$0${1:old}": 0} {
		a := previewApp(t)
		a.open("a.go")
		a.expandSnippet(template)
		a.typed("x")
		press(a, "Tab", 0)
		if a.doc().main() != point(want) || a.doc().snippet != nil {
			t.Fatal(template, a.doc().main())
		}
	}
}
