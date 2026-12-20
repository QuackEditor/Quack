package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextOptions(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("kiss K k K_x\nkitten\nK")
	a.prompt("replace")
	a.field.set("k")
	a.dialogAction(caseOption)
	a.dialogAction(wordOption)
	a.find(false, false)
	if d.main() != (cursor{5, 8}) {
		t.Fatal(d.main())
	}
	a.replacement.set("Y")
	a.find(true, true)
	if s := contents(d.root); s != "kiss Y Y K_x\nkitten\nY" || len(d.carets) != 1 {
		t.Fatal(s)
	}
	a.dialogAction(dismissPanel)
	press(a, "Z", ctrl)
	a.filterLines("k", true)
	if a.picker == nil || len(a.picker.matches) != 1 || !strings.Contains(a.picker.matches[0].name, "kitten") {
		t.Fatal("filter")
	}
	press(a, "Return", 0)
	if d.main().Head != len("kiss K k K_x\n") {
		t.Fatal(d.main())
	}
	m := a.options.compile("abc")
	src := strings.Repeat(" ", (128<<10)-1) + "AbC abcé abc_ abc"
	var got []int
	must(t, m.scan(context.Background(), tiny(src), 0, len(src), func(i, j int) bool { got = append(got, i); return true }))
	if len(got) != 2 || got[0] != 128<<10-1 || got[1] != len(src)-3 {
		t.Fatal(got)
	}
}
func TestScopedProjectOptions(t *testing.T) {
	root, url := sshFixture(t)
	s := sshOpen(t, url)
	must(t, os.Mkdir(filepath.Join(root, "lib"), 0700))
	for name, body := range map[string]string{"outside": "K", "lib/hit": "π K K user_k k2", "lib/edit": "k k k"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	for _, remote := range []*sshProject{nil, s.remote} {
		for _, whole := range []bool{false, true} {
			o := matchOptions{IgnoreCase: true, WholeWord: whole, Folder: "lib"}
			ch := make(chan result, 20)
			searchProject(context.Background(), root, "k", map[string]*tree{"lib/edit": tiny("K"), "else": tiny("k")}, ch, remote, o)
			count := 0
			for v := range ch {
				if v.problem != "" || !strings.HasPrefix(v.path, "lib/") || v.length != 1 && v.length != 3 {
					t.Fatal(v)
				}
				if (v.path == "lib/edit" || v.pos == 3) && v.length != 3 {
					t.Fatal(v)
				}
				count++
			}
			if whole && count != 3 || !whole && count != 5 {
				t.Fatal(remote != nil, whole, count)
			}
		}
	}
}

func TestOccurrenceOptions(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("k key K K")
	d.set(cursor{0, 1})
	a.options = matchOptions{WholeWord: true, IgnoreCase: true}
	press(a, "D", ctrl)
	if len(d.carets) != 2 || d.main() != (cursor{6, 9}) {
		t.Fatal(d.carets)
	}
	press(a, "D", ctrl|shift)
	if len(d.carets) != 2 || d.main() != (cursor{10, 11}) {
		t.Fatal(d.carets)
	}
}

func TestSearchShortcutTextEvents(t *testing.T) {
	for _, mode := range keyboardModes {
		a := previewApp(t)
		a.prefs.KeyboardMode = mode
		a.open("a.go")
		a.prompt("replace")
		a.typed("user")
		press(a, "C", alt)
		a.typed("c")
		press(a, "W", alt)
		a.typed("w")
		if a.field.text != "user" || !a.options.IgnoreCase || !a.options.WholeWord {
			t.Fatal(mode, a.field.text, a.options)
		}
		press(a, "W", 0)
		a.typed("w")
		if a.field.text != "userw" {
			t.Fatal(mode, a.field.text)
		}
	}
}
