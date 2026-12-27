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
	if Supports(0) || !Supports(1) || !Supports(2) || Supports(3) {
		t.Fatal("API range")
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
		"Format drafts with “gofmt” with your full access",
		"Format drafts with “dprint fmt --stdin {path}” with your full access (prefer project node_modules/.bin) (selection adds --range {start}-{end}). Quack looks for its config files in the project and the folders above it, to choose the formatter, and runs it in the project folder.",
	}
	if got := p.Describe(); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
