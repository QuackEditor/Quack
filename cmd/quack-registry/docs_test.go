package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/registry"
)

func TestDeveloperDocs(t *testing.T) {
	root, docs := directoryRoot(t), t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(docs, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, "extensions", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	idx := &registry.Index{Format: 1}
	write("README.md", "# Build an extension\n\nWelcome.\n\n## Guides\n\n- [Start](start.md)\n- [API](api/quack.md)\n")
	write("start.md", "# My first command\n\nSee [edit](api/quack.md#documentsedit).\n\n```ts\nconst q = 2\n```\n\n<script>alert('unsafe')</script>\n")
	write("api/quack.md", "# Quack\n\n[Home](../README.md)\n\n## documents\n\n### documents.edit\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n### documents.edit\n\n## TextEdit\n\n```ts\ninterface TextEdit {}\n```\n")
	for range 2 {
		if err := generateSite(idx, root, "", docs); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(read("index.html"), `href="/extensions/docs/"`) ||
		!strings.Contains(read("sitemap.xml"), directoryURL+"docs/api/quack/") {
		t.Fatal("missing directory link or sitemap entry")
	}
	start := read("docs/start/index.html")
	for _, want := range []string{`href="/extensions/docs/api/quack/#documentsedit"`, `aria-current="page">Start`, `rel="next"`, `class="chroma"`, `"@type":"TechArticle"`, `docs.css?v=`} {
		if !strings.Contains(start, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(start, "unsafe") {
		t.Error("included raw HTML")
	}
	api := read("docs/api/quack/index.html")
	for _, want := range []string{`href="/extensions/docs/">Home`, `id="documentsedit"`, `id="documentsedit-1"`, `<table>`} {
		if !strings.Contains(api, want) {
			t.Errorf("missing %s", want)
		}
	}
	index := read("docs/search.json")
	var hits []docResult
	if err := json.Unmarshal([]byte(index), &hits); err != nil {
		t.Fatal(err)
	}
	want := []docResult{
		{Title: "Build an extension", URL: docsRoot, Alias: "Overview", Text: "Welcome."},
		{Title: "Guides", URL: docsRoot + "#guides", Page: "Build an extension", Text: "Start API"},
		{Title: "My first command", URL: docsRoot + "start/", Alias: "Start", Text: "See edit. const q = 2"},
		{Title: "Quack", URL: docsRoot + "api/quack/", Alias: "API", Text: "Home"},
		{Title: "documents", URL: docsRoot + "api/quack/#documents", Page: "Quack"},
		{Title: "documents.edit", URL: docsRoot + "api/quack/#documentsedit", Page: "Quack", Text: "A B 1 2"},
		{Title: "documents.edit", URL: docsRoot + "api/quack/#documentsedit-1", Page: "Quack"},
		{Title: "TextEdit", URL: docsRoot + "api/quack/#textedit", Page: "Quack", Text: "interface TextEdit {}"},
	}
	if !slices.Equal(hits, want) {
		t.Errorf("unexpected docs index: %s", index)
	}
	asset := fmt.Sprintf(`data-index="/extensions/docs/search.json?v=%.8x"`, sha256.Sum256([]byte(index)))
	for _, html := range []string{read("docs/index.html"), start, api} {
		if !strings.Contains(html, asset) || !strings.Contains(html, `aria-keyshortcuts="Control+k Meta+k"`) {
			t.Error("expected a search trigger and versioned index on every docs page")
		}
	}
	if strings.Contains(read("index.html"), "search.json") {
		t.Error("leaked docs search into the extension directory")
	}
	if err := generateSite(idx, root, "", ""); err == nil {
		t.Fatal("removed docs when input was missing")
	}
	for _, bad := range []string{"api/quack.md#missing", "gone.md", "../outside.md", "javascript:alert(1)"} {
		write("start.md", "# Test\n\n[broken]("+bad+")")
		if err := generateSite(idx, root, "", docs); err == nil || !strings.Contains(err.Error(), "broken link") {
			t.Errorf("link %q: %v", bad, err)
		}
		if read("docs/start/index.html") != start {
			t.Error("removed valid docs before checking new links")
		}
	}
	write("start.md", "# New version\n")
	write("README.md", "# Guide\n\n## Read\n\n- [Start](start.md)\n")
	if _, err := readDocs(docs); err == nil {
		t.Fatal("missing navigation entry passed")
	}
	if err := os.Remove(filepath.Join(docs, "api", "quack.md")); err != nil {
		t.Fatal(err)
	}
	if err := generateSite(idx, root, "", docs); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "extensions/docs/api/quack/index.html")); !os.IsNotExist(err) {
		t.Fatal("stale guide survived rebuild")
	}
	if strings.Contains(read("docs/search.json"), "documents.edit") || strings.Contains(read("docs/index.html"), asset) {
		t.Error("stale search index survived rebuild")
	}
}

func TestReleasedHandbook(t *testing.T) {
	root := directoryRoot(t)
	docs := filepath.Join("..", "..", "docs", "user")
	if err := generateHandbook(root, docs, "v1.2.3"); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, "docs", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	split := read("split/index.html")
	for _, want := range []string{`href="/docs/"`, `href="/docs/split/" aria-current="page"`, `src="/docs/images/split.png"`, `data-index="/docs/search.json?v=`, `href="https://github.com/QuackEditor/Quack/blob/v1.2.3/docs/user/split.md"`, `src="/docs/docs.js?v=`} {
		if !strings.Contains(split, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.HasPrefix(read("images/split.png"), "\x89PNG") || !strings.Contains(read("search.json"), `"URL":"/docs/split/"`) {
		t.Fatal("missing screenshot or search entry")
	}
	for _, anchor := range []string{"macos", "windows", "linux", "freebsd", "openbsd", "netbsd", "unix-install"} {
		if !strings.Contains(read("install/index.html"), `id="`+anchor+`"`) {
			t.Errorf("missing download link target %s", anchor)
		}
	}
	// Scheduled registry refreshes must leave the published revision alone.
	if err := generateSite(&registry.Index{Format: 1}, root, "", ""); err != nil {
		t.Fatal(err)
	}
	if read("split/index.html") != split {
		t.Fatal("directory changed released docs")
	}
	stale := filepath.Join(root, "docs", "old.html")
	if err := os.WriteFile(stale, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := generateHandbook(root, docs, "v1.2.4"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("old page survived release")
	}
	if !strings.Contains(read("split/index.html"), "/blob/v1.2.4/") {
		t.Fatal("stale revision")
	}
}

func TestHandbookImageValidation(t *testing.T) {
	dir := t.TempDir()
	for _, image := range []string{"![Missing](images/no.png)", "![Outside](../preview.png)", "![Remote](https://example.com/image.png)"} {
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hello\n\n"+image), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := readCollection(dir, "/docs/", ""); err == nil {
			t.Errorf("accepted %s", image)
		}
	}
}
