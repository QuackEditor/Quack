package main

import (
	"slices"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	colorScrollDelay = 120 * time.Millisecond
	slowColorMillis  = 150
	slowColorSamples = 2
)

// The UI owns the active view. Rows are immutable so the glyph cache can
// reuse unchanged lines, even when a nearby range replaces the old one.
type semanticLine struct {
	spans []lspbridge.ColorSpan
}

// Servers follow the file path. Don't mix their colors into a different
// highlighter selected for this file.
func (a *app) semanticRows(d *document) map[int]*semanticLine {
	c := a.lsp
	if c.semantic == nil || c.diagnostics.name != a.activeName() {
		return nil
	}
	if k := d.languageOverride; k != nil {
		if auto, _ := d.detectLanguage(c.diagnostics.name); auto != *k {
			return nil
		}
	}
	return c.semantic.rows
}

// Servers can mark every use of a callback as a function. Keep the
// lexer's color for bindings, references and constructor expressions.
func (s *syntax) semanticCall(tail []byte, typeName bool) bool {
	if s.kind == cCode || s.kind == cppCode {
		return cCall(tail, s.kind)
	}
	tail = tail[skipSpace(tail):]
	switch s.kind {
	case jsCode, jsxCode, tsCode, tsxCode:
		return s.js.prev != jsConstructor && jsCall(tail, true)
	case pythonCode:
		return len(tail) > 0 && tail[0] == '('
	case rustCode:
		// During indexing rust-analyzer can report tuple constructors as
		// functions. Known local functions already have their call color.
		return !typeName && rustCall(tail)
	}
	if len(tail) > 0 && (tail[0] == '<' || s.kind == goCode && tail[0] == '[') {
		tail = tail[typeArguments(tail):]
	}
	i := skipSpace(tail)
	return i < len(tail) && tail[i] == '('
}

type semanticState struct {
	mode           string
	view           lspbridge.TokenView
	rows           map[int]*semanticLine
	due, waitUntil time.Time
	pending, ready bool
	publications   uint64
	retries        int
	slow           map[string]int
}

func (s *semanticState) busy() bool {
	return s != nil && (s.pending || !s.due.IsZero())
}

func (a *app) clearSemantic() {
	c := a.lsp
	if c.semantic == nil {
		return
	}
	c.semantic = nil
	a.rows = nil
	a.paint = true
	c.sendView(nil, false)
	select {
	case <-c.colors:
	default:
	}
}

func (c *lspClient) invalidateColors() {
	s := c.semantic
	if s.pending {
		c.sendView(nil, true)
	}
	*s = semanticState{slow: s.slow}
}

// A view carries no draft. Only send to a live helper which acknowledged
// this revision, and skip queued views superseded by typing or scrolling.
func (c *lspClient) sendView(view *lspbridge.TokenView, enabled bool) {
	id := c.tokenID.Add(1)
	if view != nil {
		view.ID = id
	}
	q := lspbridge.Request{Action: lspbridge.Semantic, Revision: c.diagnostics.revision, Highlight: enabled, View: view}
	go func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.input == nil || id != c.tokenID.Load() || c.ctx.Err() != nil {
			return
		}
		c.exchange(c.ctx, "", q)
	}()
}

func (c *lspClient) colorsSynced(sync diagnosticSync, now time.Time) {
	if c.semantic == nil {
		c.semantic = &semanticState{}
	}
	s := c.semantic
	d := &c.diagnostics
	if sync.mode == lspbridge.TokenFull && s.slow[d.name] >= slowColorSamples && !sync.saved && d.doc.dirty() {
		return
	}
	s.mode = sync.mode
	s.view.ID = 0
	s.pending, s.ready, s.retries = false, false, 0
	s.due = now
	// Push servers can acknowledge didChange well before finishing the
	// analysis. Some send nothing at all when there are no diagnostics.
	s.waitUntil = now.Add(1500 * time.Millisecond)
}

func (s *semanticState) recordCost(name string, millis int64) {
	if s.mode != lspbridge.TokenFull {
		return
	}
	if millis < slowColorMillis {
		delete(s.slow, name)
	} else {
		if s.slow == nil || len(s.slow) >= 64 && s.slow[name] == 0 {
			s.slow = make(map[string]int)
		}
		s.slow[name]++
	}
}

func (s *semanticState) replace(spans []lspbridge.ColorSpan) {
	rows := make(map[int]*semanticLine)
	for len(spans) > 0 {
		line := spans[0].Line
		n := 1
		for n < len(spans) && spans[n].Line == line {
			n++
		}
		if old := s.rows[line]; old != nil && slices.Equal(old.spans, spans[:n]) {
			rows[line] = old
		} else {
			rows[line] = &semanticLine{spans: slices.Clone(spans[:n])}
		}
		spans = spans[n:]
	}
	s.rows = rows
}

func (a *app) tickSemantic(now time.Time) {
	c := a.lsp
	s, d := c.semantic, &c.diagnostics
	if c.ctx.Err() != nil && !s.ready {
		s.pending = false
		s.due = time.Time{}
		return
	}
	if s.mode == "" || d.doc == nil || d.doc != a.doc() || d.version != d.doc.version {
		return
	}
	select {
	case r := <-c.colors:
		if r.ID != 0 && r.ID == s.view.ID {
			switch {
			case r.Refresh:
				if !s.pending {
					s.ready = false
					s.due = now.Add(diagnosticDelay)
				}
			case r.Retry && s.retries < 2:
				s.retries++
				s.pending, s.ready = false, false
				s.due = now.Add(diagnosticDelay)
			default:
				s.pending, s.ready = false, true
				// Count silent servers too. Exclude requests that
				// overlapped a new diagnostic publication.
				if !r.Retry && s.publications == d.publications {
					s.recordCost(d.name, r.Millis)
				}
				s.replace(r.Spans)
				a.paint = true
			}
		}
	default:
	}
	// clangd can publish twice during a long preamble rebuild. A timed-out
	// request can recover on either publication. Never poll for readiness.
	if s.ready && s.publications != d.publications && len(s.rows) == 0 && s.retries < 2 {
		s.retries++
		s.ready = false
		s.due = now
	}
	first, last := 0, d.doc.root.lines()-1
	if s.mode == lspbridge.TokenRange {
		list := a.editorList()
		first = min(last, a.sourceLine(list.index(list.header-1)))
		last = min(last, a.sourceLine(list.index(list.header+list.height)))
		if (s.ready || s.pending) && (first < s.view.First || last > s.view.Last) {
			// A five-minute idle exit leaves valid colors on screen.
			// Only resynchronize if the user moves beyond those lines.
			if c.ctx.Err() != nil {
				a.stopLSP()
				a.tickDiagnostics(now)
				return
			}
			if s.pending {
				c.sendView(nil, true)
			}
			s.ready, s.pending = false, false
			s.view.ID = 0
			s.retries = 0
			s.due = now.Add(colorScrollDelay)
		}
		// A little overscan avoids another request for every small step.
		first, last = max(0, first-8), min(d.doc.root.lines()-1, last+8)
	}
	if s.ready || s.pending || d.publications == 0 && now.Before(s.waitUntil) {
		return
	}
	if a.scrolling() || c.hover.doc != nil && c.hover.pending != nil || a.scanning != nil {
		s.due = now.Add(colorScrollDelay)
		return
	}
	if now.Before(s.due) {
		return
	}
	s.pending = true
	s.publications = d.publications
	s.due = time.Time{}
	view := lspbridge.TokenView{First: first, Last: last}
	c.sendView(&view, true)
	s.view = view
}
