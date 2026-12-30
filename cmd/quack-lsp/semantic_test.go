package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestSemanticProvider(t *testing.T) {
	for _, tc := range []struct {
		options, mode string
		delta         bool
	}{
		{`"full":true`, "full", false},
		{`"full":{"delta":true}`, "full", true},
		{`"range":{},"full":{"delta":true}`, "range", false},
		{`"range":true`, "range", false},
		{`"full":false,"range":false`, "", false},
	} {
		p := parseTokenProvider([]byte(`{"legend":{"tokenTypes":["method"]},`+tc.options+"}"), "")
		if p.mode != tc.mode || p.delta != tc.delta {
			t.Fatal(tc, p)
		}
	}
	for _, raw := range []string{"null", "{}", `{"range":true}`} {
		if parseTokenProvider([]byte(raw), "").mode != "" {
			t.Fatal(raw)
		}
	}
	if end := rangeEnd("a\r\n😀b", 1); end != (position{Line: 1, Character: 3}) {
		t.Fatal(end)
	}
	if end := rangeEnd("a\r\n😀b", 0); end != (position{Line: 1}) {
		t.Fatal(end)
	}
}

func TestSemanticSpans(t *testing.T) {
	p := parseTokenProvider([]byte(`{"range":true,"legend":{"tokenTypes":["parameter","property","method","type","function","comment","class"]}}`), "")
	text := "a.b()\r\n\n\t😀é cat dog\nFoo"
	data := []uint32{
		0, 0, 1, 0, 0, 0, 2, 1, 1, 0,
		1, 0, 0, 5, 0, // clangd's blank inactive line
		1, 3, 1, 3, 0, 0, 2, 3, 2, 0, 0, 4, 3, 4, 0,
		1, 0, 3, 6, 0,
	}
	spans, ok := p.spans(text, data, lspbridge.TokenView{First: 0, Last: 2})
	want := []lspbridge.ColorSpan{{Line: 2, Start: 5, End: 7}, {Line: 2, Start: 8, End: 11, Function: true}, {Line: 2, Start: 12, End: 15, Function: true}}
	if !ok || !slices.Equal(spans, want) {
		t.Fatalf("spans %+v", spans)
	}
	for _, invalid := range [][]uint32{
		{2, 2, 1, 3, 0}, // split surrogate
		{0, 0, 6, 3, 0}, // crosses CRLF
		{5, 0, 1, 3, 0}, {0, 0, 1, 10, 0},
		{0, 0, 2, 2, 0, 0, 1, 2, 3, 0}, // overlapping
	} {
		if _, ok := p.spans(text, invalid, lspbridge.TokenView{}); ok {
			t.Fatal("accepted invalid token", invalid)
		}
	}
}

func TestClangdTemplateParameters(t *testing.T) {
	legend := []byte(`{"full":true,"legend":{"tokenTypes":["typeParameter","class"],"tokenModifiers":["declaration","readonly"]}}`)
	text := "T size Box size"
	data := []uint32{0, 0, 1, 0, 1, 0, 2, 4, 0, 3, 0, 5, 3, 1, 2, 0, 4, 4, 0, 2}
	spans, ok := parseTokenProvider(legend, "clangd").spans(text, data, lspbridge.TokenView{})
	want := []lspbridge.ColorSpan{{Start: 0, End: 1}, {Start: 7, End: 10}}
	if !ok || !slices.Equal(spans, want) {
		t.Fatalf("clangd type spans %+v", spans)
	}
	if other, ok := parseTokenProvider(legend, "other").spans(text, data, lspbridge.TokenView{}); !ok || len(other) != 4 {
		t.Fatalf("other server type spans %+v", other)
	}
}

func TestRustAnalyzerTypeSpans(t *testing.T) {
	p := parseTokenProvider([]byte(`{"range":true,"legend":{"tokenTypes":["union","typeAlias","builtinType","variable","enumMember"]}}`), "")
	spans, ok := p.spans("Word Id u8 id Some", []uint32{
		0, 0, 4, 0, 0, 0, 5, 2, 1, 0, 0, 3, 2, 2, 0, 0, 3, 2, 3, 0, 0, 3, 4, 4, 0,
	}, lspbridge.TokenView{})
	want := []lspbridge.ColorSpan{{Start: 0, End: 4}, {Start: 5, End: 7}, {Start: 8, End: 10}}
	if !ok || !slices.Equal(spans, want) {
		t.Fatalf("Rust type spans %+v", spans)
	}
}

func TestSemanticDelta(t *testing.T) {
	old := tokenBase{ResultID: "x", Data: []uint32{0, 0, 1, 1, 0, 1, 0, 3, 4, 0}}
	b, ok := decodeTokens([]byte(`{"resultId":"y","edits":[{"start":7,"deleteCount":1,"data":[5]},{"start":2,"deleteCount":2,"data":[2,0]}]}`), old)
	if !ok || b.ResultID != "y" || !slices.Equal(b.Data, []uint32{0, 0, 2, 0, 0, 1, 0, 5, 4, 0}) || old.Data[2] != 1 {
		t.Fatal(b, old)
	}
	b, ok = decodeTokens([]byte(`{"data":[]}`), old)
	if !ok || len(b.Data) != 0 || b.ResultID != "" {
		t.Fatal("full replacement", b)
	}
	for _, raw := range []string{
		`{"edits":[{"start":0,"deleteCount":11}]}`,
		`{"edits":[{"start":-1}]}`,
		`{"edits":[{"start":2,"deleteCount":7},{"start":3,"deleteCount":1}]}`,
		`{"data":[0]}`, `{"data":[0,-1,0,0,0]}`, `{"edits":[],"data":[]}`,
	} {
		if _, ok := decodeTokens([]byte(raw), old); ok {
			t.Fatal(raw)
		}
	}
}

