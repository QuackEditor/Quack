package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	md "github.com/QuackEditor/Quack/internal/markdown"
)

func TestMarkdownImageLayout(t *testing.T) {
	a := settingsApp(1000)
	a.settings = nil
	a.root = t.TempDir()
	a.w = a.Width + 180 + 2*hoverPadX + hoverCopyWidth
	f, err := os.Create(filepath.Join(a.root, "duck pond.png"))
	must(t, err)
	must(t, png.Encode(f, image.NewRGBA(image.Rect(0, 0, 500, 250))))
	must(t, f.Close())
	p, err := newExtensionPage(extbridge.Page{Blocks: md.Page("before [![duck](../duck%20pond.png)](https://example.org) after\n\n![remote](https://example.org/pic.jpg)")})
	must(t, err)
	p.tab = &extbridge.PageTab{Path: "docs/page.md"}
	must(t, p.bindActions(&installedExtension{Manifest: &extbridge.Manifest{Permissions: extbridge.Permissions{Project: "read"}}}, nil))
	layout := func() *markdownLayout {
		a.layoutPage(p)
		for p.measuring() {
			a.measurePage(p, time.Now())
		}
		return p.card.markdown
	}
	l := layout()
	m := l.blocks[0].pieces[1].image
	if m == nil || m.ready || !l.blocked || len(p.visibleActions()) != 1 {
		t.Fatal(l, m)
	}
	c := &a.extensions.catalog
	if c.ctx != nil {
		t.Fatal("measurement started loading images")
	}
	c.initImages()
	defer c.stop()
	l.waiting = map[registryImageKey]bool{m.key: true}
	c.images[m.key] = m.load(t.Context())
	l = layout()
	b := l.blocks[0]
	pic := b.pieces[1]
	if !pic.image.ready || pic.w != 180 || pic.h != 90 || pic.y < b.pieces[0].h || b.pieces[2].y < pic.y+pic.h {
		t.Fatal(b)
	}
	at, link := a.markdownHit(l, pic.x+pic.w-1, b.y+pic.y+pic.h-1)
	if link != "https://example.org" || at != pic.start+len("duck") {
		t.Fatal(at, link)
	}
	if c.results != nil {
		t.Fatal("preview initialized registry")
	}
	for _, path := range []string{"../../outside.png", "file:///etc/passwd", "/absolute.png", "//example.org/file", "https://user@example.org/path"} {
		if a.markdownImage(l, path, 200) != nil {
			t.Fatal(path)
		}
	}
	p.remoteImages = true
	if a.markdownImage(l, "https://example.org/photo.jpg", 200) == nil {
		t.Fatal("remote opt-in ignored")
	}
	p.projectImages = false
	if a.markdownImage(l, "photo.jpg", 200) != nil {
		t.Fatal("read without permission")
	}
}

func TestMarkdownImageProjectScope(t *testing.T) {
	a := scrollApp()
	a.scale, a.root = 1, t.TempDir()
	data := avatarFixture(t)
	must(t, os.WriteFile(filepath.Join(a.root, "preview.png"), data, 0600))
	page := func(grants extbridge.Permissions) *markdownLayout {
		p := &extensionPage{tab: &extbridge.PageTab{Path: "docs/page.md"}}
		must(t, p.bindActions(&installedExtension{Manifest: &extbridge.Manifest{Permissions: grants}}, nil))
		return &markdownLayout{page: p}
	}
	const relative = "../preview.png"
	read := extbridge.Permissions{Project: "read"}
	l := page(read)
	m := a.markdownImage(l, relative, 200)
	if m == nil || m.root != a.root || m.name != "preview.png" || len(m.load(t.Context())) == 0 {
		t.Fatal("expected a local image relative to the preview tab")
	}
	if next := a.markdownImage(page(read), relative, 200); next == nil || next.key == m.key {
		t.Fatal("reopened page reused the previous preview's image cache")
	}
	if a.markdownImage(page(extbridge.Permissions{Documents: "edit"}), relative, 200) != nil {
		t.Fatal("document access granted project image access")
	}
	a.remote = &sshProject{}
	if a.markdownImage(l, relative, 200) != nil {
		t.Fatal("remote session resolved an image on the local disk")
	}
	a.remote = nil
	t.Run("outside symlink", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "preview.png")
		must(t, os.WriteFile(outside, data, 0600))
		if err := os.Symlink(outside, filepath.Join(a.root, "linked.png")); err != nil {
			t.Skip(err)
		}
		if linked := a.markdownImage(l, "../linked.png", 200); linked != nil && len(linked.load(t.Context())) != 0 {
			t.Fatal("loaded an image from outside the project")
		}
	})
}

func TestMarkdownImageOptInPerPreview(t *testing.T) {
	a := settingsApp(1000)
	a.settings = nil
	const url = "https://example.org/picture.png"
	open := func() *extensionPage {
		p, err := newExtensionPage(extbridge.Page{Title: "Preview", Blocks: md.Page("![picture](" + url + ")")})
		must(t, err)
		a.showPage(p)
		a.layoutPage(p)
		for p.measuring() {
			a.measurePage(p, time.Now())
		}
		if p.remoteImages || len(p.visibleActions()) != 1 || a.markdownImage(p.card.markdown, url, 200) != nil {
			t.Fatal("expected the preview to wait for consent")
		}
		return p
	}
	first := open()
	a.pageAction(first, 0)
	if !first.remoteImages || len(first.visibleActions()) != 0 || a.markdownImage(first.card.markdown, url, 200) == nil {
		t.Fatal("native consent action did not enable the image")
	}
	pending := open()
	current := open()
	a.pageAction(pending, 0)
	if pending.remoteImages || current.remoteImages || a.markdownImage(current.card.markdown, url, 200) != nil || a.extensions.catalog.ctx != nil {
		t.Fatal("a stale action enabled remote images")
	}
}
