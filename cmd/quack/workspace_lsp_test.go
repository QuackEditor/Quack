package main

import (
	"path/filepath"
	"testing"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestWorkspaceLanguageBoundary(t *testing.T) {
	a := workspaceFixture(t)
	left, right := a.workspace.folders[0], a.workspace.folders[1]
	rel := filepath.Join("src", "config.go")
	l, r := filepath.Join(left.key, rel), filepath.Join(right.key, rel)
	a.open(l)
	a.typed("left")
	a.open(r)
	a.typed("right")
	s, err := a.lspSnapshot(lspbridge.Rename, 0, "new")
	must(t, err)
	if s.dir != right.Path || s.query.Name != r || len(s.roots) != 1 || s.roots[r] != a.doc().root {
		t.Fatal("crossed roots", s.dir, s.query.Name)
	}
	prefix := a.languagePrefix()
	must(t, stripLanguagePrefix(&s.query, prefix))
	if s.query.Name != rel {
		t.Fatal(s.query.Name)
	}
	remote := filepath.Join(a.workspace.folders[2].key, rel)
	for _, name := range []string{l, remote, prefix + ".." + string(filepath.Separator) + l, prefix + rel + string(filepath.Separator)} {
		for _, q := range []lspbridge.Request{
			{Name: name},
			{Name: r, Open: []string{r, name}},
			{Name: r, Drafts: map[string]string{r: "own draft", name: "private draft"}},
		} {
			if stripLanguagePrefix(&q, prefix) == nil {
				t.Fatalf("language request accepted %q under %q", name, prefix)
			}
		}
	}
	reply := lspbridge.Reply{Definitions: []lspbridge.Location{{Name: rel}}, Edits: map[string][]lspbridge.TextEdit{rel: nil}}
	prefixLanguageReply(&reply, prefix)
	if _, ok := reply.Edits[r]; !ok || reply.Definitions[0].Name != r {
		t.Fatal(reply)
	}
	grant := a.toolGrantKey(a.serverRequest())
	a.activate(0)
	if a.toolGrantKey(a.serverRequest()) == grant {
		t.Fatal("tool grant reused across folders")
	}
}
