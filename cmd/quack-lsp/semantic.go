package main

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Keep one compact delta base, only for the active full-document provider.
// The JSON limit also bounds transient allocations for malformed results.
const (
	maxTokenBytes = 4 << 20
	maxTokenWords = 5 * 100000
	maxColorSpans = 16384
	tokenTimeout  = 3 * time.Second
)

func tokenCapabilities() map[string]any {
	return map[string]any{
		"requests":                map[string]any{"range": true, "full": map[string]bool{"delta": true}},
		"tokenTypes":              strings.Fields("namespace type class enum interface struct typeParameter parameter variable property enumMember event function method macro keyword modifier comment string number regexp operator decorator"),
		"tokenModifiers":          strings.Fields("declaration definition readonly static deprecated abstract async modification documentation defaultLibrary"),
		"formats":                 []string{"relative"},
		"overlappingTokenSupport": false,
		"multilineTokenSupport":   false,
		"augmentsSyntaxTokens":    true,
	}
}

type tokenKind byte

const (
	noColor tokenKind = iota
	typeColor
	functionColor
	typeParameterColor
)

type tokenProvider struct {
	mode      string
	delta     bool
	kinds     []tokenKind
	valueMask uint32
}

func parseTokenProvider(raw json.RawMessage, server string) tokenProvider {
	var cap struct {
		Legend      struct{ TokenTypes, TokenModifiers []string }
		Range, Full json.RawMessage
	}
	var p tokenProvider
	if json.Unmarshal(raw, &cap) != nil || len(cap.Legend.TokenTypes) == 0 {
		return p
	}
	for i, modifier := range cap.Legend.TokenModifiers {
		if server == "clangd" && modifier == "readonly" {
			p.valueMask = 1 << i
		}
	}
	for _, name := range cap.Legend.TokenTypes {
		kind := noColor
		switch name {
		case "type", "class", "enum", "interface", "struct", "typeAlias", "union", "builtinType":
			kind = typeColor
		case "typeParameter":
			kind = typeParameterColor
		case "function", "method":
			kind = functionColor
		}
		p.kinds = append(p.kinds, kind)
	}
	supported := func(v json.RawMessage) bool {
		return string(v) == "true" || len(v) > 0 && v[0] == '{'
	}
	if supported(cap.Range) {
		p.mode = lspbridge.TokenRange
	} else if supported(cap.Full) {
		p.mode = lspbridge.TokenFull
		var full struct{ Delta bool }
		if json.Unmarshal(cap.Full, &full) == nil {
			p.delta = full.Delta
		}
	}
	return p
}

type tokenBase struct {
	ResultID string
	Data     []uint32
}

type tokenEdit struct {
	Start, DeleteCount int
	Data               []uint32
}

// Edits index integers, not tokens. They all refer to the unmodified
// previous result and may arrive in any order.
func applyTokenEdits(old []uint32, edits []tokenEdit) ([]uint32, bool) {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].Start < edits[j].Start })
	at, length := 0, len(old)
	for _, e := range edits {
		if e.Start < at || e.Start > len(old) || e.DeleteCount < 0 || e.DeleteCount > len(old)-e.Start {
			return nil, false
		}
		at = e.Start + e.DeleteCount
		length += len(e.Data) - e.DeleteCount
	}
	if length > maxTokenWords || length%5 != 0 {
		return nil, false
	}
	out := make([]uint32, 0, length)
	at = 0
	for _, e := range edits {
		out = append(out, old[at:e.Start]...)
		out = append(out, e.Data...)
		at = e.Start + e.DeleteCount
	}
	return append(out, old[at:]...), true
}

func decodeTokens(body json.RawMessage, base tokenBase) (tokenBase, bool) {
	var r struct {
		tokenBase
		Edits []tokenEdit
	}
	if string(body) == "null" {
		return tokenBase{}, true
	}
	if len(body) > maxTokenBytes || json.Unmarshal(body, &r) != nil || len(r.ResultID) > 4096 {
		return tokenBase{}, false
	}
	if r.Edits != nil {
		if base.ResultID == "" || r.Data != nil || len(r.Edits) > 10000 {
			return tokenBase{}, false
		}
		var ok bool
		r.Data, ok = applyTokenEdits(base.Data, r.Edits)
		if !ok {
			return tokenBase{}, false
		}
	}
	return r.tokenBase, r.Data != nil && len(r.Data) <= maxTokenWords && len(r.Data)%5 == 0
}

// Walk UTF-16 columns once per line, including on long generated lines.
// Never split a surrogate pair or cross a line boundary.
func advanceUnits(text string, at, units int) (int, bool) {
	for units > 0 {
		if at >= len(text) || text[at] == '\n' || text[at] == '\r' {
			return 0, false
		}
		r, n := utf8.DecodeRuneInString(text[at:])
		units--
		if r > 0xffff {
			units--
		}
		at += n
	}
	return at, units == 0
}

