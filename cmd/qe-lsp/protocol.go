package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"qe/internal/lspbridge"
)

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// LSP defaults to UTF-16. Tabs count as one unit and astral runes as two.
func endPosition(text string) (p position) {
	p.Line = strings.Count(text, "\n")
	for _, r := range text[strings.LastIndexByte(text, '\n')+1:] {
		p.Character++
		if r > 0xffff {
			p.Character++
		}
	}
	return p
}

func fileURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func localFile(root, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" {
		return ""
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	name, err := filepath.Rel(root, filepath.FromSlash(path))
	if err != nil || !filepath.IsLocal(name) {
		return ""
	}
	return name
}

func (s *server) initialize(ctx context.Context) error {
	result, err := s.call(ctx, "initialize", map[string]any{
		"processId":        os.Getpid(),
		"rootUri":          s.folder["uri"],
		"workspaceFolders": []any{s.folder},
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"hover":      map[string]any{"contentFormat": []string{"plaintext", "markdown"}},
				"definition": map[string]bool{"linkSupport": true},
			},
		},
	})
	if err != nil {
		return err
	}
	var init struct {
		Capabilities struct {
			TextDocumentSync json.RawMessage
			PositionEncoding string
		}
	}
	if err := json.Unmarshal(result, &init); err != nil {
		return err
	}
	if enc := init.Capabilities.PositionEncoding; enc != "" && enc != "utf-16" {
		return errors.New("server requires an unsupported position encoding")
	}
	var sync struct{ Change int }
	if data := init.Capabilities.TextDocumentSync; len(data) > 0 {
		if data[0] == '{' {
			json.Unmarshal(data, &sync)
		} else {
			json.Unmarshal(data, &sync.Change)
		}
	}
	s.incremental = sync.Change == 2
	return s.notify("initialized", struct{}{})
}

// Keep just the last requested draft open. There is no edit stream.
func (s *server) syncDraft(uri, language, text string) error {
	if s.uri == uri && s.text == text {
		return nil
	}
	s.version++
	doc := map[string]any{"uri": uri, "version": s.version}
	var err error
	if s.uri == uri {
		change := map[string]any{"text": text}
		if s.incremental {
			change["range"] = map[string]position{"start": {}, "end": endPosition(s.text)}
		}
		err = s.notify("textDocument/didChange", map[string]any{"textDocument": doc, "contentChanges": []any{change}})
	} else {
		if s.uri != "" {
			if err = s.notify("textDocument/didClose", map[string]any{"textDocument": map[string]string{"uri": s.uri}}); err != nil {
				return err
			}
		}
		doc["languageId"], doc["text"] = language, text
		err = s.notify("textDocument/didOpen", map[string]any{"textDocument": doc})
	}
	if err == nil {
		s.uri, s.text = uri, text
	}
	return err
}

func definitions(root string, result json.RawMessage) ([]lspbridge.Location, error) {
	type span struct{ Start position }
	type location struct {
		URI, TargetURI              string
		Range, TargetSelectionRange span
	}
	var all []location
	if len(result) > 0 && result[0] == '{' {
		all = make([]location, 1)
		if err := json.Unmarshal(result, &all[0]); err != nil {
			return nil, err
		}
	} else if err := json.Unmarshal(result, &all); err != nil {
		return nil, err
	}
	var defs []lspbridge.Location
	for _, loc := range all {
		uri, p := loc.URI, loc.Range.Start
		if loc.TargetURI != "" {
			uri, p = loc.TargetURI, loc.TargetSelectionRange.Start
		}
		if name := localFile(root, uri); name != "" {
			defs = append(defs, lspbridge.Location{Name: name, Line: p.Line, Character: p.Character})
		}
	}
	return defs, nil
}

func hover(result json.RawMessage) (string, error) {
	var h struct{ Contents any }
	if err := json.Unmarshal(result, &h); err != nil {
		return "", err
	}
	parts, ok := h.Contents.([]any)
	if !ok {
		parts = []any{h.Contents}
	}
	var lines []string
	for _, part := range parts {
		if m, ok := part.(map[string]any); ok {
			part = m["value"]
		}
		if text, ok := part.(string); ok {
			lines = append(lines, text)
		}
	}
	return strings.Join(lines, "\n"), nil
}
