package main

import (
	"os"
	"path/filepath"
	"testing"
)

func previewApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("hello world\n"), 0600))
	}
	s, err := openSession(root)
	must(t, err)
	a := scrollApp()
	a.session = s
	a.rebuild()
	t.Cleanup(func() { a.session.close() })
	return a
}

func TestReloadKeepsCursorOnCharacter(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	for _, tc := range []struct{ text, want string }{{"éclair\n", "Xéclair\n"}, {"\r\nend\r\n", "X\r\nend\r\n"}} {
		a.doc().set(point(1))
		// Replace the file, so the new size and time are always noticed.
		path := filepath.Join(a.root, "a.go")
		must(t, os.WriteFile(path+".new", []byte(tc.text), 0600))
		must(t, os.Rename(path+".new", path))
		a.checkDisk()
		checkText(t, a, tc.text)
		a.typed("X")
		checkText(t, a, tc.want)
		must(t, a.doc().save())
	}

	// Some tools replace a file and keep its time. Valid offsets stay as they
	// are, even between a letter and its combining accent.
	path := filepath.Join(a.root, "b.go")
	must(t, os.WriteFile(path, []byte("ab"), 0600))
	info, err := os.Stat(path)
	must(t, err)
	for _, tc := range []struct {
		text string
		want cursor
	}{{"é", cursor{0, 0}}, {"e\u0301", cursor{0, 1}}} {
		must(t, os.WriteFile(path, []byte(tc.text), 0600))
		must(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
		saved := &tab{Name: "b.go", Size: int64(len(tc.text)), Stamp: info.ModTime().UnixNano(), Carets: []cursor{{0, 1}}}
		must(t, saved.load(a.root))
		if got := saved.doc.main(); got != tc.want {
			t.Fatalf("%q: %v", tc.text, got)
		}
		saved.doc.close()
	}
}

func TestPreviewReplacement(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	first := a.doc()
	a.open("missing.go")
	if a.doc() != first || !a.current().Preview {
		t.Fatal("failed open displaced preview")
	}
	a.open("b.go")
	if len(a.Tabs) != 1 || a.activeName() != "b.go" || !a.current().Preview {
		t.Fatal("preview was not replaced in place")
	}
	if _, err := first.src.file.Stat(); err == nil {
		t.Fatal("replaced preview still has a file open")
	}
	a.typed("x")
	a.key(event{ctrl: true, key: "Z"})
	if a.current().Preview || a.current().dirty() {
		t.Fatal("undoing the first edit must keep the tab")
	}
	a.open("c.go")
	a.open("b.go")
	if a.Active != 0 || a.current().Preview || len(a.Tabs) != 2 {
		t.Fatal("opening an existing tab changed it to a preview")
	}
	a.open("d.go")
	if len(a.Tabs) != 2 || a.Active != 1 || a.activeName() != "d.go" {
		t.Fatal("did not reuse the inactive preview")
	}
	a.typed("draft")
	a.open("a.go")
	if len(a.Tabs) != 3 || a.Tabs[1].Preview || !a.Tabs[1].dirty() {
		t.Fatal("opening another file lost a draft")
	}
	root := a.root
	must(t, a.persist())
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	a.open("c.go")
	if len(a.Tabs) != 3 || a.Tabs[0].Preview || !a.Tabs[1].dirty() || a.activeName() != "c.go" {
		t.Fatal("restoring the session lost preview or permanent state")
	}
}

func TestKeepPreviewOnDoubleClick(t *testing.T) {
	for _, target := range []string{"tree", "tab", "editor", "results", "short results", "quick"} {
		t.Run(target, func(t *testing.T) {
			a := previewApp(t)
			e := event{kind: evDown, button: 1, x: 65, y: bar + treePad + 4}
			switch target {
			case "tab":
				a.open("a.go")
				a.tabs = []tabArea{{box{a.Width, 0, 120, bar}, 0}}
				e.x, e.y = a.Width+40, bar/2
			case "editor":
				a.open("a.go")
				e.x, e.y = a.codeX()+2, bar+codePad+2
			case "results", "short results", "quick":
				if target == "results" {
					a.h = 900
				}
				a.quick = target == "quick"
				a.search.set("hello")
				a.results = []result{{path: "c.go"}}
				e.y = a.sidebarList().origin() + 4
				if a.quick {
					a.results[0].pos = -1
				}
			}
			e.clicks = 1
			a.mouse(e)
			first := a.current()
			if first == nil || !first.Preview {
				t.Fatal("single click should preview")
			}
			a.mouse(event{kind: evUp, button: 1})
			e.clicks = 2
			a.mouse(e)
			if first != a.current() || first.Preview {
				t.Fatal("did not keep the original file")
			}
			if target == "editor" && a.doc().selection() != "hello" {
				t.Fatal("double click stopped selecting the word")
			}
			a.open("d.go")
			if len(a.Tabs) != 2 || a.Tabs[0] != first || !a.current().Preview {
				t.Fatal("kept tab was replaced")
			}
		})
	}
}

func TestReplaceKeepsOtherSelections(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.doc().carets = []cursor{{0, 5}, {6, 11}}
	press(a, "H", ctrl)
	press(a, "Tab", 0)
	a.typed("Earth")
	press(a, "Return", 0)
	checkText(t, a, "hello Earth\n")
}

func TestPreviewFollowsCurrentTab(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.openMode("b.go", false)
	a.openMode("c.go", false)
	a.activate(1)
	current := a.current()
	a.open("d.go")
	if len(a.Tabs) != 3 || a.Active != 1 || a.Tabs[0] != current || a.Tabs[2].Name != "c.go" || !a.current().Preview || a.activeName() != "d.go" {
		t.Fatal("the inactive preview was not replaced on the right of the active tab")
	}
	if a.nav.previous != current.Name {
		t.Fatal("moving an earlier preview lost the previous tab")
	}
	a.open("a.go")
	if len(a.Tabs) != 3 || a.Active != 1 || a.activeName() != "a.go" {
		t.Fatal("replacing the active preview moved it")
	}
	a.activate(0)
	a.openMode("d.go", false)
	if a.Active != 1 || a.Tabs[2].Name != "a.go" || !a.Tabs[2].Preview {
		t.Fatal("a permanent tab should open after the active tab and preserve the preview")
	}
}
