package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clickPart(a *app, id dialogPart) {
	b := a.dialogLayout().parts[id]
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
	}
}

func TestDialogGeometry(t *testing.T) {
	a := scrollApp()
	for _, w := range []int{540, 680, 1190} {
		a.w, a.h, a.Width = w, 300, min(260, w-300)
		for _, mode := range []string{"find", "replace", "close"} {
			a.dialog = mode
			l := a.dialogLayout()
			if l.panel.x < 0 || l.panel.y < bar || l.panel.x+l.panel.w > w || l.panel.y+l.panel.h > a.h {
				t.Fatal(mode, l.panel)
			}
			for id, b := range l.parts {
				if b.w == 0 {
					continue
				}
				for _, x := range []int{b.x, b.x + b.w - 1} {
					for _, y := range []int{b.y, b.y + b.h - 1} {
						if !l.panel.has(x, y) || l.hit(x, y) != dialogPart(id) {
							t.Fatal(mode, id, b)
						}
					}
				}
			}
		}
	}
}

func TestConfirmCloseActions(t *testing.T) {
	for _, id := range []dialogPart{closeSave, closeCancel, closeDiscard} {
		a := previewApp(t)
		a.h = 500
		a.open("a.go")
		a.typed("draft ")
		a.key(event{ctrl: true, key: "W"})
		if a.dialog != "close" || a.closeFocus != closeSave {
			t.Fatal("missing confirmation")
		}
		b := a.dialogLayout().parts[closeDiscard]
		a.mouse(event{kind: evDown, button: 1, x: b.x + 2, y: b.y + 2})
		a.mouse(event{kind: evUp, button: 1, x: 10, y: 100})
		a.mouse(event{kind: evDown, button: 1, x: 10, y: 100})
		a.mouse(event{kind: evWheel, x: 10, y: 100, dy: -1})
		if a.dialog != "close" || a.doc() == nil || a.scrolling() {
			t.Fatal("click or wheel escaped the confirmation")
		}
		clickPart(a, id)
		if a.dialog != "" {
			t.Fatal("dialog still visible")
		}
		if id == closeSave {
			if a.saving == nil || !a.finishSave(true) {
				t.Fatal("failed to save")
			}
		}
		if id == closeCancel {
			if a.doc() == nil || !a.doc().dirty() || contents(a.doc().root) != "draft hello world\n" {
				t.Fatal("cancel lost draft")
			}
		} else if a.doc() != nil {
			t.Fatal("file still open")
		}
		data, err := os.ReadFile(filepath.Join(a.root, "a.go"))
		must(t, err)
		want := "hello world\n"
		if id == closeSave {
			want = "draft " + want
		}
		if string(data) != want {
			t.Fatalf("action %d wrote %q", id, data)
		}
	}
}

func TestTabCloseHoverAndKeyboard(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("edit")
	tab := tabArea{box{a.Width, 0, 124, bar}, 0}
	a.tabs = []tabArea{tab}
	b := tab.closeBox()
	e := event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y - 1}
	a.mouse(e)
	if a.dialog != "" {
		t.Fatal("close outside highlighted area")
	}
	e.y = bar / 2
	a.mouse(e)
	if a.dialog != "close" {
		t.Fatal("close target did not prompt")
	}
	a.key(event{key: "Left"})
	a.key(event{key: "Return"})
	if a.dialog != "" || a.doc() == nil || !a.doc().dirty() {
		t.Fatal("keyboard cancel lost edit")
	}
	a.removeTab(0, false)
	a.key(event{key: "Return"})
	if a.saving == nil || !a.finishSave(true) || a.doc() != nil {
		t.Fatal("Enter should save and close")
	}
}

func TestFindPanelActions(t *testing.T) {
	a := previewApp(t)
	a.w, a.h = 540, 330
	a.open("a.go")
	a.doc().root = tiny("one two one")
	a.key(event{ctrl: true, key: "F"})
	clickPart(a, nextMatch)
	if !a.doc().main().empty() {
		t.Fatal("empty search moved cursor")
	}
	a.typed("one")
	clickPart(a, nextMatch)
	if a.doc().main() != (cursor{0, 3}) || !a.findBottom {
		t.Fatal("panel covers first match")
	}
	clickPart(a, prevMatch)
	if a.doc().main() != (cursor{8, 11}) {
		t.Fatal("previous didn't wrap")
	}
	a.key(event{key: "Return", shift: true})
	if a.doc().main() != (cursor{0, 3}) {
		t.Fatal("Shift+Enter didn't find previous")
	}
	clickPart(a, toggleReplace)
	if a.dialog != "replace" || a.focus != "replacement" {
		t.Fatal("didn't expand")
	}
	a.typed("new")
	clickPart(a, replaceOne)
	if contents(a.doc().root) != "new two one" || a.doc().main() != (cursor{8, 11}) {
		t.Fatal("replace or advance failed")
	}
	clickPart(a, replaceEvery)
	if contents(a.doc().root) != "new two new" {
		t.Fatal("replace all failed")
	}
	clickPart(a, dismissFind)
	if a.dialog != "" || a.focus != "code" {
		t.Fatal("failed to dismiss find")
	}
}

func TestPreviousAcrossWindow(t *testing.T) {
	root := tiny("prefix token" + strings.Repeat("x", 128*1024+2))
	root = root.replace(10, 11, "e")
	if got := findPrevious(root, []byte("token"), root.len()); got != 7 {
		t.Fatal("missed split match", got)
	}
	if got := findPrevious(root, []byte("absent"), 0); got != -1 {
		t.Fatal("unexpected match", got)
	}
}
