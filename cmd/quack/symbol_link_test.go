package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestSymbolLinkModifier(t *testing.T) {
	a := scrollApp()
	a.win = &window{layoutScale: 1}
	a.current().Name = "file.go"
	a.focused, a.prefs.EnableLSP = true, true
	defer a.stopLSP()
	d := a.doc()
	d.root = tiny("func greet() { greet(42, \"word\") } // note")
	d.set(cursor{0, 4})
	x, y := a.codeX(), a.editorList().origin()+a.lh/2
	move := event{kind: evMouse, x: x + 10*a.cw - 1, y: y}
	a.mouse(move)
	check := func(want cursor, icon int) {
		t.Helper()
		if a.linkedSymbol != want || a.win.cursor != icon || d.main() != (cursor{0, 4}) {
			t.Fatal("hover", a.linkedSymbol, a.win.cursor, d.main())
		}
	}
	check(cursor{}, cursorText)
	a.setSymbolModifier(event{kind: evKey, ctrl: true})
	check(cursor{5, 10}, cursorHand)
	if a.lsp.hover.doc != nil || a.lsp.input != nil || a.scanning != nil {
		t.Fatal("modifier hover should not query the server")
	}
	a.setSymbolModifier(event{kind: evKeyUp})
	check(cursor{}, cursorText)
	move.ctrl = true
	a.mouse(move)
	check(cursor{5, 10}, cursorHand)
	for _, col := range []int{0, 4, 10, 21, 26, 39} {
		move.x = x + a.cw*col
		a.mouse(move)
		check(cursor{}, cursorText)
	}
	move.x = x + 15*a.cw
	a.mouse(move)
	check(cursor{15, 20}, cursorHand)
	move.shift = true
	a.mouse(move)
	check(cursor{}, cursorText)
	a.win.style = macFrame
	move.shift = false
	a.mouse(move)
	check(cursor{}, cursorText)
	move.command = true
	a.mouse(move)
	check(cursor{15, 20}, cursorHand)
	move.kind, move.button = evDown, 1
	a.ToolGrants = nil
	a.mouse(move)
	if d.main() != point(5) || a.scanning != nil || a.lsp.input != nil {
		t.Fatal("Command-click should use the local outline in an untrusted project", d.main())
	}
}

func TestSymbolLinkWrap(t *testing.T) {
	a := wrapApp("file.go", "return target()\nfunc target() {}", 8)
	a.win = &window{}
	e := event{kind: evMouse, x: a.codeX() + 5*a.cw, y: a.editorList().origin() + a.lh + 1, ctrl: true}
	a.mouse(e)
	if a.linkedSymbol != (cursor{7, 13}) || a.win.cursor != cursorHand {
		t.Fatal("wrapped symbol", a.linkedSymbol)
	}
	e.kind, e.button = evDown, 1
	a.mouse(e)
	if a.doc().main() != point(21) || a.lsp != nil || a.drag != "" || len(a.nav.back) != 1 || a.nav.back[0].caret != point(7) {
		t.Fatal("wrapped local jump", a.doc().main(), a.nav.back)
	}
}

func TestSymbolLinkRevealsLocalMatch(t *testing.T) {
	a := scrollApp()
	a.current().Name = "file.go"
	text := "target()" + strings.Repeat("\n", 100) + "func target() {}"
	a.doc().root = tiny(text)
	a.mouse(event{kind: evDown, button: 1, ctrl: true, x: a.codeX() + 1, y: a.editorList().origin() + 1})
	if a.doc().main() != point(strings.LastIndex(text, "target")) || a.editorList().destination() == 0 {
		t.Fatal("local definition stayed off screen")
	}
}

func TestSymbolLinkPriority(t *testing.T) {
	for _, tc := range []struct {
		name, decl string
		first      lspbridge.Reply
		want       int
		typeQuery  bool
	}{
		{"definition", "func target() {}", lspbridge.Reply{Definitions: []lspbridge.Location{{Name: "file.go", Line: 2, Character: 5}}}, 2, false},
		{"symbol", "func target() {}", lspbridge.Reply{}, 1, false},
		{"unsupported", "func target() {}", lspbridge.Reply{Error: "method not found"}, 1, false},
		{"type", "func targetLonger() {}", lspbridge.Reply{}, 2, true},
		{"self", "func other() {}", lspbridge.Reply{Definitions: []lspbridge.Location{{Name: "file.go", Character: 2}}}, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := scrollApp()
			a.current().Name = "file.go"
			a.prefs.EnableLSP = true
			d := a.doc()
			d.root = tiny("  target()\n" + tc.decl + "\ntype Result struct{}")
			c := a.languageClient()
			defer a.stopLSP()
			var requests bytes.Buffer
			c.input = json.NewEncoder(&requests)
			c.replies = make(chan lspbridge.Reply, 2)
			c.replies <- tc.first
			c.replies <- lspbridge.Reply{Definitions: []lspbridge.Location{{Name: "file.go", Line: 2, Character: 5}}}
			e := event{kind: evDown, button: 1, ctrl: true, x: a.codeX() + 6*a.cw, y: a.editorList().origin() + 3}
			a.mouse(e)
			e.kind = evUp
			a.mouse(e)
			awaitScan(t, a)
			if d.main() != point(d.root.start(tc.want)+5) || len(a.nav.back) != 1 || a.nav.back[0].caret != point(2) {
				t.Fatal("jump", d.main(), a.nav.back, a.notice)
			}
			got := requests.String()
			if !strings.Contains(strings.SplitN(got, "\n", 2)[0], `"Action":"definition"`) || strings.Contains(got, `"Action":"typeDefinition"`) != tc.typeQuery ||
				strings.Count(got, `"Offset":2`) != 2-len(c.replies) {
				t.Fatal("requests", got)
			}
		})
	}
}

func TestSymbolLinkAnnotation(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       cursor
	}{
		{"a.py", "@cache", cursor{1, 6}},
		{"a.java", "@Logged", cursor{1, 7}},
		{"a.kt", "@Logged", cursor{1, 7}},
		{"a.ts", "@Logged", cursor{1, 7}},
		{"b.py", "True", cursor{}},
		{"b.java", "true", cursor{}},
	} {
		a := scrollApp()
		a.current().Name = tc.name
		a.doc().root = tiny(tc.text)
		a.mouse(event{kind: evMouse, x: a.codeX() + 3*a.cw, y: a.editorList().origin() + a.lh/2, ctrl: true})
		if a.linkedSymbol != tc.want {
			t.Error(tc.name, tc.text, a.linkedSymbol)
		}
	}
	for _, text := range []string{"public @interface Logged {", "annotation class Logged"} {
		list, err := scanSymbols(context.Background(), tiny(text), plainCode)
		if err != nil || len(list) != 1 || list[0].name != "Logged" {
			t.Error(text, list, err)
		}
	}
}
