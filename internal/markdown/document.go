package markdown

import (
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/registry"
)

// Only Markdown links and explicit autolinks (<https://...>) are clickable.
var readmeParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList)).Parser()

type document struct {
	src   []byte
	base  *url.URL
	lines markup.Document
}

func Readme(e registry.Entry) markup.Document {
	if e.ReadmeMarkdown == "" {
		return e.PlainReadmeLines()
	}
	var base *url.URL
	if registry.ValidURL(e.Repository) && registry.ValidCommit(e.Commit) {
		base, _ = url.Parse(e.WebURL() + "/blob/" + e.Commit + "/")
	}
	return blocks(e.ReadmeMarkdown, base, readmeParser)
}

// Pages retain GFM autolinks but have no repository against which to
// resolve relative destinations.
func Page(source string) markup.Document {
	return blocks(source, nil, gfmParser)
}

func blocks(source string, base *url.URL, p parser.Parser) markup.Document {
	d := document{src: []byte(strings.ReplaceAll(source, "\r\n", "\n")), base: base, lines: markup.Document{}}
	root := p.Parse(text.NewReader(d.src))
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		start := len(d.lines)
		if start > 0 {
			d.lines = append(d.lines, markup.Block{Kind: "space"})
		}
		before := len(d.lines)
		d.block(n, "paragraph", 0)
		if len(d.lines) == before {
			d.lines = d.lines[:start]
		}
	}
	return d.lines
}

func (d *document) inlines(block ast.Node) []markup.Span {
	var parts []markup.Span
	inlines(block, d.src, d.base, func(value string, run lspbridge.HoverRun) {
		if run.URL != "" && !registry.WebLink(run.URL) {
			run.URL = ""
		}
		parts = append(parts, markup.Span{Text: registry.CleanReadmeText(value), Style: run.Style, URL: run.URL})
	})
	return parts
}

func (d *document) block(n ast.Node, kind string, depth int) {
	line := markup.Block{Kind: kind}
	switch v := n.(type) {
	case *ast.Heading:
		switch v.Level {
		case 1:
			line.Kind = "heading"
		case 2:
			line.Kind = "subheading"
		default:
			line.Kind = "minor"
		}
		line.Parts = d.inlines(v)
	case *ast.Paragraph, *ast.TextBlock:
		line.Parts = d.inlines(n)
		if len(line.Parts) == 0 {
			return
		}
	case *ast.Blockquote:
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			d.block(child, "quote", depth)
		}
		return
	case *ast.ThematicBreak:
		line.Kind = "rule"
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		code := strings.TrimSuffix(string(n.Lines().Value(d.src)), "\n")
		line.Kind = "code"
		if fence, ok := n.(*ast.FencedCodeBlock); ok {
			line.Language = string(fence.Language(d.src))
		}
		line.Parts = []markup.Span{{Text: registry.CleanReadmeText(strings.ReplaceAll(code, "\t", "    "))}}
	case *ast.List:
		number := v.Start
		first := len(d.lines)
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			for child := item.FirstChild(); child != nil; child = child.NextSibling() {
				if child.Kind() != ast.KindTextBlock && child.Kind() != ast.KindParagraph {
					d.block(child, "paragraph", depth+1)
					continue
				}
				line := markup.Block{Kind: "item", Depth: depth, Parts: d.inlines(child), Ordered: v.IsOrdered(), Number: number}
				i := len(d.lines)
				line.First = i == first || d.lines[i-1].Kind != "item" || d.lines[i-1].Ordered != line.Ordered
				line.Last = true
				if !line.First {
					d.lines[i-1].Last = false
				}
				d.lines = append(d.lines, line)
			}
			number++
		}
		return
	case *ext.Table:
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			l := markup.Block{Kind: "table", First: row.Kind() == ext.KindTableHeader, Last: row.NextSibling() == nil}
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				l.Cells = append(l.Cells, d.inlines(cell))
			}
			d.lines = append(d.lines, l)
		}
		return
	default:
		return
	}
	d.lines = append(d.lines, line)
}
