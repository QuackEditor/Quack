package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

//go:embed webview_bridge.js
var webBootstrap string

// Only the approved manifest chooses the file. The editor receives a ready
// to forward payload, never a path or HTML supplied by a running command.
func webEntry(dir string, m *extbridge.Manifest, data json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Run      uint64 `json:"run"`
		View     string `json:"view"`
		Location string `json:"location"`
		HTML     string `json:"html"`
	}
	if json.Unmarshal(data, &q) != nil || m.WebViews[q.View].Entry == "" {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "Declare this WebView in quack.json")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.FromSlash(m.WebViews[q.View].Entry)
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, extbridge.Errorf(extbridge.NotFound, "Missing WebView entry "+path)
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, extbridge.MaxText+1))
	if err != nil {
		return nil, err
	}
	if len(b) > extbridge.MaxText || !utf8.Valid(b) {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "WebView entries must be UTF-8 HTML up to 1 MiB")
	}
	prefix := "<!doctype html><meta charset=utf-8><script>" + webBootstrap + "</script>"
	q.HTML = base64.StdEncoding.EncodeToString(append([]byte(prefix), b...))
	return extbridge.Data(q), nil
}
