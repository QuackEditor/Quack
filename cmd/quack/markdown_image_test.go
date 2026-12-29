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
