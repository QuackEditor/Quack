// Package lspbridge describes the line-delimited JSON exchanged between
// quack and quack-lsp. Names are relative to the project, the helper's cwd.
package lspbridge

import (
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

const (
	Completion      = "completion"
	Signature       = "signatureHelp"
	CodeAction      = "codeAction"
	WorkspaceSymbol = "workspace/symbol"
	Definition      = "definition"
	TypeDefinition  = "typeDefinition"
	Implementation  = "implementation"
	References      = "references"
	Rename          = "rename"
	Hover           = "hover"
	Diagnostics     = "diagnostics"
	Semantic        = "semantic"
	MaxDocument     = 8 << 20
)

// TypeScriptCommand keeps approval and startup in sync for the native compiler.
func TypeScriptCommand(root string, lookup toolpath.Lookup) string {
	// Only the editor offers project launchers. The helper uses the selected path.
	base := strings.ToLower(filepath.Base(lookup.Override))
	if base == "tsc" || base == "tsc.exe" {
		return "tsc"
	}
	if lookup.Override == "" {
		if _, e := lookup.Resolve(root, "typescript-language-server"); e != nil {
			if _, e = lookup.Resolve(root, "tsc"); e == nil {
				return "tsc"
			}
		}
	}
	return "typescript-language-server"
}

type Request struct {
	Lookup             toolpath.Lookup   `json:",omitzero"`
	Node               toolpath.Location `json:",omitzero"`
	Approved           toolpath.Location `json:",omitzero"`
	Action, Name, Text string
	Only               string            `json:",omitempty"` // requested code action kind and its descendants
	ResolveID          int               `json:",omitempty"` // deferred code action in the current helper
	Offset             int               // byte offset in the current draft
	Query              string            `json:",omitempty"`
	End                int               `json:",omitempty"`
	NewName            string            `json:",omitempty"`
	Drafts             map[string]string `json:",omitempty"`
	Open               []string          `json:",omitempty"` // tabs without edits, read from disk
	Revision           uint64            `json:",omitempty"`
	Saved              bool              `json:",omitempty"`
	Folding            bool              `json:",omitempty"`
	Highlight          bool              `json:",omitempty"`
	WatchServer        bool              `json:",omitempty"`
	Project            bool              `json:",omitempty"` // send ProjectReports
	WholeProject       bool              `json:",omitempty"` // also check files outside the tabs
	Server             *Server           `json:",omitempty"` // of an extension, for its files
	View               *TokenView        `json:",omitempty"`
}

type CompletionItem struct {
	Kind                      int
	Label, Detail, InsertText string
	TextEdit                  *TextEdit
	AdditionalTextEdits       []TextEdit
}

type SignatureHelp struct {
	Label, Parameter string
	ParameterStart   int // UTF-8 byte offset within Label
	Index, Count     int
}

type Action struct {
	Title, Kind string
	ResolveID   int `json:",omitempty"`
	Edits       map[string][]TextEdit
}

type Symbol struct {
	Label    string
	Location Location
}

const MaxFolds = 16384

// Zero-based, inclusive source lines.
type FoldRange struct{ StartLine, EndLine int }
type FoldReport struct {
	Revision uint64
	Ranges   []FoldRange
}

type Reply struct {
	Folds        *FoldReport      `json:",omitempty"`
	Completions  []CompletionItem `json:",omitempty"`
	Signature    *SignatureHelp   `json:",omitempty"`
	Actions      []Action         `json:",omitempty"`
	Symbols      []Symbol         `json:",omitempty"`
	HoverBlocks  markup.Document  `json:",omitempty"`
	HoverContent                  // text and runs from older helpers
	Error        string
	Definitions  []Location
	Edits        map[string][]TextEdit `json:",omitempty"`
	// Reports are asynchronous and do not consume a request's reply.
	Report    *DiagnosticReport `json:",omitempty"`
	Project   *ProjectReport    `json:",omitempty"`
	Server    *ServerStatus     `json:",omitempty"`
	TokenMode string            `json:",omitempty"`
	Colors    *TokenReport      `json:",omitempty"`
}

// Server notifications are independent of request results. A failed symbol
// lookup, for example, does not mean the language server failed to start.
type ServerStatus struct {
	Group, Name, State string
	Path               string   `json:",omitempty"`
	Args               []string `json:",omitempty"`
	PID                int      `json:",omitempty"`
	Reason             string   `json:",omitempty"`
}

const (
	Starting = "starting"
	Running  = "running"
	Failed   = "failed"
	Idle     = "idle"
)

// Semantic requests refer to a previously synchronized diagnostic revision.
// View lines are inclusive. A nil view cancels work. Turning highlighting
// off also drops the helper's delta base.
type TokenView struct {
	ID          uint64
	First, Last int
}

const (
	TokenRange = "range"
	TokenFull  = "full"
)

type TokenReport struct {
	ID             uint64
	Millis         int64
	Retry, Refresh bool
	Spans          []ColorSpan
}

// Offsets are UTF-8 bytes within a source line. Only these two roles
// cross the bridge. All other syntax stays under the local lexer's control.
type ColorSpan struct {
	Line, Start, End int
	Function         bool
}

// The helper parses Markdown. All ranges refer to UTF-8 bytes in the
// displayed text, independent of wrapping, syntax colors and selection.
type HoverContent struct {
	Hover  string
	Runs   []HoverRun   `json:",omitempty"`
	Tables []HoverTable `json:"-"` // indexed locally, one document slice per table
}

type HoverRun struct {
	Start, End int
	Style      HoverStyle
	Language   string `json:",omitempty"`
	URL        string `json:",omitempty"`
}

type HoverStyle = markup.Style

const (
	CodeBlock  = markup.CodeBlock
	InlineCode = markup.InlineCode
	Strong     = markup.Strong
	Emphasis   = markup.Emphasis
	Heading    = markup.Heading
	Quote      = markup.Quote
	Strike     = markup.Strike
	Rule       = markup.Rule
)

type DiagnosticReport struct {
	Revision uint64
	Items    []Diagnostic
}

// Problems in any file of the project, open or not. A report only has files
// that changed since the one before. An empty list clears a file. Reset starts
// over for the group, whose server has just loaded the project.
type ProjectReport struct {
	Group string
	Reset bool                    `json:",omitempty"`
	Files map[string][]Diagnostic `json:",omitempty"`
}

type Diagnostic struct {
	Range                 struct{ Start, End Position }
	Severity              int
	Message, Source, Code string
}

const (
	Error   = 1
	Warning = 2
)

type Location struct {
	Name            string
	Line, Character int // zero-based line and UTF-16 column
}

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// UTF16Len counts protocol units. Astral runes take two and tabs take one.
func UTF16Len(text string) int {
	n := 0
	for _, r := range text {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func EndPosition(text string) Position {
	return Position{Line: strings.Count(text, "\n"), Character: UTF16Len(text[strings.LastIndexByte(text, '\n')+1:])}
}

type TextEdit struct {
	Range   struct{ Start, End Position }
	NewText string
}

// Language returns the LSP language ID and the group sharing a server.
// Checking a file type never requires looking up an executable.
func Language(name string) (string, string) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go":
		return "go", "go"
	case ".rs":
		return "rust", "rust"
	case ".py", ".pyi", ".pyw":
		return "python", "python"
	case ".c":
		return "c", "cpp"
	case ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx":
		return "cpp", "cpp"
	case ".ts", ".mts", ".cts":
		return "typescript", "typescript"
	case ".tsx":
		return "typescriptreact", "typescript"
	case ".js", ".mjs", ".cjs":
		return "javascript", "typescript"
	case ".jsx":
		return "javascriptreact", "typescript"
	}
	return "", ""
}
