// Package lsphover converts language server hover results into Quack documents.
package lsphover

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/markup"
)

// Decode accepts MarkupContent, a legacy MarkedString, or an array of
// MarkedStrings. Plain text and language-tagged snippets are literal.
func Decode(result json.RawMessage, language string) (markup.Document, error) {
	var h struct{ Contents any }
	if err := json.Unmarshal(result, &h); err != nil {
		return nil, err
	}
	parts, ok := h.Contents.([]any)
	if !ok {
		parts = []any{h.Contents}
	}
	var doc markup.Document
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
		if kind != "plaintext" && lang == "" {
			doc = append(doc, markdown.Page(value)...)
			continue
		}
		value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\t", "    ")
		if kind == "plaintext" {
			kind, lang, value = "paragraph", "", strings.TrimRight(value, "\n")
		} else {
			kind, value = "code", strings.TrimSuffix(value, "\n")
		}
		if value != "" {
			doc = append(doc, markup.Block{Kind: kind, Language: lang, Parts: []markup.Span{{Text: value}}})
		}
	}
	switch language {
	case "typescript", "typescriptreact", "javascript", "javascriptreact":
		if len(doc) > 0 && doc[0].Kind == "code" && len(doc[0].Parts) > 0 {
			if dest := jsReference(doc[0].Parts[0].Text); dest != "" && !hasMDN(doc) {
				doc = append(doc, markup.Block{Kind: "paragraph", Parts: []markup.Span{{Text: "MDN Reference", URL: dest}}})
			}
		}
	}
	return doc, nil
}

func hasMDN(doc markup.Document) bool {
	linked := func(parts []markup.Span) bool {
		for _, span := range parts {
			if span.URL != "" {
				if u, err := url.Parse(span.URL); err == nil && strings.EqualFold(u.Hostname(), "developer.mozilla.org") {
					return true
				}
			}
		}
		return false
	}
	for _, b := range doc {
		if linked(b.Parts) {
			return true
		}
		for _, cell := range b.Cells {
			if linked(cell) {
				return true
			}
		}
	}
	return false
}
