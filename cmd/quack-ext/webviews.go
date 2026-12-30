package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strconv"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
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
	path := filepath.FromSlash(m.WebViews[q.View].Entry)
	b, err := localfile.ReadIn(dir, path, extbridge.MaxText)
	if err != nil && err != localfile.ErrTooLarge {
		return nil, extbridge.Errorf(extbridge.NotFound, "Missing WebView entry "+path)
	}
	if err != nil || !utf8.Valid(b) {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "WebView entries must be UTF-8 HTML up to 1 MiB")
	}
	if len(b) == 0 {
		b = []byte("<body></body>")
	}
	q.HTML = base64.StdEncoding.EncodeToString(b)
	return extbridge.Data(q), nil
}

// Install the bridge and initial theme before any extension styles or scripts.
func webDocument(html, theme string) string {
	prefix := `<!doctype html><meta charset=utf-8>
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; base-uri 'none'; form-action 'none'">
<style>html {
  color-scheme:var(--quack-scheme,normal);
  font-family:var(--quack-font,system-ui);
  font-size:var(--quack-size,16px);
}</style>
<script>` + webBootstrap
	if theme != "" {
		prefix += "\n;" + webDispatch(theme)
	}
	return prefix + "</script>" + html
}

// The argument is a validated base64 packet, safe inside an inline script.
func webDispatch(packet string) string {
	return "window.dispatchEvent(new CustomEvent('quack',{detail:" + strconv.Quote(packet) + "}))"
}
