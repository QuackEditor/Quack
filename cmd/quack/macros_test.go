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

func TestMacroVimRepeat(t *testing.T) {
	for _, tc := range []struct {
		keys, recorded, want string
		caret                int
	}{
		{"ciwabc", "abc abc six", "abc abc abc", 10},
		{"ciwaxy\b\bé", "aé aé six", "aé aé aé", 9},
		{"ia b", "a bone a btwo six", "a bone a btwo a bsix", 16},
		{"ax", "oxne txwo six", "oxne txwo sxix", 11},
	} {
		a := keyApp(t, vimMode, "one two six")
		d := a.doc()
		for _, s := range tc.keys {
			if s == '\b' {
				press(a, "Backspace", 0)
			} else {
				typeKeys(a, string(s))
			}
		}
		press(a, "Escape", 0)
		a.recordMacro()
		typeKeys(a, "w.")
		a.stopMacro()
		checkText(t, a, tc.recorded)
		a.playMacro(a.macros.steps)
		for a.macros.replay != nil {
			a.advanceMacro()
		}
		checkText(t, a, tc.want)
		if d.main() != point(tc.caret) {
			t.Fatal("caret", d.main(), a.macros.steps)
		}
		d.history(false)
		checkText(t, a, tc.recorded)
	}
}

func TestMacroVimRepeatLine(t *testing.T) {
	for _, tc := range []struct{ keys, want, notice string }{
		{"A;b", "one;b\ntwo;b\nlonger;b", ""},
		{"Iab", "abone\nabtwo\nablonger", ""},
		{"oab", "", "Change not recorded in the macro"},
	} {
		a := keyApp(t, vimMode, "one\ntwo\nlonger")
		typeKeys(a, tc.keys)
		press(a, "Escape", 0)
		typeKeys(a, "j0l")
		a.notice = ""
		a.recordMacro()
		typeKeys(a, ".")
		if a.notice != tc.notice {
			t.Fatal(tc.keys, a.notice, a.macros.steps)
		}
		a.stopMacro()
		if tc.want == "" {
			continue
		}
		typeKeys(a, "j0l")
		a.playMacro(a.macros.steps)
		for a.macros.replay != nil {
			a.advanceMacro()
		}
		checkText(t, a, tc.want)
	}
}

func TestMacroRepeatsOperators(t *testing.T) {
	for _, tc := range []struct {
		name, mode, text string
		at               int
		keys             func(*app)
		recorded         string
		next             int
		want, notice     string
	}{
		{"dd", vimMode, "a\nlonger line\nlast\n", 0, vimKeys("dd"), "longer line\nlast\n", 3, "last\n", ""},
		{"2dd", vimMode, "a\nb\nlonger\nline\nlast\n", 0, vimKeys("2dd"), "longer\nline\nlast\n", 3, "last\n", ""},
		{"dw", vimMode, "a longer word", 0, vimKeys("dw"), "longer word", 0, "word", ""},
		{"D", vimMode, "ab\nlonger", 1, vimKeys("D"), "a\nlonger", 4, "a\nlo", ""},
		{"2d0", vimMode, "ab\nlonger", 1, vimKeys("2d0"), "b\nlonger", 4, "b\nnger", ""},
		{"3x", vimMode, "abcd\nef\ng", 0, vimKeys("3x"), "d\nef\ng", 2, "d\n\ng", ""},
		{"dt", vimMode, "a, longer, b", 0, vimKeys("dt,"), ", longer, b", 2, ", , b", ""},
		{"dG", vimMode, "a\nb\nc", 4, vimKeys("dG"), "a\nb", 0, "", ""},
		{"ciw", vimMode, "a longer", 0, vimKeys("ciwxy"), "xy longer", 5, "xy xy", ""},
		{"repeat ciw", vimMode, "aa bb longer evenlonger", 0, func(a *app) { vimKeys("ciwxy")(a); press(a, "Escape", 0); vimKeys("w.")(a) }, "xy xy longer evenlonger", 6, "xy xy xy xy", ""},
		{"ci(", vimMode, "f(a) g(longer) h", 2, vimKeys("ci(x"), "f(x) g(longer) h", 9, "f(x) g(x) h", ""},
		{"no brackets", vimMode, "f(a) longer", 2, vimKeys("ci(x"), "f(x) longer", 6, "f(x) longer", "Macro stopped, nothing to change here"},
		{"dj at the end", vimMode, "a\nb\nc\nd", 0, vimKeys("dj"), "c\nd", 2, "c\nd", "Macro stopped, nothing to change here"},
		{"kill line", emacsMode, "ab\nlonger", 1, func(a *app) { press(a, "K", ctrl) }, "a\nlonger", 4, "a\nlo", ""},
		{"kill word", emacsMode, "a longer word", 0, func(a *app) { press(a, "D", alt) }, " longer word", 0, " word", ""},
		{"kill word left", emacsMode, "a longer", 1, func(a *app) { press(a, "Backspace", alt) }, " longer", 7, " ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := keyApp(t, tc.mode, tc.text)
			d := a.doc()
			d.set(point(tc.at))
			a.recordMacro()
			tc.keys(a)
			a.stopMacro()
			checkText(t, a, tc.recorded)
			a.keys.vim.reg = register{pieces: []string{"kept"}}
			for _, mode := range keyboardModes {
				a.prefs.KeyboardMode = mode
				d.set(point(tc.next))
				a.notice = ""
				a.playMacro(a.macros.steps)
				for a.macros.replay != nil {
					a.advanceMacro()
				}
				if got := contents(d.root); got != tc.want || a.notice != tc.notice {
					t.Fatalf("%s: got %q %q, want %q, steps %+v", mode, got, a.notice, tc.want, a.macros.steps)
				}
				if a.keys.vim.reg.pieces[0] != "kept" {
					t.Fatal("the replay changed the register")
				}
				if tc.want != tc.recorded {
					d.history(false)
					checkText(t, a, tc.recorded)
				}
			}
		})
	}
}

