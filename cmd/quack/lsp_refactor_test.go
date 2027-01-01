package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestRefactorReview(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.focus = "code"
	approveTestServers(a)
	a.prefs.EnableLSP = true
	d := a.doc()
	s, err := a.lspSnapshot(lspbridge.CodeAction, 0, "")
	must(t, err)
	s.query.Only = "refactor"
	edit := lspbridge.TextEdit{NewText: "greet"}
	edit.Range.End.Character = 5
	action := lspbridge.Action{Title: "Extract variable", Kind: "refactor.extract.variable", Edits: map[string][]lspbridge.TextEdit{"a.go": {edit}}}
	a.showCodeActions(s, []lspbridge.Action{{Title: "Other", Kind: "refactoring"}, action, {Title: "Fix", Kind: "quickfix"}})
	if len(a.picker.menu) != 1 {
		t.Fatal("expected only extract")
	}
	press(a, "Return", 0)
	check := func(want string) {
		t.Helper()
		if got := string(d.root.read(0, d.root.len())); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	check("hello world\n")
	press(a, "Return", 0)
	check("greet world\n")
	data, err := os.ReadFile(filepath.Join(a.root, "a.go"))
	must(t, err)
	if string(data) != "hello world\n" {
		t.Fatal("wrote draft to disk")
	}
	d.history(false)
	check("hello world\n")
	d.apply([]change{{0, 5, "other"}}, false)
	a.previewAction(s, action)
	if a.picker != nil {
		t.Fatal("accepted stale selection")
	}
}

func TestRefactorEditLabels(t *testing.T) {
	var edit lspbridge.TextEdit
	edit.Range.End.Line = 2
	if got := workspaceEditLabel(edit); got != "1:1–3:1   Delete" {
		t.Fatal(got)
	}
	edit.Range.End.Line = 0
	edit.NewText = "x\ny"
	if got := workspaceEditLabel(edit); got != "1:1   Insert   x ↵ y" {
		t.Fatal(got)
	}
}
