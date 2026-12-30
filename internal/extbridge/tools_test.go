package extbridge

import (
	"slices"
	"strings"
	"testing"
)

func TestTargetArguments(t *testing.T) {
	p := Permissions{Programs: map[string][]string{"all": {"bun", "test"}}, Targets: map[string][]string{
		"one":  {"go", "test", "-run", "{segments}", "{directory}"},
		"some": {"bun", "test", "{file}", "-t", "{names}"},
		"file": {"bun", "test", "{file}"},
	}}
	if err := p.validateTools(); err != nil {
		t.Fatal(err)
	}
	want := []string{"go", "test", "-run", "^TestCart$/^a\\+b\\.\\*$", "."}
	got, err := p.Arguments("one", &Target{Path: ".", Names: []string{"TestCart", "a+b.*"}})
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	got, err = p.Arguments("some", &Target{Path: "--help", Names: []string{"a|b", "(c)"}})
	if err != nil || !slices.Equal(got, []string{"bun", "test", "./--help", "-t", "^(a\\|b|\\(c\\))$"}) {
		t.Fatal(got, err)
	}
	for _, path := range []string{"", "..", "../a", "/a", "a/../b", "./x", "a\\b", "C:/tmp", "a/...", "a\nb", "."} {
		if _, err := p.Arguments("file", &Target{Path: path}); err == nil {
			t.Error(path)
		}
	}
	for id, target := range map[string]*Target{
		"one": {Path: ".", Names: []string{"foo/bar"}}, "some": {Path: "a"},
		"file": {Path: "a", Names: []string{"unwanted"}}, "all": {Path: "a"}, "unknown": nil,
	} {
		if _, err := p.Arguments(id, target); err == nil {
			t.Error(id)
		}
	}
	if _, err := p.Arguments("some", nil); err == nil {
		t.Fatal("missing target")
	}
}

func TestToolManifest(t *testing.T) {
	const prefix = `{"id":"test.tools","name":"Tools","version":"1.0.0","api":2,"main":"main.ts","commands":{"go":{"title":"Go"}},"permissions":`
	const permissions = `{"targets":{"one":["bun","test","{file}"]},"formatters":[{"name":"Go","files":[".go"],"command":["gofmt"],"fragment":true}]}`
	parse := func(s string) (*Manifest, error) { return ParseManifest([]byte(prefix + s + "}")) }
	m, err := parse(permissions)
	if err != nil {
		t.Fatal(err)
	}
	before := m.Permissions.Digest()
	m.Permissions.Formatters[0].Command = []string{"other"}
	if before == m.Permissions.Digest() {
		t.Fatal("reused permission")
	}
	for _, bad := range []string{
		strings.Replace(permissions, "{file}", "x{file}", 1), strings.Replace(permissions, "{file}", "{names}", 1),
		strings.Replace(permissions, `"fragment":true`, `"fragment":true,"range":["--lines"]`, 1),
		strings.Replace(permissions, "gofmt", "../relative", 1),
	} {
		if _, err := parse(bad); err == nil {
			t.Error(bad)
		}
	}
	v1 := strings.Replace(prefix, `"api":2`, `"api":1`, 1)
	if _, err := ParseManifest([]byte(v1 + permissions + "}")); err == nil {
		t.Fatal("requires API 2")
	}
	if _, err := ParseManifest([]byte(v1 + "{}}")); err != nil {
		t.Fatal(err)
	}
	for version := 0; version <= API+1; version++ {
		if Supports(version) != (version >= 1 && version <= API) {
			t.Fatalf("unexpected support for API %d", version)
		}
	}
}

