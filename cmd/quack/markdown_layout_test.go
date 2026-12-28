package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	md "github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/registry"
)

func TestMarkdownPageLayout(t *testing.T) {
	const source = "# Ducks\n\n## Species\n\nA **short** paragraph.\n\n|Name|Habitat|\n|---|---|\n|Mallard|[a very long link to a description of a pond](https://example.org/)|\n\n~~~go\nvar x = 1\n~~~"
	for _, width := range []int{210, 340, 820} {
		a := settingsApp(1000)
		a.settings = nil
		a.w = a.Width + width + 2*hoverPadX + hoverCopyWidth
		p, err := newExtensionPage(extbridge.Page{Blocks: md.Page(source)})
		must(t, err)
		a.layoutPage(p)
		for p.measuring() {
			a.measurePage(p, time.Now())
		}
		c := &p.card
		l := c.markdown
		if l == nil || l.width != width || c.step != a.extensionPx(26) || !strings.Contains(c.text, "Mallard  │  a very long link") {
			t.Fatal(width, c.text)
		}
		listing := a.layoutMarkdown(md.Readme(registry.Entry{ReadmeMarkdown: source}), width)
		if l.height != listing.height || len(l.blocks) != 6 || !reflect.DeepEqual(l.links, listing.links) {
			t.Fatal("different page and listing layouts", width, l.height, listing.height)
		}
		for i, b := range l.blocks {
			other := listing.blocks[i]
			if b.y != other.y || b.h != other.h || len(b.pieces) != len(other.pieces) {
				t.Fatal(width, i, b, other)
			}
			for j, piece := range b.pieces {
				want := other.pieces[j]
				if piece.font != want.font || piece.box != want.box || piece.text != want.text || !strings.HasPrefix(c.text[piece.start:], piece.text) {
					t.Fatal(width, i, j, piece, want)
				}
			}
		}
		if !l.blocks[3].header || l.blocks[4].header || len(l.blocks[5].pieces[0].tokens) == 0 {
			t.Fatal("lost table or fenced code formatting")
		}
		if len(l.links) == 0 || width == 340 && len(l.links) < 2 {
			t.Fatal("expected a wrapped link", l.links)
		}
		s := a.hoverList(c)
		for i, link := range l.links {
			at, url := a.hoverHit(c, c.panel.x+hoverPadX+link.x, s.origin()+link.y+link.h/2)
			if url != "https://example.org/" || at != l.blocks[4].pieces[i+1].start {
				t.Fatal(width, link, at, url)
			}
		}
		c.selection = cursor{0, len(c.text)}
		a.drawHoverLines(c)
	}
}

func TestMarkdownPageIncremental(t *testing.T) {
	a := settingsApp(1000)
	a.settings = nil
	source := "# Heading\n\n" + strings.Repeat("long paragraph ", 8000) + "\n\n## End"
	p, err := newExtensionPage(extbridge.Page{Blocks: md.Page(source)})
	must(t, err)
	a.layoutPage(p)
	c := &p.card
	if !p.measuring() {
		t.Fatal("measured the entire page in one frame")
	}
	for p.measuring() {
		a.measurePage(p, time.Now().Add(pageBudget))
	}
	if len(c.markdown.blocks) != 3 || c.markdown.end() != len(c.text) {
		t.Fatal("lost text across frames")
	}
	c.row = 200
	at, _ := a.hoverHit(c, c.panel.x+hoverPadX, a.hoverList(c).top())
	a.w -= 200
	a.layoutPage(p)
	for p.measuring() {
		a.measurePage(p, time.Now().Add(pageBudget))
	}
	got, _ := a.hoverHit(c, c.panel.x+hoverPadX, a.hoverList(c).top())
	if got > at || at-got > 150 {
		t.Fatal("lost place after resize", at, got)
	}
}

func TestMarkdownFenceSpacing(t *testing.T) {
	a := settingsApp(1000)
	a.settings = nil
	const code = "    fmt.Println(\"a long string that spans several lines of highlighted code\")"
	for _, dpi := range []scale{1, 1.25, 1.7, 2} {
		a.scale = dpi
		f := &a.markdownFonts.code
		// Give even spaces a visible test mask, and force fractional advances.
		f.glyphs = make(map[rune]glyph)
		for r := ' '; r <= '~'; r++ {
			f.glyphs[r] = glyph{at: box{w: 6, h: 10}, advance: 7, sub: 17}
		}
		l := a.layoutMarkdown(md.Page("~~~go\n"+code+"\n~~~"), 260)
		pieces := l.blocks[0].pieces
		if len(pieces) < 3 || len(pieces[1].tokens) == 0 || pieces[1].tokens[0].color != a.green {
			t.Fatalf("string lost highlighting across a wrap: %+v", pieces)
		}
		a.full()
		a.list = nil
		a.drawMarkdown(l, 140, 60, cursor{}, 0)
		got := a.list
		a.list = nil
		var text strings.Builder
		for _, p := range pieces {
			text.WriteString(p.text)
			a.label(f, 140+p.x, 60+p.y+p.h-a.extensionPx(7), p.text, a.fg)
		}
		if text.String() != code || len(a.list) != len(code) || len(got) != len(a.list)+1 {
			t.Fatal("missing code", dpi, text.String(), len(a.list), len(got))
		}
		for i, q := range a.list {
			if got[i+1].x != q.x || got[i+1].y != q.y {
				t.Fatal("syntax coloring moved character", i, dpi, got[i+1], q)
			}
		}
	}
}
