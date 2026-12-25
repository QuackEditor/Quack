package main

import (
	"testing"
)

func TestMacroRecordReplay(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("foo\nlonger\nother")
	choose(t, a, "Start Recording Macro", recordMacro)
	press(a, "Home", 0)
	press(a, "End", shift)
	a.typed("\"")
	press(a, "Down", 0)
	press(a, "Home", 0)
	choose(t, a, "Stop Recording Macro", stopMacro)
	if got := contents(d.root); got != "\"foo\"\nlonger\nother" {
		t.Fatal(got)
	}
	choose(t, a, "Save Macro", saveMacro)
	a.typed("Quote")
	press(a, "Return", 0)
	for _, mode := range keyboardModes {
		a.prefs.KeyboardMode = mode
		a.playMacro(a.macros.steps)
		if got := contents(d.root); got != "\"foo\"\n\"longer\"\nother" {
			t.Fatal(mode, got, a.macros.steps)
		}
		d.history(false)
		if contents(d.root) != "\"foo\"\nlonger\nother" {
			t.Fatal("undo")
		}
	}
	b := previewApp(t)
	b.open("a.go")
	choose(t, b, "Run Saved Macro", pickMacro)
	b.typed("Quote")
	press(b, "Return", 0)
	if len(b.macros.steps) > 0 || contents(b.doc().root) != "\"hello world\"\n" {
		t.Fatal("restart", contents(b.doc().root))
	}
	steps := make([]macroStep, 500)
	for i := range steps {
		steps[i] = macroStep{Kind: "edit", Text: "!"}
	}
	b.playMacro(steps)
	press(b, "Escape", 0)
	if b.macros.replay != nil || b.doc().root.len() > 200 {
		t.Fatal("cancel")
	}
	press(b, "Z", ctrl)
	if contents(b.doc().root) != "\"hello world\"\n" {
		t.Fatal("partial undo")
	}
}

func TestMacroVimVisualReplace(t *testing.T) {
	a := keyApp(t, vimMode, "hello world\nhello world")
	d := a.doc()
	a.recordMacro()
	typeKeys(a, "vllrx")
	a.stopMacro()
	checkText(t, a, "xxxlo world\nhello world")
	// A step holds literal text and cannot stand for every selected character.
	for _, s := range a.macros.steps {
		if s.Kind == "edit" {
			t.Fatal("recorded", a.macros.steps)
		}
	}
	d.set(point(12))
	a.playMacro(a.macros.steps)
	for a.macros.replay != nil {
		a.advanceMacro()
	}
	checkText(t, a, "xxxlo world\nhello world")
}

func TestMacroRetainsSelection(t *testing.T) {
	for _, sel := range []cursor{{6, 11}, {11, 6}} {
		a := previewApp(t)
		a.open("a.go")
		d := a.doc()
		d.set(sel)
		a.recordMacro()
		finish := a.captureMacro()
		must(t, d.lineCommand(uppercase))
		finish()
		a.stopMacro()
		d.set(cursor{0, 5})
		a.playMacro(a.macros.steps)
		if got := d.main(); got != (cursor{sel.Anchor - 6, sel.Head - 6}) {
			t.Fatal("expected selection relative to the replayed edit", got, a.macros.steps)
		}
	}
}
