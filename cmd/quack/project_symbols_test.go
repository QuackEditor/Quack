package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestProjectSymbolSidebar(t *testing.T) {
	a := keyApp(t, regularMode, "package demo\nfunc Draft() {}")
	approveTestServers(a)
	a.focus, a.prefs.EnableLSP = "code", true
	must(t, os.WriteFile(filepath.Join(a.root, "b.go"), []byte("package demo\nfunc Target() {}"), 0600))
	c := a.languageClient()
	defer a.stopLSP()
	defer a.clearSearch()
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	c.input = json.NewEncoder(writer)
	c.replies = make(chan lspbridge.Reply, 1)
	dec := json.NewDecoder(reader)
	request := func(query string) {
		t.Helper()
		var q lspbridge.Request
		must(t, dec.Decode(&q))
		if q.Action != lspbridge.WorkspaceSymbol || q.Query != query {
			t.Fatal(q)
		}
	}
	settle := func() {
		t.Helper()
		for until := time.Now().Add(4 * time.Second); a.searchBusy(); {
			if time.Now().After(until) {
				t.Fatal("search did not settle")
			}
			a.drain()
			time.Sleep(time.Millisecond)
		}
	}
	press(a, "T", ctrl)
	if a.picker != nil || !a.quickSymbols || a.focus != "search" || a.search.text != "" || !a.wantsResults() {
		t.Fatal("not in project sidebar", a.focus)
	}
	request("")
	draft := lspbridge.Symbol{Label: "demo.Draft", Location: lspbridge.Location{Name: "a.go", Line: 1, Character: 5}}
	target := lspbridge.Symbol{Label: "Target", Location: lspbridge.Location{Name: "b.go", Line: 1, Character: 5}}
	all := lspbridge.Reply{Symbols: []lspbridge.Symbol{draft, target}}
	c.replies <- all
	settle()
	if len(a.results) != 2 || a.resultSelect != 0 {
		t.Fatal(a.results)
	}
	index := a.symbolIndex
	a.typed("Dra")
	a.runSearch()
	request("Dra")
	c.replies <- lspbridge.Reply{}
	settle()
	if len(a.results) != 1 || a.results[0].path != "a.go" || a.symbolIndex != index {
		t.Fatal("missing cached local match", a.results)
	}
	press(a, "A", ctrl)
	a.typed("T")
	a.runSearch()
	request("T")
	a.typed("ar")
	a.runSearch()
	c.replies <- all
	request("Tar")
	c.replies <- lspbridge.Reply{Symbols: []lspbridge.Symbol{target}}
	settle()
	if len(a.results) != 1 || a.results[0].path != "b.go" || c.ctx.Err() != nil {
		t.Fatal("stale results", a.results)
	}
	press(a, "A", ctrl)
	press(a, "Backspace", 0)
	if !a.quickSymbols || !a.wantsResults() || a.search.text != "" {
		t.Fatal("lost scope on clear", a.search.text)
	}
	request("")
	c.replies <- all
	settle()
	if len(a.results) != 2 {
		t.Fatal("did not restore all symbols", a.results)
	}
	if a.results[0].path != "b.go" {
		press(a, "Down", 0)
	}
	press(a, "Return", 0)
	if a.activeName() != "b.go" || a.doc().main().Head != 18 || a.quickSymbols || a.symbolIndex != nil || len(a.nav.back) == 0 {
		t.Fatal(a.activeName(), a.doc().main(), a.quickSymbols)
	}
}
