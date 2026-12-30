package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func choose(t *testing.T, a *app, query string, id commandID) {
	t.Helper()
	press(a, "P", ctrl|shift)
	a.typed(query)
	if a.picker == nil || len(a.picker.matches) == 0 || a.picker.matches[0].id != id {
		t.Fatalf("missing palette command %q", query)
	}
	press(a, "Return", 0)
}

func gotoInput(a *app, text string) {
	press(a, "G", ctrl)
	a.typed(text)
	press(a, "Return", 0)
}

func TestSwitchByPath(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("dir%d/main.go", i)
		must(t, os.Mkdir(filepath.Dir(filepath.Join(a.root, name)), 0700))
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte(name), 0600))
		a.Tabs = append(a.Tabs, &tab{Name: name})
	}
	choose(t, a, "d10/mgo", tabNumber)
	if a.Active != 10 || contents(a.doc().root) != "dir10/main.go" || a.Tabs[1].doc != nil {
		t.Fatal("wrong tab or loaded unrelated files")
	}
	choose(t, a, "a.go", tabNumber)
	if !a.doc().dirty() || a.Active != 0 {
		t.Fatal("lost draft")
	}
	press(a, "9", ctrl)
	if a.Active != 8 {
		t.Fatal("number shortcut")
	}
}

func TestPercentAndCopiedLocations(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	for _, text := range []string{"", "a\r\nb", "a🦆b", "a👩‍💻b"} {
		d.root = tiny(text)
		for _, tt := range []struct {
			input string
			at    int
		}{{"100%", len(text)}, {"50%", min(1, len(text))}, {"0%", 0}} {
			gotoInput(a, tt.input)
			if a.dialog != "" || d.main() != point(tt.at) {
				t.Fatal(text, tt, d.main())
			}
		}
	}
	gotoInput(a, "101%")
	if a.dialog != "goto" {
		t.Fatal("accepted out of range percent")
	}
	press(a, "Escape", 0)
	a.open("b.go")
	a.doc().set(point(4))
	must(t, os.Symlink(fixture(t, "outside", "unsafe"), filepath.Join(a.root, "link")))
	for _, s := range []string{"../b.go:3", "missing:3", "a.go:1:0", "b.go:-2", "link:1", "/etc/passwd:1:2"} {
		a.openLocation(s)
		if a.fileLocation() != "b.go:1:5" {
			t.Fatal(s)
		}
	}
	a.openLocation("c.go:1:8")
	if a.fileLocation() != "c.go:1:8" {
		t.Fatal(a.fileLocation())
	}
	press(a, "Left", alt)
	if a.fileLocation() != "b.go:1:5" {
		t.Fatal("back")
	}
}

func TestBinaryLocationResize(t *testing.T) {
	a := binaryApp(t, strings.Repeat("\x00", 1024))
	gotoInput(a, "75%")
	for _, w := range []int{800, 1600, 520} {
		a.w = w
		a.editorList()
		if a.fileLocation() != "sample:0x300" {
			t.Fatal(w, a.fileLocation())
		}
	}
	gotoInput(a, "100%")
	if a.doc().hexOffset() != 1023 {
		t.Fatal("binary endpoint")
	}
	a.openLocation("sample:0xAB")
	if a.doc().hexOffset() != 171 {
		t.Fatal("binary location")
	}
	a.doc().selectBytes(11, 53)
	choose(t, a, "swap selection", swapEnds)
	if a.doc().hexOffset() != 11 {
		t.Fatal("byte selection")
	}
}

