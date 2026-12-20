// Package lspbridge describes the line-delimited JSON exchanged between
// qe and qe-lsp. Names are relative to the project, the helper's cwd.
package lspbridge

const (
	Definition  = "definition"
	Hover       = "hover"
	MaxDocument = 8 << 20
)

type Request struct {
	Action, Name, Text string
	Offset             int // byte offset in the current draft
}

type Reply struct {
	Error, Hover string
	Definitions  []Location
}

type Location struct {
	Name            string
	Line, Character int // zero-based line and UTF-16 column
}
