package main

import (
	"slices"
	"testing"
	"time"
)

func TestUndoLocalEdits(t *testing.T) {
	for _, mode := range []string{"plain", "wrapped"} {
		t.Run(mode, func(t *testing.T) {
			a := keyApp(t, regularMode, "old")
			if mode == "wrapped" {
				press(a, "Z", alt)
			}
			d := a.doc()
			press(a, "Delete", 0)
			press(a, "Delete", ctrl)
			typeKeys(a, "f(x")
			press(a, "Backspace", 0)
			typeKeys(a, "y)")
			press(a, "Return", 0)
			press(a, "Tab", 0)
			typeKeys(a, "z")
			const want = "f(y)\n\tz"
			checkText(t, a, want)
			press(a, "Z", ctrl)
			checkText(t, a, "old")
			if d.dirty() || d.main() != point(0) || len(d.undo) != 0 {
				t.Fatal("undo lost the original revision or caret")
			}
			press(a, "Y", ctrl)
			checkText(t, a, want)
			if d.main() != point(len(want)) {
				t.Fatal(d.carets)
			}
			press(a, "Backspace", 0)
			press(a, "Z", ctrl)
			checkText(t, a, want)
			typeKeys(a, "!")
			press(a, "Y", ctrl)
			checkText(t, a, want+"!")
		})
	}
}

func TestUndoBoundaries(t *testing.T) {
	a := keyApp(t, regularMode, "")
	typeKeys(a, "one")
	a.doc().lastType = time.Now().Add(-undoDebounce)
	typeKeys(a, "two")
	press(a, "Left", 0)
	press(a, "Backspace", 0)
	checkText(t, a, "oneto")
	must(t, a.doc().paste("P", true))
	typeKeys(a, "x")
	for _, want := range []string{"onetPo", "oneto", "onetwo", "one", ""} {
		press(a, "Z", ctrl)
		checkText(t, a, want)
	}
}

func TestUndoAcrossSaveAndTabSwitch(t *testing.T) {
	a := keyApp(t, regularMode, "")
	typeKeys(a, "a")
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	typeKeys(a, "b")
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	a.open("b.go")
	a.showTab(0)
	press(a, "Backspace", 0)
	press(a, "Z", ctrl)
	checkText(t, a, "ab")
	press(a, "Z", ctrl)
	checkText(t, a, "a")
	if a.doc().dirty() {
		t.Fatal("undo skipped the saved revision")
	}
}

func TestUndoMultipleCursors(t *testing.T) {
	a := keyApp(t, regularMode, "ab\ncd")
	d := a.doc()
	before := []cursor{point(5), point(2)}
	d.carets = slices.Clone(before)
	press(a, "Backspace", 0)
	press(a, "Backspace", 0)
	typeKeys(a, "(x")
	checkText(t, a, "(x)\n(x)")
	after := slices.Clone(d.carets)
	press(a, "Z", ctrl)
	checkText(t, a, "ab\ncd")
	if !slices.Equal(d.carets, before) {
		t.Fatal(d.carets)
	}
	press(a, "Y", ctrl)
	checkText(t, a, "(x)\n(x)")
	if !slices.Equal(d.carets, after) {
		t.Fatal(d.carets)
	}
}

func TestUndoFieldEdits(t *testing.T) {
	f := input{text: "old"}
	f.key(event{key: "Delete"})
	f.key(event{key: "Left Ctrl", ctrl: true})
	f.key(event{key: "Delete", ctrl: true})
	f.insert("typo")
	f.key(event{key: "Backspace", ctrl: true})
	f.insert("new")
	f.history(false)
	if f.text != "old" || f.at != 0 {
		t.Fatal(f)
	}
	f.history(true)
	f.insert("!")
	f.lastType = time.Now().Add(-undoDebounce)
	f.key(event{key: "Backspace"})
	f.history(false)
	if f.text != "new!" {
		t.Fatal(f)
	}
	f.history(false)
	if f.text != "new" || f.at != 3 {
		t.Fatal(f)
	}
}

func TestUndoEmacsEdits(t *testing.T) {
	a := keyApp(t, emacsMode, "")
	typeKeys(a, "abc")
	press(a, "A", ctrl)
	press(a, "D", ctrl)
	press(a, "D", ctrl)
	checkText(t, a, "c")
	press(a, "/", ctrl)
	checkText(t, a, "abc")

	a.prompt("find")
	a.field.set("")
	typeKeys(a, "ax")
	press(a, "H", ctrl)
	typeKeys(a, "b")
	if a.field.text != "ab" {
		t.Fatal(a.field.text)
	}
	press(a, "/", ctrl)
	if a.field.text != "" {
		t.Fatal(a.field.text)
	}
	checkText(t, a, "abc")
}
