package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/registry"
)

func directoryRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for path, value := range map[string]string{"index.html": `<nav aria-label="Project and appearance"><a href="/extensions/">Old</a><a href="https://github.com/QuackEditor/Quack">GitHub</a><button id="support-open">Support</button><div id="themes" popover></div></nav><dialog id="support">Current campaign</dialog>`, "robots.txt": "User-agent: *\n"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDirectory(t *testing.T) {
	root := directoryRoot(t)
	e := registry.Entry{ID: "duck.pond", Name: "Pond", Author: "Duck", Repository: "https://git.test/pond.git", Commit: strings.Repeat("a", 40), Version: "1.0.0", API: 1, Readme: "<script>alert(1)</script>", Categories: []string{"Git"}, Screenshots: []string{strings.Repeat("b", 64)}}
	hi := strings.Repeat("c", 64)
	e.Screenshots2x = map[string]string{e.Screenshots[0]: hi}
	e.Screenshots = append(e.Screenshots, strings.Repeat("d", 64))
	idx := registry.Index{Format: 1, Extensions: []registry.Entry{e}}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for range 2 {
		if err := generateSite(&idx, root, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	detail := read("extensions/duck.pond/index.html")
	for _, html := range []string{detail, read("extensions/index.html")} {
		for _, want := range []string{`<canvas aria-hidden="true"`, `/extensions/pond.js?v=`, `type="module"`, `id="support-open"`, `id="themes"`, `<dialog id="support">Current campaign</dialog>`, ">GitHub</a>", `href="/themes/"`} {
			if strings.Count(html, want) != 1 {
				t.Errorf("missing or duplicate %s", want)
			}
		}
		if strings.Contains(html, ">Old</a>") || strings.Contains(html, `aria-label="Quack Extensions"`) {
			t.Fatal("included homepage self-link")
		}
	}
	if strings.Contains(detail, "<script>alert") || strings.Contains(detail, "ZgotmplZ") {
		t.Fatal("unsafe or blocked markup")
	}
	if strings.Contains(detail, e.Screenshots[0]+".png") || !strings.Contains(detail, `id="screenshot"`) ||
		strings.Count(detail, hi+".png") != 2 || strings.Count(detail, e.Screenshots[1]+".png") != 2 {
		t.Fatal("expected 2x source and full-size link only for the first screenshot")
	}
	_, panel, _ := strings.Cut(detail, `<div class="panel">`)
	heading, _, _ := strings.Cut(panel, `<div class="resources">`)
	index := read("extensions/index.html")
	if !strings.Contains(index, "<h1>Extensions</h1>") || !strings.Contains(detail, `<a href="/extensions/">← Back</a>`) {
		t.Fatal("unexpected directory heading or back link")
	}
	if !strings.Contains(index, "Duck · v1.0.0</div>") || strings.Contains(index, "API 1") || !strings.Contains(heading, "Duck · v1.0.0 · duck.pond") || !strings.Contains(heading, "0 stars · API 1") {
		t.Fatal("incorrect listing or detail metadata")
	}
	if !strings.Contains(heading, "<h1>Pond</h1>") || !strings.Contains(heading, "Install in Quack") {
		t.Fatal("missing install action in heading")
	}
	for _, field := range []string{"commit", "git-install"} {
		if !strings.Contains(detail, `aria-controls="`+field+`" aria-expanded="false"`) ||
			!strings.Contains(detail, `id="`+field+`"`) {
			t.Errorf("missing disclosure for %s", field)
		}
	}
	if strings.Count(detail, `aria-label="Copy `) != 2 || strings.Contains(detail, ">Copy URL<") {
		t.Fatal("expected labeled copy icons for the commit and Git URL")
	}
	for _, want := range []string{"&lt;script&gt;", "quack://extensions/install?", e.Commit, e.Repository, "directory.js?v=", "directory.css?v=", "/images/" + hi + ".png", "https://quackeditor.com/extensions/duck.pond/"} {
		if !strings.Contains(detail, want) {
			t.Error("missing", want)
		}
	}
	if strings.Count(read("index.html"), "href=\"/extensions/\"") != 1 || strings.Count(read("robots.txt"), "extensions/sitemap.xml") != 1 || !strings.Contains(read("extensions/index.html"), "<option>Git</option>") {
		t.Fatal("missing or duplicate navigation")
	}
	home := read("index.html")
	if strings.Contains(home, ">Old<") || strings.Count(home, `id="extensions-icon"`) != 1 || !strings.Contains(home, `rotate(-45)" stroke="var(--teal)"`) ||
		strings.Count(home, `href="/themes/"`) != 1 || strings.Index(home, "GitHub") > strings.Index(home, "/extensions/") ||
		strings.Index(home, "/extensions/") > strings.Index(home, "/themes/") || strings.Index(home, "/themes/") > strings.Index(home, "Support") {
		t.Fatal("expected GitHub, Extensions, Themes, then Support")
	}
	gallery := read("themes/index.html")
	for _, want := range []string{">GitHub</a>", `id="support-open"`, `id="themes"`, `<dialog id="support">Current campaign</dialog>`} {
		if strings.Count(gallery, want) != 1 {
			t.Errorf("missing or duplicate gallery control %s", want)
		}
	}
	if !strings.Contains(gallery, `id="extensions-icon"`) || !strings.Contains(gallery, `href="/style.css"`) ||
		!strings.Contains(read("themes/gallery.js"), `from '/pond.js'`) || read("themes/fonts/FiraCode.woff2") == "" {
		t.Fatal("missing gallery assets or shared navigation")
	}
	idx.Extensions[0].ReadmeMarkdown = "# Pond\n\n## Install\n\n### Setup\n\nRead [docs](src/main.ts).\n\n3. First\n4. Second\n\n<script>alert(1)</script>"
	if err := generateSite(&idx, root, "", ""); err != nil {
		t.Fatal(err)
	}
	html := read("extensions/duck.pond/index.html")
	for _, want := range []string{"<h2>Pond</h2>", "<h3>Install</h3>", "<h4>Setup</h4>", e.WebURL() + "/blob/" + e.Commit + "/src/main.ts", `<ol start="3">`, "<li>Second</li>"} {
		if !strings.Contains(html, want) {
			t.Error("missing", want)
		}
	}
	if strings.Contains(html, "alert(1)") {
		t.Fatal("included HTML or legacy content")
	}
	idx.Extensions[0].ScreenshotPaths = []string{"some/pond.png", "duck.png"}
	idx.Extensions[0].ReadmeMarkdown = "![Pond](some/pond.png)\n\n<img width=\"1100\" src=\"duck.png\" alt=\"Duck &amp; pond\" onerror=\"alert(1)\">"
	if err := generateSite(&idx, root, "", ""); err != nil {
		t.Fatal(err)
	}
	html = read("extensions/duck.pond/index.html")
	_, body, _ := strings.Cut(html, `<section class="readme"`)
	if !strings.Contains(html, `<div class="gallery">`) || strings.Count(html, `class="shot"`) != 2 || !strings.Contains(html, "<h2>Screenshots</h2>") || strings.Contains(html, "onerror") || !strings.Contains(html, `id="screenshot"`) ||
		!strings.Contains(body, `alt="Duck &amp; pond"`) || strings.Count(body, `class="preview"`) != 2 {
		t.Fatal("missing inline screenshot, missing gallery or unsafe HTML", body)
	}
	for _, hash := range []string{hi, e.Screenshots[1]} {
		if strings.Count(body, `src="/extensions/images/`+hash+`.png"`) != 1 {
			t.Fatal("expected one inline image", hash)
		}
	}
	idx.Extensions = nil
	if err := generateSite(&idx, root, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "extensions", e.ID)); !os.IsNotExist(err) || strings.Contains(read("extensions/sitemap.xml"), e.ID) {
		t.Fatal("delisted page survived")
	}
}

func TestDirectorySharing(t *testing.T) {
	root := directoryRoot(t)
	icon := image.NewRGBA(image.Rect(0, 0, 1, 1))
	icon.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, icon); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(buf.Bytes())
	}))
	defer server.Close()
	e := registry.Entry{
		ID: "duck.tools", Name: "Tools & Tests", Description: `Test "</script>" safely.`,
		Icon: fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())), Commit: strings.Repeat("a", 40), Version: "1.2.3",
	}
	other := registry.Entry{ID: "duck.other", Name: strings.Repeat("W", 40), Commit: e.Commit}
	idx := registry.Index{Format: 1, Extensions: []registry.Entry{e, other}}
	if err := generateSite(&idx, root, server.URL, ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"themes", "extensions", "extensions/" + e.ID, "extensions/" + other.ID} {
		dir := filepath.Join(root, path)
		b, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		html := string(b)
		data, err := os.ReadFile(filepath.Join(dir, "share.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds() != image.Rect(0, 0, 1200, 630) {
			t.Fatalf("%s: expected a 1200x630 share image, got error %v", path, err)
		}
		url := "https://quackeditor.com/" + path + "/"
		share := fmt.Sprintf("%sshare.jpg?v=%.8x", url, sha256.Sum256(data))
		for _, want := range []string{
			`rel="canonical" href="` + url + `"`, `property="og:url" content="` + url + `"`,
			`property="og:image" content="` + share + `"`, `name="twitter:image" content="` + share + `"`,
			`name="twitter:card" content="summary_large_image"`, `property="og:image:alt"`, `name="twitter:image:alt"`,
			`property="og:image:width" content="1200"`, `property="og:image:height" content="630"`,
		} {
			if strings.Count(html, want) != 1 {
				t.Errorf("%s: missing or duplicate %s", path, want)
			}
		}
		_, rest, _ := strings.Cut(html, `<script type="application/ld+json">`)
		raw, _, _ := strings.Cut(rest, "</script>")
		var metadata map[string]any
		if err := json.Unmarshal([]byte(raw), &metadata); err != nil || metadata["url"] != url || metadata["image"] != share {
			t.Fatalf("%s: invalid structured data %s", path, raw)
		}
		switch path {
		case "themes":
			if metadata["@type"] != "CollectionPage" || metadata["name"] != "Quack Themes" ||
				!strings.Contains(html, `property="og:title" content="Quack Themes"`) ||
				!strings.Contains(html, `name="twitter:title" content="Quack Themes"`) {
				t.Error("missing theme gallery metadata")
			}
		case "extensions":
			if metadata["@type"] != "CollectionPage" || !strings.Contains(raw, directoryURL+e.ID+"/") {
				t.Error("directory must list extension pages")
			}
		case "extensions/" + e.ID:
			if metadata["@type"] != "SoftwareApplication" || metadata["name"] != e.Name || metadata["description"] != e.Description {
				t.Error("missing or unescaped extension metadata")
			}
			if r, g, b, _ := img.At(600, 300).RGBA(); r < 60000 || g > 5000 || b > 5000 {
				t.Error("missing red extension icon")
			}
		case "extensions/" + other.ID:
			if !strings.Contains(html, "install "+other.Name) {
				t.Error("missing fallback description")
			}
		}
	}
}

