package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/registry"
)

//go:embed site/* themes/index.html themes/site
var site embed.FS

const directoryURL = "https://quackeditor.com/extensions/"

type page struct {
	Title, Description, Path string
	URL, ShareURL, ShareAlt  string
	Categories               []string
	Entries                  []registry.Entry
	Detail                   *registry.Entry
	Navigation, Support      template.HTML
	HasDocs                  bool
	Doc                      *document
}

// html/template serializes this value in the JSON-LD script, including any
// quotes or HTML in names and descriptions supplied by extension authors.
func (p page) StructuredData() map[string]any {
	data := map[string]any{
		"@context": "https://schema.org", "url": p.URL,
		"description": p.Description, "image": p.ShareURL,
	}
	if p.Doc != nil {
		data["@type"] = "TechArticle"
		data["headline"] = p.Doc.Title
		return data
	}
	if e := p.Detail; e != nil {
		data["@type"] = "SoftwareApplication"
		data["name"] = e.Name
		data["applicationCategory"] = "DeveloperApplication"
		data["softwareRequirements"] = "Quack"
		data["softwareVersion"] = e.Version
		data["sameAs"] = e.WebURL()
		if e.Icon != "" {
			data["thumbnailUrl"] = directoryURL + "images/" + e.Icon + ".png"
		}
		if len(e.Categories) > 0 {
			data["keywords"] = e.Categories
		}
		return data
	}
	data["@type"] = "CollectionPage"
	data["name"] = p.Title
	if len(p.Entries) == 0 {
		return data
	}
	items := make([]map[string]any, len(p.Entries))
	for i, e := range p.Entries {
		items[i] = map[string]any{
			"@type": "ListItem", "position": i + 1,
			"name": e.Name, "url": directoryURL + e.ID + "/",
		}
	}
	data["mainEntity"] = map[string]any{"@type": "ItemList", "itemListElement": items}
	return data
}

type extensionCard struct {
	registry.Entry
	Detail bool
}

func siteTemplate(prefix string, assets map[string][]byte) (*template.Template, error) {
	// Keep the HTML and assets in sync when a browser has the previous release cached.
	for _, name := range []string{"directory.css", "directory.js", "pond.js", "docs.css", "docs.js", "book.svg"} {
		b, err := site.ReadFile("site/" + name)
		if err != nil {
			return nil, err
		}
		assets[name] = b
	}
	return template.New("directory.html").Funcs(template.FuncMap{
		"readmeLines": func(e registry.Entry) markup.Document { return e.BindReadmeImages(markdown.Readme(e)) },
		"card":        func(e registry.Entry, detail bool) extensionCard { return extensionCard{e, detail} },
		"inc":         func(i int) int { return i + 1 },
		"asset": func(name string) string {
			return fmt.Sprintf("%s%s?v=%.8x", prefix, name, sha256.Sum256(assets[name]))
		},
		"install": func(e registry.Entry) template.URL { return template.URL(e.InstallURL()) },
		"image": func(hash string) string {
			return "/extensions/images/" + hash + ".png"
		},
	}).ParseFS(site, "site/directory.html", "site/docs.html", "site/metadata.html", "themes/index.html")
}

func generateSite(idx *registry.Index, root, source, docs string) error {
	assets := make(map[string][]byte)
	tmpl, err := siteTemplate("/extensions/", assets)
	if err != nil {
		return err
	}
	categories := map[string]bool{}
	listing := page{
		Title:       "Quack Extensions",
		Description: "Find and install extensions for the Quack code editor. Browse formatters, test runners and tools for GitHub and GitLab.",
		ShareAlt:    "Quack Extensions directory showing search, categories and install buttons for Bun Tests, Go Tests and Issues & Pull Requests",
		Entries:     idx.Extensions,
	}
	pages := []page{}
	for i, e := range idx.Extensions {
		for _, c := range e.Categories {
			categories[c] = true
		}
		description := strings.TrimSpace(e.Description)
		if description == "" {
			description = "View the source and install " + e.Name + " in the Quack code editor."
		}
		pages = append(pages, page{
			Title:       e.Name + " · Quack Extensions",
			Description: description,
			Path:        e.ID + "/",
			Detail:      &idx.Extensions[i],
			ShareAlt:    e.Name + " extension for the Quack code editor",
		})
	}
	listing.Categories = slices.Sorted(maps.Keys(categories))
	pages = append(pages, listing)
	if docs != "" {
		guides, err := readDocs(docs)
		if err != nil {
			return err
		}
		var index []docResult
		for _, d := range guides {
			index = append(index, d.Search...)
			pages = append(pages, page{
				Title: d.Title + " · Quack Extension Docs", Description: d.Description,
				Path: strings.TrimPrefix(d.URL, "/extensions/"), Doc: d, ShareAlt: listing.ShareAlt,
			})
		}
		assets["docs/search.json"], err = json.Marshal(index)
		if err != nil {
			return err
		}
	} else if _, err := os.Stat(filepath.Join(root, "extensions", "docs")); err == nil {
		return fmt.Errorf("supply the extensions docs folder to rebuild this site")
	}
	home, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		return err
	}
	navigation, support, err := siteNavigation(root, home, tmpl, true)
	if err != nil {
		return err
	}
	if err := writeGallery(filepath.Join(root, "themes"), tmpl, navigation, support); err != nil {
		return err
	}
	var themesLink strings.Builder
	if err := tmpl.ExecuteTemplate(&themesLink, "themes-link", nil); err != nil {
		return err
	}
	navigation = template.HTML(strings.Replace(string(navigation), "</a>", "</a>"+themesLink.String(), 1))
	// Only this generated subtree is replaced, including any removed listings.
	dir := filepath.Join(root, "extensions")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if source != "" {
		if err := mirrorImages(idx, source, filepath.Join(dir, "images")); err != nil {
			return err
		}
	}
	var sitemap strings.Builder
	sitemap.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
