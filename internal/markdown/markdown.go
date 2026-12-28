// Package markdown parses rich documents and compact hover content in the
// helpers. The editor itself does not include the parser.
package markdown

import (
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"

	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/registry"
)

var gfmParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// Walk only inline nodes here. Every consumer gets block structure from
// document.block, including hovers with a mixture of code and prose.
func (d *document) inlines(block ast.Node) []markup.Span {
	var parts []markup.Span
	newline := false
	var visit func(ast.Node, markup.Span)
	visit = func(n ast.Node, span markup.Span) {
		write := func(value string) {
			if value == "" {
				return
			}
			if newline {
				parts = append(parts, markup.Span{Text: "\n"})
				newline = false
			}
			span.Text = registry.CleanReadmeText(strings.ReplaceAll(value, "\t", "    "))
			parts = append(parts, span)
		}
		switch v := n.(type) {
		case *ast.Text:
			b := v.Segment.Value(d.src)
			if span.Code() {
				write(strings.ReplaceAll(string(b), "\n", " "))
			} else {
				write(markdownText(b))
				if v.HardLineBreak() {
					newline = true
				} else if v.SoftLineBreak() {
					write(" ")
				}
			}
		case *ast.String:
			write(string(v.Value))
		case *ast.CodeSpan:
			span.Style |= markup.InlineCode
		case *ast.Emphasis:
			if v.Level == 2 {
				span.Style |= markup.Strong
			} else {
				span.Style |= markup.Emphasis
			}
		case *ast.Link:
			span.URL = d.link(v.Destination)
		case *ast.AutoLink:
			span.URL = d.link(v.URL(d.src))
			write(string(v.Label(d.src)))
		case *ast.RawHTML:
			if tag := strings.ToLower(string(v.Segments.Value(d.src))); tag == "<br>" || tag == "<br/>" || tag == "<br />" {
				newline = true
			}
		case *ext.Strikethrough:
			span.Style |= markup.Strike
		case *ext.TaskCheckBox:
			if v.IsChecked {
				write("☑ ")
			} else {
				write("☐ ")
			}
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child, span)
		}
	}
	visit(block, markup.Span{})
	return parts
}

func markdownText(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

func (d *document) link(dest []byte) string {
	raw := markdownText(dest)
	u, err := url.Parse(raw)
	if err == nil && d.base != nil && !u.IsAbs() && u.Host == "" && u.Path != "" && !strings.HasPrefix(u.Path, "/") {
		target := d.base.ResolveReference(u)
		if strings.HasPrefix(target.Path, d.base.Path) {
			u, raw = target, target.String()
		}
	}
	if !registry.WebLink(raw) {
		return ""
	}
	return raw
}
