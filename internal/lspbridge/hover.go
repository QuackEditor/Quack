package lspbridge

import (
	"slices"

	"github.com/QuackEditor/Quack/internal/markup"
)

// CompactHover indexes the helper's document in place on the worker. Use
// one newline between blocks and the existing fixed-height styles. Tables
// retain their cells so the viewer can wrap each column independently.
func CompactHover(doc markup.Document) HoverContent {
	doc = slices.DeleteFunc(doc, func(b markup.Block) bool {
		return b.Kind == "space" || b.Kind == "code" && len(b.Parts) == 1 && b.Parts[0].Text == ""
	})
	h := HoverContent{Hover: doc.IndexText()}
	for i := 0; i < len(doc); i++ {
		b := doc[i]
		var style HoverStyle
		switch b.Kind {
		case "table":
			first := i
			for !doc[i].Last && i+1 < len(doc) && doc[i+1].Kind == "table" && !doc[i+1].First {
				i++
			}
			end := len(h.Hover)
			if i+1 < len(doc) {
				end = doc[i+1].Start - 1
			}
			h.Tables = append(h.Tables, HoverTable{b.Start, end, doc[first : i+1 : i+1]})
			continue
		case "code":
			style = CodeBlock
		case "heading", "subheading", "minor":
			style = Heading | Strong
		case "quote":
			style = Quote
		case "rule":
			h.Runs = append(h.Runs, HoverRun{Start: b.Start, End: b.Start + len("—"), Style: Rule})
		}
		for _, span := range b.Parts {
			if len(span.Text) != 0 && (span.Style|style != 0 || span.URL != "") {
				h.Runs = append(h.Runs, HoverRun{Start: span.Start, End: span.Start + len(span.Text), Style: span.Style | style, Language: b.Language, URL: span.URL})
			}
		}
	}
	return h
}

type HoverTable struct {
	Start, End int
	Rows       markup.Document
}
