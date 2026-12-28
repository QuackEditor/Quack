package main

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	md "github.com/QuackEditor/Quack/internal/markdown"
)

func TestHoverMarkdownTable(t *testing.T) {
	const source = "~~~go\nfunc City()\n~~~\n\n|Field|Type|Description|\n|---|---|---|\n|a|`int`|one<br>two|\n|population|`int`|[The latest population estimate for the region](https://example.org/)|\n\n**Done**"
	for _, width := range []int{520, 1000} {
		a := settingsApp(1000)
		a.lsp = &lspClient{}
		a.settings, a.markdownFonts = nil, nil
		a.Font, a.w, a.prefs.Minimap = 16, width, false
		h := &a.lsp.hover
		h.issues = []*lspbridge.Diagnostic{{Message: "check", Severity: lspbridge.Warning}}
		h.content = lspbridge.CompactHover(md.Page(source))
		a.updateHoverCard()
		c := h.card
		a.layoutHover(c, box{260, 100, 40, 24})
		if len(c.lines) < 7 || c.lines[1].cells[0].style != lspbridge.CodeBlock || c.step != 22 || a.markdownFonts != nil {
			t.Fatal("lost compact signature or rows", c.step, len(c.lines))
		}
		l := c.lines[2].table
		if l == nil || len(l.blocks) != 3 || !l.blocks[0].header || l.blocks[1].h != 2*c.step {
			t.Fatal("expected a header and two rows with a hard break", l)
		}
		if len(l.links) == 0 || width == 520 && len(l.links) < 2 {
			t.Fatal("expected the link to wrap in a narrow hover")
		}
		s := a.hoverList(c)
		for _, b := range l.blocks[1:] {
			column := 0
			for _, p := range b.pieces {
				if !strings.HasPrefix(c.text[p.start:], p.text) {
					t.Fatal("selection offset", p)
				}
				// Each cell starts at the top even when earlier cells wrap.
				if p.y == 0 {
					if p.x != l.blocks[0].pieces[column].x || p.font != a.hoverFace(p.style) {
						t.Fatal("column or font", column, p)
					}
					column++
				}
				if p.link != 0 {
					y := 2*c.step + b.y + p.y
					s.moveTo(y)
					at, url := a.hoverHit(c, c.panel.x+hoverPadX+p.x, s.origin()+y+c.step/2)
					if at != p.start || url != "https://example.org/" {
						t.Fatal("link hit", at, url)
					}
				}
			}
			if column != 3 {
				t.Fatal("missing cells", b)
			}
		}
		last := c.lines[len(c.lines)-1]
		if c.text[last.start:] != "Done" || last.cells[0].style != lspbridge.Strong || !strings.Contains(c.copyValue(1), "a  │  int  │  one\ntwo\npopulation") {
			t.Fatal("copy text or formatting after the table", c.text)
		}
		c.selection = cursor{0, len(c.text)}
		a.drawHoverLines(c)
	}
}

func TestHoverTableScroll(t *testing.T) {
	a := settingsApp(1000)
	a.lsp = &lspClient{}
	a.settings, a.Font = nil, 16
	h := &a.lsp.hover
	h.content = lspbridge.CompactHover(md.Page("|Key|Value|\n|---|---|\n" + strings.Repeat("|key|[value](https://example.org)|\n", hoverLineLimit+1)))
	a.updateHoverCard()
	c := h.card
	a.layoutHover(c, box{260, 100, 40, 24})
	if len(c.lines) != hoverLineLimit || c.rows != 12 || len(c.lines[0].table.blocks) != hoverLineLimit {
		t.Fatal("unbounded table", len(c.lines), c.rows)
	}
	s := a.hoverList(c)
	s.moveTo(s.limit())
	link := c.lines[0].table.links[hoverLineLimit-2]
	at, url := a.hoverHit(c, c.panel.x+hoverPadX+link.x, s.top()+s.height-1)
	if url != "https://example.org" || at != strings.Index(c.text, "value")+(hoverLineLimit-2)*len("key  │  value\n") {
		t.Fatal("scrolled link", at, url)
	}
	a.drawHoverLines(c)
}