`)
	for _, p := range pages {
		p.URL = directoryURL + p.Path
		p.Navigation, p.Support = navigation, support
		p.HasDocs = docs != ""
		path := filepath.Join(dir, p.Path)
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
		if p.Doc != nil {
			p.ShareURL = directoryURL + "share.jpg"
		} else if err := p.writeShareImage(dir, source != ""); err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, p); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(path, "index.html"), buf.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sitemap, "  <url><loc>%s</loc></url>\n", p.URL)
	}
	for name, b := range assets {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
			return err
		}
	}
	sitemap.WriteString("</urlset>\n")
	if err := os.WriteFile(filepath.Join(dir, "sitemap.xml"), []byte(sitemap.String()), 0644); err != nil {
		return err
	}
	robots := filepath.Join(root, "robots.txt")
	b, err := os.ReadFile(robots)
	if err != nil {
		return err
	}
	const line = "Sitemap: https://quackeditor.com/extensions/sitemap.xml"
	if !bytes.Contains(b, []byte(line)) {
		return os.WriteFile(robots, []byte(strings.TrimRight(string(b), "\n")+"\n"+line+"\n"), 0644)
	}
	return nil
}

// The gallery shares the Extensions icon with the homepage. Its catalog is
// built from the same registry.json after the directory has been written.
func writeGallery(dir string, tmpl *template.Template, navigation, support template.HTML) error {
	// Insert the gallery controls after GitHub, before Support and the theme picker.
	var controls, html bytes.Buffer
	if err := tmpl.ExecuteTemplate(&controls, "gallery-controls", nil); err != nil {
		return err
	}
	menu := strings.Replace(string(navigation), "</a>", "</a>"+controls.String(), 1)
	assets, err := fs.Sub(site, "themes/site")
	if err != nil {
		return err
	}
	share, err := fs.ReadFile(assets, "share.jpg")
	if err != nil {
		return err
	}
	const galleryURL = "https://quackeditor.com/themes/"
	gallery := page{
		Title:       "Quack Themes",
		Description: "Preview light and dark themes for the Quack code editor. Compare up to three themes side by side and save your favorites.",
		URL:         galleryURL,
		ShareURL:    shareImageURL(galleryURL, share),
		ShareAlt:    "Quack Themes showing the same Go code in Nord, Gruvbox Light and Monokai",
		Navigation:  template.HTML(menu),
		Support:     support,
	}
	if err := tmpl.ExecuteTemplate(&html, "index.html", gallery); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.CopyFS(dir, assets); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.html"), html.Bytes(), 0644)
}

// Replace the generated links on existing sites as well as fresh checkouts.
// Keep the surrounding hand-written homepage markup intact.
// Reuse the trusted homepage controls and current support campaign. No registry
// or extension content is ever converted to template.HTML.
func siteNavigation(root string, home []byte, tmpl *template.Template, update bool) (template.HTML, template.HTML, error) {
	const nav = `<nav aria-label="Project and appearance">`
	before, rest, ok := strings.Cut(string(home), nav)
	menu, after, end := strings.Cut(rest, "</nav>")
	if !ok || !end {
		return "", "", fmt.Errorf("homepage navigation not found")
	}
	link := regexp.MustCompile(`(?s)\s*<a href="/(?:extensions|themes)/"[^>]*>.*?</a>`)
	menu = link.ReplaceAllString(menu, "")
	const github = `<a href="https://github.com/QuackEditor/Quack"`
	start := strings.Index(menu, github)
	if start < 0 {
		return "", "", fmt.Errorf("homepage GitHub link not found")
	}
	source, next, ok := strings.Cut(menu[start:], "</a>")
	if !ok {
		return "", "", fmt.Errorf("incomplete GitHub link")
	}
	var links strings.Builder
	if err := tmpl.ExecuteTemplate(&links, "navigation", nil); err != nil {
		return "", "", err
	}
	withLinks := menu[:start] + source + "</a>" + links.String() + next
	const dialog = `<dialog id="support"`
	_, rest, ok = strings.Cut(after, dialog)
	support, _, end := strings.Cut(rest, "</dialog>")
	if !ok || !end {
		return "", "", fmt.Errorf("homepage support dialog not found")
	}
	var err error
	if update {
		updated := before + nav + withLinks + "</nav>" + after
		if updated != string(home) {
			err = os.WriteFile(filepath.Join(root, "index.html"), []byte(updated), 0644)
		}
	} else {
		menu = withLinks
	}
	return template.HTML(nav + menu + "</nav>"), template.HTML(dialog + support + "</dialog>"), err
}
