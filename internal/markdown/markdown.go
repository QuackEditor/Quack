// Package markdown parses rich documents and compact hover content in the
// helpers. The editor itself does not include the parser.
package markdown

import (
	"bytes"
	"encoding/xml"
	"io"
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
		case *ast.Image:
			var alt strings.Builder
			for _, part := range d.inlines(v) {
				alt.WriteString(part.Text)
			}
			span.Image = d.image(markdownText(v.Destination))
			if alt.Len() == 0 && span.Image != "" {
				write("[image]")
			} else {
				write(alt.String())
			}
			return
		case *ast.Link:
			span.URL = d.link(v.Destination)
		case *ast.AutoLink:
			span.URL = d.link(v.URL(d.src))
			write(string(v.Label(d.src)))
		case *ast.RawHTML:
			raw := v.Segments.Value(d.src)
			if images := d.htmlImages(raw); len(images) == 1 {
				span.Image = images[0].Image
				write(images[0].Text)
			} else if tag := strings.ToLower(string(raw)); tag == "<br>" || tag == "<br/>" || tag == "<br />" {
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
	for child := block.FirstChild(); child != nil; child = child.NextSibling() {
		visit(child, markup.Span{})
	}
	return parts
}

// Some READMEs use standalone img tags to specify a display width.
// Accept only a sequence of images. Never pass through HTML or attributes.
func (d *document) htmlImages(raw []byte) []markup.Span {
	raw = bytes.TrimSpace(raw)
	if !d.readme || len(raw) < 4 || !bytes.EqualFold(raw[:4], []byte("<img")) {
		return nil
	}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	var images []markup.Span
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			return images
		}
		if err != nil {
			return nil
		}
		switch v := token.(type) {
		case xml.CharData:
			if len(bytes.TrimSpace(v)) != 0 {
				return nil
			}
		case xml.EndElement:
			if !strings.EqualFold(v.Name.Local, "img") {
				return nil
			}
		case xml.StartElement:
			if v.Name.Space != "" || !strings.EqualFold(v.Name.Local, "img") {
				return nil
			}
			var part markup.Span
			for _, attr := range v.Attr {
				switch strings.ToLower(attr.Name.Local) {
				case "src":
					part.Image = d.image(attr.Value)
				case "alt":
					part.Text = registry.CleanReadmeText(attr.Value)
				}
			}
			if part.Image == "" {
				continue
			}
			if part.Text == "" {
				part.Text = "[image]"
			}
			images = append(images, part)
		default:
			return nil
		}
	}
}

func (d *document) image(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.User != nil || strings.Contains(raw, "\\") {
		return ""
	}
	if u.IsAbs() {
		if u.Scheme == "https" && registry.WebLink(raw) {
			return raw
		}
		return ""
	}
	if u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") {
		return ""
	}
	if !d.readme {
		return raw
	}
	if d.raw == nil {
		return ""
	}
	// Resolve decoded path segments against the pinned raw file tree.
	u.RawPath = ""
	target := d.raw.ResolveReference(u)
	if !strings.HasPrefix(target.Path, d.raw.Path) {
		return ""
	}
	return target.String()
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