func TestPendingJump(t *testing.T) {
	for _, action := range []string{"land", "edit", "key", "tab", "new", "indexed", "error", "back"} {
		t.Run(action, func(t *testing.T) {
			a := previewApp(t)
			a.prefs.Minimap = false
			a.open("a.go")
			a.keepPreview()
			a.doc().set(point(4))
			must(t, os.WriteFile(filepath.Join(a.root, "log"), []byte(strings.Repeat("123\n", 100000)), 0600))
			a.openLocation("log:99000:2")
			d := a.doc()
			if a.target == nil || d.main() != point(0) || len(a.nav.back) != 1 {
				t.Fatal("request did not wait")
			}
			// Control completion independently of the worker's speed.
			res := <-d.src.indexResults()
			want := point(98999*4 + 1)
			switch action {
			case "edit":
				a.typed("z")
				want = point(1)
			case "key":
				press(a, "Right", 0)
				want = point(1)
			case "tab":
				a.switchTab(0)
				a.switchTab(1)
				want = point(0)
			case "new":
				gotoInput(a, "75%")
				want = point(300000)
			case "indexed":
				gotoInput(a, "10%")
				want = point(40000)
				if d.main() != want {
					t.Fatal("indexed jump waited")
				}
			case "error":
				res.err = errors.New("bad index")
				want = point(0)
			case "back":
				a.travel(false)
				want = point(0)
			}
			d.src.ready <- res
			a.tick()
			if a.target != nil || d.main() != want {
				t.Fatal(d.main(), want)
			}
			if action == "land" {
				d.set(point(9))
				a.tick()
				if d.main() != point(9) {
					t.Fatal("jump repeated")
				}
				a.travel(false)
				if a.activeName() != "a.go" || a.doc().main() != point(4) || len(a.nav.back) != 0 {
					t.Fatal("incorrect history")
				}
			}
		})
	}
}

func TestQuickPositionAndLastEdit(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("X")
	a.open("b.go")
	press(a, "P", ctrl)
	a.typed("c.go")
	a.results = []result{{path: "c.go", pos: -1}}
	a.resultSelect = 0
	for _, s := range []string{":", "1", ":", "5"} {
		a.typed(s)
	}
	if len(a.results) != 1 {
		t.Fatal("repeated path search")
	}
	press(a, "Return", 0)
	if a.activeName() != "c.go" || a.doc().main().Head != 4 {
		t.Fatal(a.fileLocation())
	}
	press(a, "Backspace", ctrl|shift)
	if a.activeName() != "a.go" || a.doc().main().Head != 1 {
		t.Fatal(a.fileLocation())
	}
	press(a, "Left", alt)
	if a.activeName() != "c.go" || a.doc().main().Head != 4 {
		t.Fatal("back", a.fileLocation())
	}
	a.doc().root = tiny(")")
	a.doc().set(point(0))
	a.typed(")")
	if a.nav.lastEdit.name != "a.go" {
		t.Fatal("skipping a delimiter counted as editing")
	}
	a.nav.rename("a.go", "new.go")
	if a.nav.lastEdit.name != "new.go" {
		t.Fatal(a.nav.lastEdit)
	}
}

func TestOutputJumpFromRevision(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	a.revision = &revisionPreview{old: &document{readOnly: true, root: tiny("old")}}
	a.outputJump(&outputLocation{Path: "a.go"})
	if a.doc() != d || a.revision != nil {
		t.Fatal("output link stayed in the revision instead of opening the working file")
	}
}

func TestQuickFileSymbol(t *testing.T) {
	a := previewApp(t)
	const path = "buffer_test.go"
	const src = "package demo\nfunc TestFoobarLong() {}\nfunc TestFoobar() {}\n"
	must(t, os.WriteFile(filepath.Join(a.root, path), []byte(src), 0600))
	a.open("a.go")
	press(a, "P", ctrl)
	a.typed(path + "@Test")
	a.runSearch()
	deadline := time.Now().Add(5 * time.Second)
	for a.output != nil && time.Now().Before(deadline) {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if len(a.results) != 1 || a.results[0].path != path {
		t.Fatal(a.results, a.searchInfo)
	}
	for _, part := range []string{"Foo", "bar"} {
		a.typed(part)
		if len(a.results) != 1 {
			t.Fatal("repeated path search", part)
		}
	}
	press(a, "Return", 0)
	if a.quick || a.activeName() != path || a.doc().main().Head != strings.LastIndex(src, "TestFoobar") {
		t.Fatal(a.activeName(), a.fileLocation())
	}
	press(a, "Left", alt)
	if a.activeName() != "a.go" {
		t.Fatal("lost original location")
	}
	for _, name := range []string{"@Test", "icon@2x.png", "dir@work/file.go"} {
		if quickPattern(name) != name {
			t.Fatal(name)
		}
	}
}
