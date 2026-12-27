package main

import (
	"os"
	"path/filepath"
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
	write("api/quack.md", "# Quack\n\n[Home](../README.md)\n\n## documents\n\n### documents.edit\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n### documents.edit\n")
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
}
