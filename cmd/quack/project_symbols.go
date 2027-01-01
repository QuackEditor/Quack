package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Keep a single outline scan for this visit to the sidebar. A server may
// cap workspace results or have yet to index a newly created source file.
type projectSymbolIndex struct {
	roots   map[string]*tree
	name    string
	cancel  context.CancelFunc
	ready   chan struct{}
	symbols []lspbridge.Symbol
}

func (a *app) stopSymbolIndex() {
	if index := a.symbolIndex; index != nil {
		index.cancel()
		a.symbolIndex = nil
	}
}

func (a *app) projectSymbolIndex(s lspSnapshot, c *lspClient) *projectSymbolIndex {
	if index := a.symbolIndex; index != nil && index.name == s.query.Name && maps.Equal(index.roots, s.roots) {
		return index
	}
	a.stopSymbolIndex()
	ctx, cancel := context.WithCancel(c.ctx)
	index := &projectSymbolIndex{roots: s.roots, name: s.query.Name, cancel: cancel, ready: make(chan struct{})}
	a.symbolIndex = index
	go func() {
		defer close(index.ready)
		s.projectOutlines(ctx, func(label string, loc lspbridge.Location) bool {
			index.symbols = append(index.symbols, lspbridge.Symbol{Label: label, Location: loc})
			return ctx.Err() == nil
		})
	}()
	return index
}

// Each query owns its output channel. The search field detaches old channels
// before scheduling a new query so late results can never become selectable.
func (a *app) searchProjectSymbols() {
	if a.workspace != nil || a.remote != nil {
		a.workspaceSymbols()
		return
	}
	if !a.lspAvailable() {
		a.showCurrentResults()
		a.searchInfo = "Open a file with an approved language server"
		return
	}
	s, err := a.lspSnapshot(lspbridge.WorkspaceSymbol, 0, "")
	if err != nil {
		a.showCurrentResults()
		a.searchInfo = err.Error()
		return
	}
	s.query.Query = strings.TrimSpace(a.search.text)
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.output = make(chan result, 128)
	c := a.languageClient()
	index := a.projectSymbolIndex(s, c)
	go s.projectSymbols(ctx, c, index, a.output)
}

func (s lspSnapshot) projectSymbols(ctx context.Context, c *lspClient, index *projectSymbolIndex, out chan<- result) {
	defer close(out)
	// A cold server can take seconds to start. Show local matches as
	// soon as they are ready and append new server locations as they arrive.
	replies := make(chan lspbridge.Reply, 1)
	go func() {
		r, err := s.run(ctx, c)
		if err != nil {
			r.Error = err.Error()
		}
		replies <- r
	}()
	send := func(v result) bool {
		select {
		case <-ctx.Done():
			return false
		case out <- v:
			return true
		}
	}
	seen := make(map[lspbridge.Location]bool)
	emit := func(label string, loc lspbridge.Location) bool {
		if seen[loc] {
			return true
		}
		seen[loc] = true
		// Project locations use one-based lines and UTF-16 columns. Resolve
		// the byte position only once the destination draft is open.
		return send(result{path: loc.Name, preview: label, line: loc.Line + 1, pos: loc.Character})
	}
	ready := index.ready
	query := strings.ToLower(s.query.Query)
	for ready != nil || replies != nil {
		select {
		case <-ctx.Done():
			return
		case reply := <-replies:
			replies = nil
			if reply.Error != "" && !send(result{problem: reply.Error}) {
				return
			}
			for _, v := range reply.Symbols {
				if !emit(v.Label, v.Location) {
					return
				}
			}
		case <-ready:
			ready = nil
			for _, v := range index.symbols {
				if ctx.Err() != nil {
					return
				}
				if (query == "" || subsequence(strings.ToLower(v.Label), query)) && !emit(v.Label, v.Location) {
					return
				}
			}
		}
	}
}

func (s lspSnapshot) projectOutlines(ctx context.Context, emit func(string, lspbridge.Location) bool) {
	_, group := s.query.Server.Language(s.query.Name)
	patterns := make(map[syntaxKind][]*regexp.Regexp)
	scan := func(name string, t *tree) bool {
		kind := syntaxFor(name)
		if patterns[kind] == nil {
			patterns[kind] = symbolRules(kind)
		}
		list, err := scanDeclarations(ctx, t, kind, patterns[kind], 0)
		if err == nil {
			for _, v := range list {
				line := v.row - 1
				col := lspbridge.UTF16Len(string(t.read(t.start(line), v.pos)))
				if !emit(v.name, lspbridge.Location{Name: name, Line: line, Character: col}) {
					return false
				}
			}
		}
		return ctx.Err() == nil
	}
	for _, name := range sortedPaths(s.roots) {
		if !scan(name, s.roots[name]) {
			return
		}
	}
	if s.dir == "" {
		return
	}
	visit := func(name string) bool {
		if ctx.Err() != nil {
			return false
		}
		if _, ok := s.roots[name]; ok {
			return true
		}
		if _, g := s.query.Server.Language(name); s.query.Name != "" && g != group {
			return true
		}
		path, err := resolveProjectPath(s.dir, name)
		if err != nil {
			return true
		}
		if size := regularSize(path); size <= 0 || size > lspbridge.MaxDocument {
			return true
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return true
		}
		return scan(name, (*tree)(nil).replace(0, 0, string(data[bomSize(data):])))
	}
	if rgFiles(ctx, s.dir, visit) == nil && ctx.Err() == nil {
		visitTrackedFiles(ctx, s.dir, ignoredTrackedFiles(ctx, s.dir), visit)
	}
}

func (a *app) jumpProjectSymbol(v result) {
	a.clearSearch()
	a.lspLocations(lspbridge.WorkspaceSymbol, []lspbridge.Location{{Name: v.path, Line: v.line - 1, Character: v.pos}})
}
