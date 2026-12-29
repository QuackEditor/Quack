// Package markup holds the inert document shared by the helpers,
// native viewer and directory templates. It has no Markdown parser.
package markup

import (
	"strconv"
	"strings"
)

type Style uint8

const (
	CodeBlock Style = 1 << iota
	InlineCode
	Strong
	Emphasis
	Heading
	Quote
	Strike
	Rule
)

type Document []Block

type Block struct {
	Start    int `json:"-"`
	Kind     string
	Parts    []Span   `json:",omitempty"`
	Cells    [][]Span `json:",omitempty"`
	First    bool     `json:",omitempty"`
	Last     bool     `json:",omitempty"`
	Ordered  bool     `json:",omitempty"`
	Number   int      `json:",omitempty"`
	Language string   `json:",omitempty"`
	Depth    int      `json:",omitempty"`
}

type Span struct {
	Text       string
	Screenshot string `json:"-"`          // matched registry image digest
	Image      string `json:",omitempty"` // Text is the alt text. URL remains the enclosing link.
	URL        string `json:",omitempty"`
	Style      Style  `json:",omitempty"`
	Start      int    `json:"-"` // byte offset assigned by IndexText
}

func (s Span) Bold() bool   { return s.Style&Strong != 0 }
func (s Span) Italic() bool { return s.Style&Emphasis != 0 }
func (s Span) Code() bool   { return s.Style&InlineCode != 0 }
func (s Span) Strike() bool { return s.Style&Strike != 0 }

func (b Block) Marker() string {
	if b.Ordered {
		return strconv.Itoa(b.Number) + "."
	}
	return "•"
}

// IndexText builds the selectable text once, independent of wrapping and
// column widths. Keep row and list separators when copying across blocks.
func (d Document) IndexText() string {
	var text strings.Builder
	write := func(parts []Span) {
		for i := range parts {
			parts[i].Start = text.Len()
			text.WriteString(parts[i].Text)
		}
	}
	for i, b := range d {
		if i > 0 {
			text.WriteByte('\n')
		}
		d[i].Start = text.Len()
		switch b.Kind {
		case "item":
			text.WriteString(strings.Repeat("  ", min(12, max(0, b.Depth))))
			text.WriteString(b.Marker())
			text.WriteByte(' ')
		case "rule":
			text.WriteString("—")
		}
		write(b.Parts)
		for j, cell := range b.Cells {
			if j > 0 {
				text.WriteString("  │  ")
			}
			write(cell)
		}
	}
	return text.String()
}