func TestReadme(t *testing.T) {
	e := registry.Entry{ReadmeMarkdown: "# Pond\n\n## Usage\n\n**Bold** and *italics* with `code` and ~~gone~~. [Docs](https://example.org/doc) [No](javascript:alert)\n\n- Item\n\n> Quote\n\n|Name|Value|\n|---|---|\n|A|`B`|\n\n```go\n<test>\n```"}
	kinds := []string{}
	var spans []markup.Span
	for _, line := range markdown.Readme(e) {
		if line.Kind != "space" {
			kinds = append(kinds, line.Kind)
		}
		if line.Kind == "table" && len(line.Cells) != 2 {
			t.Fatal(line.Cells)
		}
		spans = append(spans, line.Parts...)
	}
	if got := strings.Join(kinds, ","); got != "heading,subheading,paragraph,item,quote,table,table,code" {
		t.Fatal(got)
	}
	var bold, italic, struck, code, link bool
	for _, p := range spans {
		bold = bold || p.Bold() && p.Text == "Bold"
		italic = italic || p.Italic() && p.Text == "italics"
		struck = struck || p.Strike() && p.Text == "gone"
		code = code || p.Code() && p.Text == "code"
		if p.URL != "" {
			if p.URL != "https://example.org/doc" || p.Text != "Docs" {
				t.Fatal("unexpected link", p)
			}
			link = true
		}
	}
	if !bold || !italic || !struck || !code || !link {
		t.Fatal(spans)
	}
}