func (p tokenProvider) spans(text string, data []uint32, view lspbridge.TokenView) ([]lspbridge.ColorSpan, bool) {
	var spans []lspbridge.ColorSpan
	line, start, at, width := 0, 0, 0, 0
	for len(data) >= 5 {
		dl, dc, n, kind := int(data[0]), int(data[1]), int(data[2]), int(data[3])
		modifiers := data[4]
		data = data[5:]
		if dl < 0 || dc < 0 || n < 0 || kind < 0 || kind >= len(p.kinds) {
			return nil, false
		}
		for ; dl > 0; dl-- {
			next := strings.IndexByte(text[at:], '\n')
			if next < 0 {
				return nil, false
			}
			line++
			start = at + next + 1
			at, width = start, 0
		}
		left, ok := advanceUnits(text, at, dc-width)
		if !ok {
			return nil, false
		}
		at, ok = advanceUnits(text, left, n)
		if !ok {
			return nil, false
		}
		width = n
		role := p.kinds[kind]
		// clangd calls both T and N in template<class T, int N> type
		// parameters. Only the value parameter is marked readonly.
		if role == typeParameterColor && modifiers&p.valueMask != 0 {
			continue
		}
		// clangd emits zero-width comments for blank inactive lines.
		if n == 0 || role == noColor || p.mode == lspbridge.TokenRange && (line < view.First || line > view.Last) {
			continue
		}
		if len(spans) >= maxColorSpans {
			return nil, false
		}
		spans = append(spans, lspbridge.ColorSpan{Line: line, Start: left - start, End: at - start, Function: role == functionColor})
	}
	return spans, true
}

// The end of an LSP range is exclusive. Clamp to the last real column
// for servers that reject a position on a nonexistent final line.
func rangeEnd(text string, last int) position {
	for line := 0; line <= last; line++ {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			return position{Line: line, Character: lspbridge.EndPosition(strings.TrimSuffix(text, "\r")).Character}
		}
		text = text[i+1:]
	}
	return position{Line: last + 1}
}

type tokenResult struct {
	report lspbridge.TokenReport
	base   tokenBase
}

// Only the project loop mutates a session. A worker gets an immutable
// snapshot and its own output slot, dropped when a newer view supersedes it.
type tokenSession struct {
	provider     tokenProvider
	uri          string
	revision, id uint64
	version      int
	base         tokenBase
	cancel       context.CancelFunc
	result       chan tokenResult
	refresh      chan struct{}
}

func (t *tokenSession) stop() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
		t.result = nil
	}
}

func (t *tokenSession) clear() {
	t.stop()
	// The RPC reader can signal refresh concurrently. Leave its channel
	// and the negotiated provider intact for the life of the server.
	t.uri, t.revision, t.id, t.version = "", 0, 0, 0
	t.base = tokenBase{}
}

func (s *server) startTokens(ctx context.Context, q lspbridge.Request) bool {
	t := &s.tokens
	if q.View == nil {
		if q.Highlight {
			t.stop()
		} else {
			t.clear()
		}
		return true
	}
	view := *q.View
	draft, ok := s.drafts[t.uri]
	if !ok || t.provider.mode == "" || t.version != draft.version || q.Revision != t.revision || view.First < 0 || view.Last < view.First || view.Last > lspbridge.MaxDocument {
		return false
	}
	t.stop()
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	out := make(chan tokenResult, 1)
	t.id, t.result, t.cancel = view.ID, out, cancel
	uri, provider, base := t.uri, t.provider, t.base
	go func() {
		defer cancel()
		start := time.Now()
		result := s.fetchTokens(ctx, provider, uri, draft.text, view, base)
		result.report.ID = view.ID
		result.report.Millis = time.Since(start).Milliseconds()
		out <- result
	}()
	return true
}

func (s *server) fetchTokens(ctx context.Context, p tokenProvider, uri, text string, view lspbridge.TokenView, base tokenBase) tokenResult {
	params := map[string]any{"textDocument": map[string]string{"uri": uri}}
	method := "textDocument/semanticTokens/" + p.mode
	if p.mode == lspbridge.TokenRange {
		params["range"] = map[string]position{"start": {Line: view.First}, "end": rangeEnd(text, view.Last)}
	}
	for {
		op := method
		if base.ResultID != "" {
			op += "/delta"
			params["previousResultId"] = base.ResultID
		}
		body, err := s.call(ctx, op, params)
		var rpcErr *responseError
		if errors.As(err, &rpcErr) && (rpcErr.Code == -32801 || rpcErr.Code == -32802) {
			return tokenResult{report: lspbridge.TokenReport{Retry: true}}
		}
		if err == nil {
			if data, ok := decodeTokens(body, base); ok {
				if spans, valid := p.spans(text, data.Data, view); valid {
					r := tokenResult{report: lspbridge.TokenReport{Spans: spans}}
					if p.delta && data.ResultID != "" {
						r.base = data
					}
					return r
				}
			}
		}
		// Expired or malformed deltas can be recovered with one full read.
		if base.ResultID == "" || ctx.Err() != nil {
			return tokenResult{}
		}
		base = tokenBase{}
		delete(params, "previousResultId")
	}
}
