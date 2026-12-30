package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

func TestProjectSearchAfterLateBinaryData(t *testing.T) {
	root := t.TempDir()
	// ripgrep only meets the NUL after it has printed the match.
	late := "needle\n" + strings.Repeat("some text\n", 20000) + "\x00\n"
	names := []string{"a.log", "b.go", "c.log", "d.log", "e.go"}
	if runtime.GOOS != "windows" {
		names = append(names, "f\ng: WARNING.log", "f\ng: WARNING.log: x\ny", "h.go")
	}
	must(t, os.Mkdir(filepath.Join(root, "lib"), 0700))
	for i, name := range names {
		body := "\nneedle\n"
		if strings.HasSuffix(name, ".log") {
			body = late
		}
		names[i] = filepath.Join("lib", name)
		must(t, os.WriteFile(filepath.Join(root, names[i]), []byte(body), 0600))
	}
	edited := filepath.Join("lib", "a.log")
	for _, o := range []matchOptions{{}, {Folder: "lib"}, {IgnoreCase: true}, {WholeWord: true}, {Regexp: true}} {
		for _, dirty := range []map[string]*tree{nil, {edited: tiny("needle")}} {
			out := make(chan result)
			go searchProject(context.Background(), root, "needle", dirty, out, nil, o)
			var got []string
			for v := range out {
				line := 2
				if strings.HasSuffix(v.path, ".log") {
					line = 1
				}
				if v.problem != "" || v.line != line || v.pos != line-1 || v.preview != "needle" {
					t.Errorf("options %+v: unexpected result %+v", o, v)
				}
				got = append(got, v.path)
			}
			if !slices.Equal(got, names) {
				t.Errorf("options %+v, edited %t: got %q, want %q", o, dirty != nil, got, names)
			}
		}
	}
}

func TestProjectSearchTrackedInIgnoredFolder(t *testing.T) {
	root, git := gitFixture(t)
	dir := filepath.Join("after", "plugin")
	name := filepath.Join(dir, "toggleterm.lua")
	const line = "    open_mapping = [[<c-t>]],"
	const body = "require('toggleterm').setup {\n    size = 10,\n" + line + "\n}\n"
	write := func(path, text string) {
		t.Helper()
		must(t, os.WriteFile(filepath.Join(root, path), []byte(text), 0600))
	}
	must(t, os.MkdirAll(filepath.Join(root, dir), 0700))
	must(t, os.Mkdir(filepath.Join(root, "lua"), 0700))
	write(name, body)
	write(filepath.Join(dir, "binary"), "\x00"+body)
	write(filepath.Join(dir, ".hidden"), body)
	must(t, os.Symlink("toggleterm.lua", filepath.Join(root, dir, "link.lua")))
	git("add", "after")
	write(".gitignore", "plugin/\n")
	write(filepath.Join(dir, "untracked.lua"), body)
	other := filepath.Join("lua", "toggleterm.lua")
	write(other, "")

	var recent []string
	quick := func(query string, want ...string) {
		t.Helper()
		out := make(chan result)
		go quickFileSearch(context.Background(), root, query, out, nil, recent)
		var got []string
		for v := range out {
			if v.problem != "" || v.pos != -1 {
				t.Errorf("unexpected Quick Open result: %+v", v)
			}
			got = append(got, v.path)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("Quick Open %q: got %q, want %q", query, got, want)
		}
	}
	quick("toggleterm", name, other)
	quick("AfTeRtOg", name)
	quick("", name, other, filepath.Join(dir, "binary"))
	recent = []string{filepath.Join(dir, "untracked.lua"), name, filepath.Join(dir, "link.lua")}
	quick("", name)
	quick(".lua", name, other)
	check := func(query string, options matchOptions, dirty map[string]*tree, want int) {
		t.Helper()
		out := make(chan result)
		go searchProject(context.Background(), root, query, dirty, out, nil, options)
		var hits []result
		for v := range out {
			hits = append(hits, v)
		}
		if len(hits) != want {
			t.Errorf("query %q, options %+v: got %+v, want %d hits in %s", query, options, hits, want, name)
			return
		}
		if want == 1 {
			expected := result{path: name, line: 3, pos: strings.Index(body, strings.ToLower(query)), length: len(query), preview: strings.TrimSpace(line), previewAt: strings.Index(strings.TrimSpace(line), strings.ToLower(query))}
			if hits[0] != expected {
				t.Errorf("query %q: got %+v, want %+v", query, hits[0], expected)
			}
		}
	}
	check("[[<", matchOptions{}, nil, 1)
	check("c-t", matchOptions{}, nil, 1)
	check("C-T", matchOptions{Folder: "after", IgnoreCase: true, WholeWord: true}, nil, 1)
	check("c-t", matchOptions{Folder: "lua"}, nil, 0)
	check("c-t", matchOptions{}, map[string]*tree{name: tiny("edited")}, 0)
	// A ripgrep override can already make the tracked file visible.
	write(".ignore", "!after/plugin/\nafter/plugin/untracked.lua\n")
	check("c-t", matchOptions{}, nil, 1)
	quick("toggleterm", name, other)
	must(t, os.Remove(filepath.Join(root, name)))
	quick("toggleterm", other)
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

func TestQuickOrder(t *testing.T) {
	a := scrollApp()
	a.quick, a.search.text = true, "git_history_"
	a.resultList = resultList{resultSelect: -1}
	a.output = make(chan result, 8)
	for _, name := range []string{"cmd/git_file_history_test.go", "cmd/git_history_view.go", "git_history_old/a.go", "cmd/old_git_history_.go", "cmd/Git_History_test.go"} {
		a.output <- result{path: name, pos: -1}
	}
	a.drain()
	want := []string{"cmd/Git_History_test.go", "cmd/git_history_view.go", "cmd/old_git_history_.go", "git_history_old/a.go", "cmd/git_file_history_test.go"}
	for i, v := range a.results {
		if v.path != want[i] {
			t.Fatal("wrong order", a.results)
		}
	}
	if len(a.results) != len(want) || a.resultSelect != 0 {
		t.Fatal("best match isn't selected", a.resultSelect, len(a.results))
	}
	// A row the user moved to stays selected when better ones arrive.
	a.resultSelect = 3
	a.output <- result{path: "git_history_new.go", pos: -1}
	a.drain()
	if a.results[a.resultSelect].path != want[3] {
		t.Fatal("selection moved to another file")
	}
}

func TestRemoteResultLength(t *testing.T) {
	root := tiny("hello world hello")
	for _, o := range []matchOptions{{}, {IgnoreCase: true}, {WholeWord: true}} {
		m := o.compile("world")
		for _, n := range []int{0, 5} {
			if c := (result{pos: 6, length: n}).selection("world"); !m.matches(root, c) {
				t.Error("lost a real match", o, c)
			}
		}
		for _, n := range []int{1000, math.MaxInt, -20} {
			if c := (result{pos: 6, length: n}).selection("world"); m.matches(root, c) {
				t.Error("matched outside the file", o, c)
			}
		}
	}
}
