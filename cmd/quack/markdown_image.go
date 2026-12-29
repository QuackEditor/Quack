package main

import (
	"bytes"
	"context"
	"image"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/QuackEditor/Quack/internal/httpbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/registry"
)

var markdownPageID atomic.Uint64

type markdownImage struct {
	key              registryImageKey
	root, name, hash string
	ready            bool
}

// Resolve relative paths only for local project pages with read access.
// The preview's tab path is relative to the project, even in nested folders.
func (a *app) markdownImage(l *markdownLayout, raw string, width int) *markdownImage {
	u, err := url.Parse(raw)
	if err != nil || width <= 0 {
		return nil
	}
	m := &markdownImage{}
	p := l.page
	if u.Scheme == "https" && registry.WebLink(raw) && (u.Port() == "" || u.Port() == "443") {
		if p != nil && !p.remoteImages {
			l.blocked = true
			return nil
		}
		m.key.source = "markdown:" + raw
		m.name = raw
	} else {
		if p == nil || !p.projectImages || a.session == nil || a.remote != nil || a.root == "" ||
			u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\\:") {
			return nil
		}
		base := ""
		if p.tab != nil {
			base = filepath.Dir(filepath.FromSlash(p.tab.Path))
		}
		m.root, m.name = a.root, filepath.Join(base, filepath.FromSlash(u.Path))
		if !extensionPath(m.name) {
			return nil
		}
		// Reopening a preview must also retry missing or replaced files.
		if p.imageID == "" {
			p.imageID = strconv.FormatUint(markdownPageID.Add(1), 10)
		}
		m.key.source = "local:" + p.imageID + "\x00" + m.name
	}
	m.key.size = max(1, min(2400, a.px(width)))
	return m
}

const markdownImageLimit = 8 << 20

func (m *markdownImage) load(ctx context.Context) []*image.NRGBA {
	if m.hash != "" {
		return m.tiles(readRegistryPNG(ctx, registry.Official, m.hash, 2*registry.MaxScreenshot))
	}
	var data []byte
	if m.root != "" {
		data, _ = localfile.ReadIn(m.root, m.name, markdownImageLimit)
	} else {
		data, _, _ = fetchBytes(ctx, httpbridge.Request{Kind: httpbridge.Markdown, URL: m.name, Limit: markdownImageLimit})
	}
	if data == nil {
		return nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "gif" && format != "webp") || min(cfg.Width, cfg.Height) <= 0 {
		return nil
	}
	return m.tiles(decodeBoundedImage(data, cfg, 8192))
}

func (m *markdownImage) tiles(src image.Image) []*image.NRGBA {
	if src == nil {
		return nil
	}
	edge := max(src.Bounds().Dx(), src.Bounds().Dy())
	return extensionTiles(src, min(2400, edge, edge*m.key.size/src.Bounds().Dx()))
}

func (a *app) imagesReady(l *markdownLayout) bool {
	for key := range l.waiting {
		tiles, ok := a.extensions.catalog.images[key]
		if len(tiles) > 0 {
			return true
		}
		if !ok || tiles != nil {
			delete(l.waiting, key)
		}
	}
	return false
}

// Schedule only images that have scrolled into view. Keep the alt text
// until the next layout can reserve the decoded image's natural size.
func (a *app) drawMarkdownImage(l *markdownLayout, m *markdownImage, b box) bool {
	c := &a.extensions.catalog
	c.initImages()
	tiles := c.imageTiles(m.key, m.load)
	if !m.ready {
		if _, ok := c.images[m.key]; ok && (tiles == nil || len(tiles) > 0) {
			if l.waiting == nil {
				l.waiting = make(map[registryImageKey]bool)
			}
			l.waiting[m.key] = true
		}
		return false
	}
	if len(tiles) == 0 {
		return true
	}
	a.drawImageTiles(b, m.key, tiles)
	return true
}