func TestManifestPacks(t *testing.T) {
	const base = `{"id":"test.pack","name":"Pack","version":"1.0.0","api":3,`
	const snippets = `"snippets":{"*":{"Hi":"Hello"},"c++":{"C":"int i;"}}`
	const themes = `"themes":{"dark":{"name":"Dark","base":"Nord","colors":{"bg":"#000000","function":"#Af0FC9"}}}`
	for _, valid := range []string{snippets, themes, themes + "," + snippets} {
		if _, err := ParseManifest([]byte(base + valid + "}")); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{
		strings.Replace(base, "3", "2", 1) + themes, base + themes + `,"permissions":{"project":"read"}`,
		base + strings.Replace(themes, "Nord", "Other", 1), base + strings.Replace(themes, "bg", "back", 1),
		base + strings.Replace(themes, "#000000", "#fff", 1), base + strings.Replace(themes, "#000000", "#ZZZZZZ", 1),
		base + strings.Replace(themes, "dark", "a/b", 1), base + strings.Replace(snippets, "c++", ".go", 1),
		base + strings.Replace(snippets, "Hello", `\u0000`, 1), base + `"snippets":{"go":{}}`,
	} {
		if _, err := ParseManifest([]byte(invalid + "}")); err == nil {
			t.Error("accepted", invalid)
		}
	}
}

func TestChangedPathsGrant(t *testing.T) {
	m := Manifest{API: 2, Permissions: Permissions{Git: "read", Project: "read"}}
	previous := m.Digest()
	m.API = 3
	if m.Digest() == previous || !strings.Contains(strings.Join(m.Describe(), " "), "staged") {
		t.Fatal("existing branch-only permission now exposes paths")
	}
}

func TestAPI4ReadGrants(t *testing.T) {
	for name, p := range map[string]Permissions{"Git diffs": {Project: "read", Git: "read"}, "Problems": {Project: "read", Documents: "read"}} {
		m := Manifest{API: 3, Permissions: p}
		old := m.Digest()
		m.API = 4
		if old == m.Digest() || !strings.Contains(strings.Join(m.Describe(), " "), name) {
			t.Error("grant did not include", name)
		}
	}
}

func TestFormatterDescribeConfigSearch(t *testing.T) {
	p := Permissions{Formatters: []Formatter{
		{Name: "Go", Files: []string{".go"}, Command: []string{"gofmt"}},
		{Name: "dprint", Files: []string{".ts"}, Config: []string{"dprint.json"}, Command: []string{"dprint", "fmt", "--stdin", "{path}"}, Local: true, Range: []string{"--range", "{start}-{end}"}},
	}}
	if err := p.validateTools(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Format drafts and ask to format on save with “gofmt” with your full access",
		"Format drafts and ask to format on save with “dprint fmt --stdin {path}” with your full access (select project tools in Settings) (selection adds --range {start}-{end}). Quack searches only the project for formatter configs and runs the formatter in the project folder.",
	}
	if got := p.Describe(); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestManifestContributions(t *testing.T) {
	const base = `{"id":"test.pack","name":"Pack","version":"1.0.0","api":4,`
	const assoc = `"fileAssociations":{".templ":"html",".foo":"plain text"}`
	const code = `"main":"main.ts","commands":{"go":{"title":"Go","menus":["file","tab"],"when":{"extensions":[".go"]}}},"permissions":{"clipboard":"write"}`
	for _, valid := range []string{assoc, code} {
		if _, err := ParseManifest([]byte(base + valid + "}")); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseManifest([]byte(strings.Replace(base, "4", "3", 1) + valid + "}")); err == nil {
			t.Error("accepted API 3", valid)
		}
	}
	for _, invalid := range []string{
		strings.Replace(assoc, "html", "unknown", 1), strings.Replace(assoc, ".templ", "templ", 1), strings.Replace(assoc, ".foo", ".FOO", 1),
		assoc + `,"permissions":{"clipboard":"write"}`,
		strings.Replace(code, "write", "read", 1), strings.Replace(code, "tab", "file", 1), strings.Replace(code, "tab", "unknown", 1),
		strings.Replace(code, ".go", "*.go", 1), strings.Replace(code, `"menus":["file","tab"],`, "", 1),
	} {
		if _, err := ParseManifest([]byte(base + invalid + "}")); err == nil {
			t.Error("accepted", invalid)
		}
	}
	p := Permissions{Clipboard: "write"}
	if p.Digest() == (Permissions{}).Digest() || len(p.Describe()) != 1 {
		t.Fatal("clipboard missing from approval")
	}
}
