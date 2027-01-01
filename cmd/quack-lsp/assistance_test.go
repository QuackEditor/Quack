package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssistanceCompletion(t *testing.T) {
	filtered, err := completionItems([]byte(`[{"label":"Append"},{"label":"Println"},{"label":"Format","filterText":"printf"}]`), "Pri")
	if err != nil || len(filtered) != 2 || filtered[0].Label != "Format" {
		t.Fatal(filtered, err)
	}
	for _, s := range []string{`[{"label":"A","sortText":"2"},{"label":"B","sortText":"1"},{"label":"skip","insertTextFormat":2}]`, `{"items":[{"label":"A"},{"label":"B","preselect":true}]}`} {
		items, err := completionItems([]byte(s), "")
		if err != nil || len(items) != 2 || items[0].InsertText != "B" {
			t.Fatal(items, err)
		}
	}
}

func TestAssistanceSignature(t *testing.T) {
	h, err := signatureHelp([]byte(`{"activeSignature":1,"signatures":[{},{"label":"f(🌍, arg)","activeParameter":1,"parameters":[{"label":"🌍"},{"label":[6,9]}]}]}`))
	if err != nil || h == nil || h.Parameter != "arg" || h.Count != 2 {
		t.Fatal(h, err)
	}
}

func TestAssistanceProjectEdits(t *testing.T) {
	root := t.TempDir()
	uri := fileURI(filepath.Join(root, "demo.go"))
	other := fileURI(filepath.Join(filepath.Dir(root), "other.go"))
	s := &server{}
	edit := func(uri string) string {
		return `"edit":{"changes":{"` + uri + `":[{"newText":"ok","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]}}`
	}
	actions, err := s.codeActions(root, []byte(`[{"title":"outside",`+edit(other)+`},{"title":"extra","command":{"command":"run"},`+edit(uri)+`},{"title":"fix",`+edit(uri)+`}]`))
	if err != nil || len(actions) != 1 || actions[0].Title != "fix" || len(actions[0].Edits["demo.go"]) != 1 {
		t.Fatal(actions, err)
	}
	symbols, err := workspaceSymbols(root, []byte(`[{"name":"Sample","location":{"uri":"`+uri+`","range":{"start":{"line":5,"character":9}}}},{"name":"skip","location":{"uri":"`+other+`","range":{}}}]`))
	if err != nil || len(symbols) != 1 || symbols[0].Location.Line != 5 {
		t.Fatal(symbols, err)
	}
	var raw []serverDiagnostic
	if err = json.Unmarshal([]byte(`[{"message":"unused","range":{"start":{"line":3},"end":{"line":4}},"code":41,"data":{"id":1}}]`), &raw); err != nil {
		t.Fatal(err)
	}
	d := &s.diagnostics
	d.track(uri, 1)
	d.publish(uri, nil, raw)
	fixes := d.forActions(uri, position{Line: 3}, position{Line: 3})
	if len(fixes) != 1 || fixes[0]["code"] != float64(41) || fixes[0]["data"] == nil || len(d.forActions(uri, position{}, position{})) != 0 {
		t.Fatal(fixes)
	}
}

func TestSignatureParameterPosition(t *testing.T) {
	for _, params := range []string{`[{"label":"int"},{"label":"int"}]`, `[{"label":[2,5]},{"label":[7,10]}]`} {
		h, err := signatureHelp([]byte(`{"activeParameter":1,"signatures":[{"label":"f(int, int)","parameters":` + params + `}]}`))
		if err != nil || h == nil || h.Parameter != "int" || h.ParameterStart != 7 {
			t.Fatal(h, err)
		}
	}
}

func TestWorkspaceSymbolsCompleteList(t *testing.T) {
	root := t.TempDir()
	uri := fileURI(filepath.Join(root, "large.go"))
	var entries []string
	for i := range 3200 {
		entries = append(entries, fmt.Sprintf(`{"name":"Item%d","location":{"uri":%q,"range":{"start":{"line":%d,"character":5}}}}`, i, uri, i))
	}
	symbols, err := workspaceSymbols(root, []byte("["+strings.Join(entries, ",")+"]"))
	if err != nil || len(symbols) != len(entries) || symbols[len(symbols)-1].Location.Line != 3199 {
		t.Fatal(len(symbols), err)
	}
}

func TestCodeActionResolveLifetime(t *testing.T) {
	root := t.TempDir()
	raw := []byte(`[{"title":"Extract","kind":"refactor.extract.variable","data":{"key":9}},{"title":"Disabled","disabled":{"reason":"unavailable"},"data":1},{"title":"Run","command":{"command":"run"},"data":1}]`)
	s := &server{}
	actions, err := s.codeActions(root, raw)
	if err != nil || len(actions) != 0 {
		t.Fatal(actions, err)
	}
	s.resolveActions = true
	actions, err = s.codeActions(root, raw)
	if err != nil || len(actions) != 1 || actions[0].Kind != "refactor.extract.variable" {
		t.Fatal(actions, err)
	}
	id := actions[0].ResolveID
	if id == 0 || !strings.Contains(string(s.deferredActions[id]), `"key":9`) {
		t.Fatal("missing action data")
	}
	s.version++
	if _, err := s.resolveCodeAction(t.Context(), root, id); err == nil || len(s.deferredActions) != 0 {
		t.Fatal("stale action retained")
	}
}