func TestThumbnail(t *testing.T) {
	var in, out bytes.Buffer
	if err := png.Encode(&in, image.NewRGBA(image.Rect(0, 0, 500, 250))); err != nil {
		t.Fatal(err)
	}
	if err := thumbnail(in.Bytes(), 128, &out); err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(&out)
	if err != nil || cfg.Width != 128 || cfg.Height != 64 {
		t.Fatal(cfg, err)
	}
}

func TestThumbnailDensity(t *testing.T) {
	for _, tc := range []struct{ width, normal, hi int }{
		{900, 900, 900}, {2200, 1100, 2200}, {3000, 1200, 2400},
	} {
		var in bytes.Buffer
		if err := png.Encode(&in, image.NewRGBA(image.Rect(0, 0, tc.width, 200))); err != nil {
			t.Fatal(err)
		}
		for limit, want := range map[int]int{registry.MaxScreenshot: tc.normal, 2 * registry.MaxScreenshot: tc.hi} {
			var out bytes.Buffer
			if err := thumbnail(in.Bytes(), limit, &out); err != nil {
				t.Fatal(err)
			}
			cfg, err := png.DecodeConfig(&out)
			if err != nil || cfg.Width != want || cfg.Height != 200*want/tc.width {
				t.Fatalf("width %d, limit %d: %+v %v", tc.width, limit, cfg, err)
			}
		}
	}
}
