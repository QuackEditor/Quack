package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"qe/internal/lspbridge"
)

var hoverMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// LSP accepts MarkupContent, a legacy MarkedString, or an array of
// MarkedStrings. Plain text and language-tagged snippets are literal.
func hover(result json.RawMessage, language string) (lspbridge.HoverContent, error) {
	var h struct{ Contents any }
	var w hoverWriter
	if err := json.Unmarshal(result, &h); err != nil {
		return w.content, err
	}
	parts, ok := h.Contents.([]any)
	if !ok {
		parts = []any{h.Contents}
	}
	for _, part := range parts {
		value, _ := part.(string)
		var kind, lang string
		if m, ok := part.(map[string]any); ok {
			value, _ = m["value"].(string)
			kind, _ = m["kind"].(string)
			lang, _ = m["language"].(string)
		}
		if value == "" {
			continue
		}
		value = strings.ReplaceAll(value, "\r\n", "\n")
		w.newline = true
		switch {
		case kind == "plaintext":
			w.write(strings.TrimRight(value, "\n"), lspbridge.HoverRun{})
		case lang != "":
			w.code(value, lang, lspbridge.HoverRun{})
		default:
			source := []byte(value)
			w.node(hoverMarkdown.Parser().Parse(text.NewReader(source)), source, lspbridge.HoverRun{}, 0)
		}
	}
	w.content.Hover = w.text.String()
	if w.content.MDN == "" && len(w.content.Runs) > 0 {
		run := w.content.Runs[0]
		if run.Start == 0 && run.Style&lspbridge.CodeBlock != 0 {
			switch language {
			case "typescript", "typescriptreact", "javascript", "javascriptreact":
				w.content.MDN = jsReference(w.content.Hover[:run.End])
			}
		}
	}
	return w.content, nil
}

type hoverWriter struct {
	text    strings.Builder
	content lspbridge.HoverContent
	newline bool
}

func (w *hoverWriter) write(value string, run lspbridge.HoverRun) {
	if value == "" {
		return
	}
	if w.newline && w.text.Len() > 0 {
		w.text.WriteByte('\n')
	}
	w.newline = false
	run.Start = w.text.Len()
	w.text.WriteString(strings.ReplaceAll(value, "\t", "    "))
	run.End = w.text.Len()
	if run.Style != 0 || run.URL != "" {
		w.content.Runs = append(w.content.Runs, run)
	}
}

func (w *hoverWriter) code(value, language string, run lspbridge.HoverRun) {
	run.Style |= lspbridge.CodeBlock
	run.Language = language
	w.write(strings.TrimSuffix(value, "\n"), run)
}

func markdownText(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

func (w *hoverWriter) link(dest []byte) string {
	raw := markdownText(dest)
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	if w.content.MDN == "" && u.Scheme == "https" && strings.EqualFold(u.Host, "developer.mozilla.org") {
		w.content.MDN = raw
	}
	return raw
}

// Flatten the parsed document into inert, styled text. Raw HTML is never
// rendered and images contribute only their alternative text.
func (w *hoverWriter) node(n ast.Node, src []byte, run lspbridge.HoverRun, depth int) {
	if n.Type() == ast.TypeBlock && n.PreviousSibling() != nil {
		w.newline = true
	}
	switch v := n.(type) {
	case *ast.Text:
		b := v.Segment.Value(src)
		if run.Style&lspbridge.InlineCode != 0 {
			w.write(strings.ReplaceAll(string(b), "\n", " "), run)
		} else {
			w.write(markdownText(b), run)
			if v.HardLineBreak() {
				w.newline = true
			} else if v.SoftLineBreak() {
				w.write(" ", run)
			}
		}
	case *ast.String:
		w.write(string(v.Value), run)
	case *ast.FencedCodeBlock:
		w.code(string(v.Lines().Value(src)), string(v.Language(src)), run)
	case *ast.CodeBlock:
		w.code(string(v.Lines().Value(src)), "", run)
	case *ast.CodeSpan:
		run.Style |= lspbridge.InlineCode
	case *ast.Emphasis:
		if v.Level == 2 {
			run.Style |= lspbridge.Strong
		} else {
			run.Style |= lspbridge.Emphasis
		}
	case *ast.Heading:
		run.Style |= lspbridge.Heading | lspbridge.Strong
	case *ast.Blockquote:
		run.Style |= lspbridge.Quote
	case *ast.ThematicBreak:
		run.Style |= lspbridge.Rule
		w.write("—", run)
	case *ast.List:
		number := v.Start
		for item := v.FirstChild(); item != nil; item = item.NextSibling() {
			marker := "• "
			if v.IsOrdered() {
				marker = fmt.Sprintf("%d. ", number)
				number++
			}
			w.newline = true
			w.write(strings.Repeat("  ", min(depth, 12))+marker, run)
			for child := item.FirstChild(); child != nil; child = child.NextSibling() {
				w.node(child, src, run, depth+1)
			}
		}
		return
	case *ast.Link:
		run.URL = w.link(v.Destination)
		// TypeScript's standalone reference goes in the sticky header.
		if run.URL != "" && run.URL == w.content.MDN && w.text.Len() > 0 && v.PreviousSibling() == nil && v.NextSibling() == nil && string(v.Text(src)) == "MDN Reference" {
			return
		}
	case *ast.AutoLink:
		run.URL = w.link(v.URL(src))
		w.write(string(v.Label(src)), run)
	case *ast.RawHTML:
		if tag := strings.ToLower(string(v.Segments.Value(src))); tag == "<br>" || tag == "<br/>" || tag == "<br />" {
			w.newline = true
		}
	case *ext.Strikethrough:
		run.Style |= lspbridge.Strike
	case *ext.TableHeader:
		run.Style |= lspbridge.Strong
	case *ext.TableCell:
		if v.PreviousSibling() != nil {
			w.newline = false
			w.write("  │  ", run)
		}
	case *ext.TaskCheckBox:
		if v.IsChecked {
			w.write("☑ ", run)
		} else {
			w.write("☐ ", run)
		}
	}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		w.node(child, src, run, depth)
	}
}
