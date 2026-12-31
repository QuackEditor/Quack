package main

import (
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestAssistanceCompletionEdits(t *testing.T) {
	initial := "package demo\n😀 Pri"
	a := keyApp(t, regularMode, initial)
	approveTestServers(a)
	a.prefs.EnableLSP = true
	a.focus = "code"
	d := a.doc()
	d.set(point(len(initial)))
	a.completeWord()
	h := a.assist
	if h == nil || !h.manual {
		t.Fatal("missing explicit request")
	}
	edit := lspbridge.TextEdit{NewText: "Println"}
	edit.Range.Start = lspbridge.Position{Line: 1, Character: 3}
	edit.Range.End = lspbridge.Position{Line: 1, Character: 6}
	v := lspbridge.CompletionItem{Label: "Println", TextEdit: &edit, AdditionalTextEdits: []lspbridge.TextEdit{{NewText: "// import\n"}}}
	a.finishAssistance(h, lspbridge.Reply{Completions: []lspbridge.CompletionItem{{Label: "Print"}, v}})
	h.panel = box{10, 10, 200, 70}
	a.key(event{key: "Down"})
	a.key(event{key: "Tab"})
	want := "// import\npackage demo\n😀 Println"
	checkText(t, a, want)
	if d.main() != point(len(want)) {
		t.Fatal(d.main())
	}
	d.history(false)
	checkText(t, a, initial)
	v.AdditionalTextEdits[0] = edit
	if _, valid := completionChanges(d, v); valid {
		t.Fatal("accepted overlapping edits")
	}
	v.AdditionalTextEdits = nil
	edit.Range.Start.Character = 1
	if _, valid := completionChanges(d, v); valid {
		t.Fatal("accepted split surrogate")
	}
}

func TestAssistanceLifetime(t *testing.T) {
	a := keyApp(t, regularMode, "fmt.")
	approveTestServers(a)
	a.prefs.EnableLSP, a.prefs.InlineHints = true, true
	a.focus = "code"
	d := a.doc()
	d.set(point(4))
	a.assistTyping(d)
	h := a.assist
	if h == nil || h.method != lspbridge.Completion || h.manual {
		t.Fatal("missing member completion")
	}
	d.set(point(3))
	a.pollAssistance(time.Now())
	if a.assist != nil || a.currentAssist(h) {
		t.Fatal("kept stale request")
	}
	d.set(point(4))
	a.plainTypeText(d, "Println")
	a.plainTypeText(d, "(")
	if a.assist == nil || a.assist.method != lspbridge.Signature {
		t.Fatal("missing signature")
	}
	a.plainTypeText(d, ",")
	a.plainTypeText(d, " ")
	if a.assist == nil || a.assist.method != lspbridge.Signature {
		t.Fatal("lost signature after space")
	}
	a.key(event{key: "Escape"})
	if a.assist != nil {
		t.Fatal("escape kept request")
	}
	a.ToolGrants = nil
	a.assistTyping(d)
	if a.assist != nil || a.lsp != nil {
		t.Fatal("unapproved server")
	}
}

func TestAssistanceLocalFallback(t *testing.T) {
	a := keyApp(t, regularMode, "hello he")
	approveTestServers(a)
	a.focus = "code"
	a.prefs.EnableLSP = true
	a.doc().set(point(8))
	a.completeWord()
	if a.assist == nil {
		t.Fatal("missing request")
	}
	a.finishAssistance(a.assist, lspbridge.Reply{})
	if a.picker == nil || !a.picker.tabAccept {
		t.Fatal("missing nearby word picker")
	}
}