// Simulate a server which sends a late result after cancellation. Both
// the following hover and a full retry must stay on the original session.
func TestTokenServerProcess(t *testing.T) {
	if os.Getenv("QUACK_TOKEN_SERVER") != "1" {
		return
	}
	s := server{in: os.Stdout}
	reader := bufio.NewReader(os.Stdin)
	read := func() message {
		m, err := readMessage(reader)
		if err != nil {
			os.Exit(2)
		}
		return m
	}
	reply := func(m message, body string) { s.send(map[string]any{"id": m.ID, "result": json.RawMessage(body)}) }
	m := read()
	if m.Method != "initialize" || !strings.Contains(string(m.Params), `"augmentsSyntaxTokens":true`) {
		os.Exit(3)
	}
	reply(m, `{"capabilities":{"semanticTokensProvider":{"legend":{"tokenTypes":["function"]},"full":{"delta":true}}}}`)
	if read().Method != "initialized" {
		os.Exit(4)
	}
	first := read()
	if first.Method != "textDocument/semanticTokens/full" {
		os.Exit(5)
	}
	s.send(map[string]any{"method": "workspace/semanticTokens/refresh", "id": "ready"})
	var hover message
	// The RPC reader can acknowledge refresh before or after either
	// request. Consume all three messages before testing the delta.
	canceled, acknowledged := false, false
	for len(hover.ID) == 0 || !canceled || !acknowledged {
		r := read()
		switch r.Method {
		case "$/cancelRequest":
			var id struct{ ID json.RawMessage }
			if json.Unmarshal(r.Params, &id) != nil || string(id.ID) != string(first.ID) {
				os.Exit(6)
			}
			canceled = true
		case "textDocument/hover":
			hover = r
		case "":
			if string(r.ID) != `"ready"` || string(r.Result) != "null" {
				os.Exit(10)
			}
			acknowledged = true
		default:
			os.Exit(7)
		}
	}
	reply(first, `{"data":[]}`)
	reply(hover, `{"contents":"hover"}`)
	for _, method := range []string{"textDocument/semanticTokens/full", "textDocument/semanticTokens/full/delta", "textDocument/semanticTokens/full", "shutdown", "exit"} {
		m = read()
		if m.Method != method {
			os.Exit(8)
		}
		switch method {
		case "textDocument/semanticTokens/full":
			reply(m, `{"resultId":"base","data":[0,0,3,0,0]}`)
		case "textDocument/semanticTokens/full/delta":
			if !strings.Contains(string(m.Params), `"previousResultId":"base"`) {
				os.Exit(9)
			}
			reply(m, `{"edits":[{"start":99,"deleteCount":1}]}`)
		case "shutdown":
			reply(m, "null")
		case "exit":
			os.Exit(0)
		}
	}
}

func TestSemanticCancellationAndRecovery(t *testing.T) {
	t.Setenv("QUACK_TOKEN_SERVER", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := startCommand(exec.Command(os.Args[0], "-test.run=^TestTokenServerProcess$"), map[string]string{"uri": "file:///tmp"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		s.close()
		if !s.cmd.ProcessState.Success() {
			t.Error(s.cmd.ProcessState)
		}
	}()
	if err = s.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	ts := &s.tokens
	ts.uri, ts.version, ts.revision = "file:///tmp/f.cpp", 1, 2
	s.drafts = map[string]openDraft{ts.uri: {"foo", 1}}
	q := lspbridge.Request{Action: lspbridge.Semantic, View: &lspbridge.TokenView{ID: 1}, Revision: 1}
	if s.startTokens(ctx, q) {
		t.Fatal("queried unsynchronized revision")
	}
	q.Revision = 2
	if !s.startTokens(ctx, q) {
		t.Fatal("no token request")
	}
	select {
	case <-ts.refresh:
	case <-ctx.Done():
		t.Fatal("server did not see request")
	}
	ts.stop()
	hover, err := s.call(ctx, "textDocument/hover", nil)
	if err != nil || string(hover) != `{"contents":"hover"}` {
		t.Fatal(string(hover), err)
	}
	for i := uint64(2); i < 4; i++ {
		q.View.ID = i
		if !s.startTokens(ctx, q) {
			t.Fatal("request rejected")
		}
		select {
		case r := <-ts.result:
			if r.report.ID != i || len(r.report.Spans) != 1 || r.base.ResultID != "base" {
				t.Fatal(r)
			}
			ts.base = r.base
		case <-ctx.Done():
			t.Fatal("request stalled")
		}
	}
	s.startTokens(ctx, lspbridge.Request{})
	if ts.base.Data != nil || ts.result != nil {
		t.Fatal("retained disabled session data")
	}
}