func vimKeys(keys string) func(*app) { return func(a *app) { typeKeys(a, keys) } }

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

func TestMacroRepeatsLineCommands(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		at         cursor
		keys       func(*app)
		recorded   string
		next       cursor
		want       string
	}{
		{"delete line", "foo\nlonger line\nother\n", point(1), func(a *app) { press(a, "K", ctrl|shift) }, "longer line\nother\n", point(3), "other\n"},
		{"join", "a\nb\nlong\nlast\n", point(0), func(a *app) { press(a, "J", ctrl) }, "a b\nlong\nlast\n", point(5), "a b\nlong last\n"},
		{"vim join", "a\nb\nlong\nlast\n", point(0), func(a *app) { a.prefs.KeyboardMode = vimMode; a.typed("J") }, "a b\nlong\nlast\n", point(5), "a b\nlong last\n"},
		{"cut line", "foo\nlonger\nother\n", point(1), func(a *app) {
			defer a.captureMacro()()
			_ = a.doc().copyOrCut(true, func(string) bool { return true })
		}, "longer\nother\n", point(3), "other\n"},
		{"move down", "a\nb\nlong\nlast\n", point(0), func(a *app) { press(a, "Down", alt) }, "b\na\nlong\nlast\n", point(2), "b\nlong\na\nlast\n"},
		{"duplicate", "a\nlong\n", point(0), func(a *app) { press(a, "Down", alt|shift) }, "a\na\nlong\n", point(5), "a\na\nlong\nlong\n"},
		{"select line", "foo\nlonger\n", point(1), func(a *app) { press(a, "L", ctrl); a.typed("x") }, "xlonger\n", point(3), "x"},
		{"word left", "foo longer", point(3), func(a *app) { press(a, "Backspace", ctrl) }, " longer", point(7), " "},
		{"word right", "foo longer", point(0), func(a *app) { press(a, "Delete", ctrl) }, " longer", point(1), " "},
		{"comment", "foo\nlonger\n", point(1), func(a *app) { press(a, "/", ctrl) }, "// foo\nlonger\n", point(10), "// foo\n// longer\n"},
		{"unindent", "\tfoo\n\tbar\n", point(2), func(a *app) { press(a, "Tab", shift) }, "foo\n\tbar\n", point(6), "foo\nbar\n"},
		{"unindent selection", "\ta\n\tb\n\tcc\n\tdd\n", cursor{1, 5}, func(a *app) { press(a, "Tab", shift) }, "a\nb\n\tcc\n\tdd\n", cursor{5, 9}, "a\nb\ncc\ndd\n"},
		{"two commands", "a\nb\nlong\nlast\n", point(0), func(a *app) { press(a, "J", ctrl); press(a, "Down", alt) }, "long\na b\nlast\n", point(0), "last\nlong a b\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := previewApp(t)
			a.open("a.go")
			d := a.doc()
			d.root = tiny(tc.text)
			d.set(tc.at)
			a.recordMacro()
			tc.keys(a)
			a.stopMacro()
			if got := contents(d.root); got != tc.recorded {
				t.Fatalf("recorded %q", got)
			}
			for _, mode := range keyboardModes {
				a.prefs.KeyboardMode = mode
				d.set(tc.next)
				a.playMacro(a.macros.steps)
				if got := contents(d.root); got != tc.want {
					t.Fatalf("%s: got %q, want %q, steps %+v", mode, got, tc.want, a.macros.steps)
				}
				d.history(false)
				if got := contents(d.root); got != tc.recorded || d.main() != tc.next {
					t.Fatalf("%s: undo %q %v", mode, got, d.main())
				}
			}
		})
	}
}

func TestMacroSavedCommands(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("foo\nlonger\nother\nlast\n")
	d.set(point(0))
	a.recordMacro()
	press(a, "K", ctrl|shift)
	a.stopMacro()
	choose(t, a, "Save Macro", saveMacro)
	a.typed("Delete")
	press(a, "Return", 0)
	saved, err := savedMacros()
	must(t, err)
	// A saved macro can only edit, so other command names do nothing. An
	// edit step from an older macros.json keeps its fixed range.
	steps := append([]macroStep{{Kind: "command", Text: "Close Tab"}}, saved["Delete"]...)
	steps = append(steps, macroStep{Kind: "edit", Right: 2})
	d.typeText("x", true)
	a.playMacro(steps)
	if got := contents(d.root); got != "her\nlast\n" || a.doc() != d {
		t.Fatalf("%q %+v", got, steps)
	}
	d.history(false)
	if got := contents(d.root); got != "xlonger\nother\nlast\n" {
		t.Fatalf("replay joined the typing before it: %q", got)
	}
}

func TestMacroReportsSkippedChange(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.recordMacro()
	a.typed("x")
	if a.notice != "" {
		t.Fatal(a.notice)
	}
	press(a, "Z", ctrl)
	if len(a.macros.steps) != 1 || a.notice != "Change not recorded in the macro" {
		t.Fatal(a.notice, a.macros.steps)
	}
}
