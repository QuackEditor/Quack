package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/lsphover"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func TestGoServerDiscovery(t *testing.T) {
	root := t.TempDir()
	goBin := filepath.Join(runtime.GOROOT(), "bin")
	t.Setenv("PATH", goBin)
	t.Setenv("GOENV", "off")
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", root+string(os.PathListSeparator)+t.TempDir())
	name := "gopls"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	install := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(dir, name)
		if err := os.WriteFile(want, nil, 0755); err != nil {
			t.Fatal(err)
		}
		loc, err := (toolpath.Lookup{}).Resolve("", "gopls")
		if err != nil || loc.Path != want {
			t.Fatalf("want %s, got %v %v", want, loc, err)
		}
	}
	install(filepath.Join(root, "bin"))
	t.Setenv("GOBIN", filepath.Join(root, "custom bin"))
	install(os.Getenv("GOBIN"))
	first := filepath.Join(root, "first")
	t.Setenv("PATH", first+string(os.PathListSeparator)+goBin)
	install(first)
}

func TestProjectTypeScript(t *testing.T) {
	p := project{root: t.TempDir()}
	bin := filepath.Join(p.root, "node_modules", "typescript", "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	launcher := filepath.Join(bin, "tsc")
	for _, file := range []string{"tsc", "typescript-language-server", "typescript-language-server.exe"} {
		if err := os.WriteFile(filepath.Join(bin, file), nil, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"6.0.3", "7.1.2"} {
		data := fmt.Sprintf(`{"name":"typescript","version":%q}`, version)
		if err := os.WriteFile(filepath.Join(bin, "..", "package.json"), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		lang, command, args := p.languageFor("src/view.tsx", toolpath.Lookup{})
		want, flags := "typescript-language-server", []string{"--stdio"}
		if version == "7.1.2" {
			_, selected, opts := p.languageFor("src/view.tsx", toolpath.Lookup{Override: launcher})
			if selected != "tsc" || !slices.Equal(opts, []string{"--lsp", "--stdio"}) {
				t.Fatal(selected, opts)
			}
		}
		if lang != "typescriptreact" || command != want || !slices.Equal(args, flags) {
			t.Fatal(version, lang, command, args)
		}
	}
}

func TestLocationsAndHover(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "x #%.go")
	uri := fileURI(path)
	if localFile(root, uri) != "x #%.go" || localFile(root, fileURI(filepath.Join(root, "..", "out.go"))) != "" || localFile(root, "https://invalid/") != "" {
		t.Fatal("bad project URI conversion", uri)
	}
	for _, input := range []string{
		`{"uri":%q,"range":{"start":{"line":2,"character":4}}}`,
		`[{"targetUri":%q,"targetSelectionRange":{"start":{"line":2,"character":4}}}]`,
	} {
		d, err := definitions(root, []byte(fmt.Sprintf(input, uri)))
		if err != nil || len(d) != 1 || d[0] != (lspbridge.Location{Name: "x #%.go", Line: 2, Character: 4}) {
			t.Fatal(d, err)
		}
	}
	if p := lspbridge.EndPosition("line\r\n\t😀é"); p != (position{Line: 1, Character: 4}) {
		t.Fatal(p)
	}
	for input, want := range map[string]string{
		`{"contents":[{"language":"go","value":"func f()"},"docs"]}`: "func f()\ndocs",
		`{"contents":{"kind":"plaintext","value":"hi"}}`:             "hi",
		`{"contents":"info"}`: "info",
		`null`:                "",
	} {
		got, err := lsphover.Decode([]byte(input), "go")
		if err != nil || lspbridge.CompactHover(got).Hover != want {
			t.Fatal(got, err)
		}
	}
}

// Run the test binary as a real stdio server with no external tools installed.
func TestServerProcess(t *testing.T) {
	if os.Getenv("QUACK_TEST_SERVER") != "1" {
		return
	}
	r := bufio.NewReader(os.Stdin)
	s := server{in: os.Stdout}
	for _, method := range []string{"initialize", "initialized", "textDocument/didOpen", "textDocument/hover", "textDocument/foldingRange", "textDocument/didChange", "textDocument/definition", "textDocument/diagnostic", "shutdown", "exit"} {
		m, err := readMessage(r)
		if err != nil || m.Method != method {
			os.Exit(2)
		}
		switch method {
		case "initialize":
			s.send(map[string]any{"id": "config", "method": "workspace/configuration", "params": map[string]any{"items": []any{1, 2}}})
			reply, err := readMessage(r)
			if err != nil || string(reply.Result) != "[null,null]" {
				os.Exit(3)
			}
			if !strings.Contains(string(m.Params), `"publishDiagnostics":{"versionSupport":true}`) || !strings.Contains(string(m.Params), `"diagnostic":{}`) {
				os.Exit(5)
			}
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"capabilities": map[string]any{
				"textDocumentSync":     map[string]any{"change": 2, "save": map[string]bool{"includeText": true}},
				"diagnosticProvider":   map[string]string{"identifier": "test"},
				"foldingRangeProvider": true,
			}}})
		case "textDocument/hover":
			s.notify("textDocument/publishDiagnostics", json.RawMessage(`{"uri":"file:///demo.go","version":1,"diagnostics":[{"message":"warning","severity":2,"code":"lint"},{"message":"hint","severity":4}]}`))
			s.send(map[string]any{"id": m.ID, "result": map[string]string{"contents": "first"}})
		case "textDocument/foldingRange":
			if !strings.Contains(string(m.Params), "file:///demo.go") {
				os.Exit(9)
			}
			s.send(map[string]any{"id": m.ID, "result": []map[string]int{{"startLine": 0, "endLine": 1}}})
		case "textDocument/didChange":
			if !strings.Contains(string(m.Params), `"end":{"line":1,"character":4}`) {
				os.Exit(4)
			}
		case "textDocument/definition":
			s.notify("textDocument/publishDiagnostics", json.RawMessage(`{"uri":"file:///demo.go","version":1,"diagnostics":[{"message":"stale"}]}`))
			s.send(map[string]any{"id": "refresh", "method": "workspace/diagnostic/refresh"})
			if reply, err := readMessage(r); err != nil || string(reply.Result) != "null" {
				os.Exit(6)
			}
			s.send(map[string]any{"id": m.ID, "result": []any{}})
		case "textDocument/diagnostic":
			if !strings.Contains(string(m.Params), `"identifier":"test"`) {
				os.Exit(7)
			}
			s.send(map[string]any{"id": m.ID, "result": json.RawMessage(`{"kind":"full","items":[{"severity":1,"code":2322,"message":"bad type","source":"ts"}]}`)})
		case "shutdown":
			s.send(map[string]any{"id": m.ID, "result": nil})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestServerSession(t *testing.T) {
	t.Setenv("QUACK_TEST_SERVER", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := startCommand(exec.Command(os.Args[0], "-test.run=^TestServerProcess$"), map[string]string{"uri": fileURI(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		s.close()
		if !s.cmd.ProcessState.Success() {
			t.Error(s.cmd.ProcessState)
		}
	}()
	if err := s.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.save || !s.saveText {
		t.Fatal("server requested notifications with saved text")
	}
	for i, text := range []string{"a\r\n\t😀z", "a\r\n\t😀z", "changed"} {
		if err := s.syncDraft("file:///demo.go", "go", text); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			body, err := s.call(ctx, "textDocument/hover", nil)
			if err != nil || string(body) != `{"contents":"first"}` {
				t.Fatal(string(body), err)
			}
			// A publish can arrive before quack has subscribed to this draft.
			if !s.folding {
				t.Fatal("missing fold capability")
			}
			s.diagnosticURI = "file:///demo.go"
			results, stop := s.requestFolds(ctx, 11)
			defer stop()
			select {
			case report := <-results:
				if report.Revision != 11 || len(report.Ranges) != 1 || report.Ranges[0].EndLine != 1 {
					t.Fatal(report)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			s.diagnostics.focus("file:///demo.go", 11)
			r := s.diagnostics.report()
			if len(s.diagnostics.changed) != 1 || r == nil || r.Revision != 11 || len(r.Items) != 1 || r.Items[0].Severity != lspbridge.Warning || r.Items[0].Code != "lint" {
				t.Fatal("lost published warning", r)
			}
			<-s.diagnostics.changed
		}
	}
	s.diagnosticURI = "file:///demo.go"
	s.diagnostics.focus(s.diagnosticURI, 12)
	if _, err := s.call(ctx, "textDocument/definition", nil); err != nil {
		t.Fatal(err)
	}
	if s.diagnostics.report() != nil || len(s.diagnostics.changed) != 0 || len(s.diagnostics.refresh) != 1 {
		t.Fatal("accepted stale diagnostics or lost refresh")
	}
	if err := s.pullDiagnostics(ctx); err != nil {
		t.Fatal(err)
	}
	r := s.diagnostics.report()
	if r == nil || r.Revision != 12 || len(r.Items) != 1 || r.Items[0].Severity != lspbridge.Error || r.Items[0].Code != "2322" {
		t.Fatal("lost pulled error", r)
	}
	s.diagnostics.publish(s.diagnosticURI, nil, nil)
	if cleared := s.diagnostics.report(); cleared == nil || len(cleared.Items) != 0 {
		t.Fatal("empty report did not clear errors")
	}
}

// A server may write more than its pipe holds before it reads again.
func TestServerRequestDuringWrite(t *testing.T) {
	input, in := io.Pipe()
	output, out := io.Pipe()
	s := server{cmd: &exec.Cmd{}, in: in, disconnected: make(chan struct{}), done: make(chan struct{})}
	go s.receive(bufio.NewReader(output))
	defer func() {
		input.Close()
		out.Close()
		<-s.done
	}()
	go s.notify("textDocument/didOpen", nil)
	first := make([]byte, 1)
	if _, err := io.ReadFull(input, first); err != nil { // the notification is now half written
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		fake := server{in: out}
		fake.send(map[string]any{"id": "create", "method": "window/workDoneProgress/create"})
		written <- fake.notify("$/progress", nil)
	}()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stopped reading the server while a write to it waits")
	}
	r := bufio.NewReader(io.MultiReader(bytes.NewReader(first), input))
	if m, err := readMessage(r); err != nil || m.Method != "textDocument/didOpen" {
		t.Fatal(m.Method, err)
	}
	if m, err := readMessage(r); err != nil || string(m.ID) != `"create"` || string(m.Result) != "null" {
		t.Fatal("no answer to the server's request", string(m.ID), err)
	}
}

func TestDiagnosticSave(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	s := server{in: struct {
		io.Writer
		io.Closer
	}{&out, nil}, save: true, saveText: true}
	q := lspbridge.Request{Action: lspbridge.Diagnostics, Name: "main.go", Text: "package main", Saved: true}
	if err := s.syncWorkspace(root, q); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(&out)
	for _, method := range []string{"textDocument/didOpen", "textDocument/didSave"} {
		m, err := readMessage(r)
		if err != nil || m.Method != method || !bytes.Contains(m.Params, []byte(`"text":"package main"`)) {
			t.Fatal("wrong save notification", m.Method, string(m.Params), err)
		}
	}
	q.Saved = false
	if err := s.syncWorkspace(root, q); err != nil || r.Buffered()+out.Len() != 0 {
		t.Fatal("duplicate save notification", err)
	}
}

func TestIdleExit(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	out, reply := io.Pipe()
	defer out.Close()
	var p project
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer reply.Close()
		defer r.Close()
		p.serve(r, reply, 100*time.Millisecond)
	}()
	if err := json.NewEncoder(w).Encode(lspbridge.Request{Action: lspbridge.Hover, Name: "test.unknown"}); err != nil {
		t.Fatal(err)
	}
	var result lspbridge.Reply
	if err := json.NewDecoder(out).Decode(&result); err != nil || result.Error == "" {
		t.Fatal(result, err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("helper did not exit after idle timeout")
	}
}

func TestWorkspaceEdits(t *testing.T) {
	root := t.TempDir()
	uri := fileURI(filepath.Join(root, "main.ts"))
	s := server{drafts: map[string]openDraft{uri: {version: 2}}}
	edit := `{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":9}},"newText":"answer"}`
	for _, format := range []string{
		`{"changes":{%q:[%s]}}`,
		`{"documentChanges":[{"textDocument":{"uri":%q,"version":2},"edits":[%s]}]}`,
	} {
		m, err := s.workspaceEdits(root, []byte(fmt.Sprintf(format, uri, edit)))
		if err != nil || len(m["main.ts"]) != 1 || m["main.ts"][0].NewText != "answer" || m["main.ts"][0].Range.End.Character != 9 {
			t.Fatal(m, err)
		}
	}
	for _, input := range []string{
		`{"documentChanges":[{"kind":"delete","uri":"file:///bad"}]}`,
		fmt.Sprintf(`{"documentChanges":[{"textDocument":{"uri":%q,"version":1},"edits":[%s]}]}`, uri, edit),
		fmt.Sprintf(`{"changes":{%q:[%s],"file:///outside.ts":[%s]}}`, uri, edit, edit),
	} {
		if _, err := s.workspaceEdits(root, []byte(input)); err == nil {
			t.Fatal("unsafe workspace edit", input)
		}
	}
}

func TestServerURISpelling(t *testing.T) {
	root, name := t.TempDir(), filepath.Join("c++ é", "a(1).cpp")
	uri := fileURI(filepath.Join(root, name))
	for _, tc := range []struct {
		uri  string
		same bool
	}{
		{uri, true},
		{strings.ReplaceAll(uri, "+", "%2B"), true},
		{strings.NewReplacer("%28", "(", "%29", ")", "%C3%A9", "%c3%a9").Replace(uri), true},
		{strings.Replace(uri, "file:///C:", "file:///c%3A", 1), true}, // differs on Windows only
		{strings.Replace(uri, "file://", "file://localhost", 1), true},
		{strings.Replace(uri, "file://", "file://other", 1), false},
		{uri + "%zz", false},
		{"", false},
	} {
		var out bytes.Buffer
		s := server{cmd: &exec.Cmd{}, disconnected: make(chan struct{}), done: make(chan struct{})}
		s.in = struct {
			io.Writer
			io.Closer
		}{&out, nil}
		s.drafts = map[string]openDraft{uri: {version: 2}}
		s.diagnostics.track(uri, 2)
		s.diagnostics.focus(uri, 1)
		report := map[string]any{"uri": tc.uri, "version": 2, "diagnostics": []any{map[string]string{"message": "bad type"}}}
		if err := s.notify("textDocument/publishDiagnostics", report); err != nil {
			t.Fatal(err)
		}
		s.receive(bufio.NewReader(&out))
		if r := s.diagnostics.report(); (r != nil && len(r.Items) == 1) != tc.same {
			t.Errorf("%q: diagnostics %+v", tc.uri, r)
		}
		edit := fmt.Sprintf(`{"documentChanges":[{"textDocument":{"uri":%q,"version":2},"edits":[{"newText":"b"}]}]}`, tc.uri)
		if m, err := s.workspaceEdits(root, []byte(edit)); (err == nil && len(m[name]) == 1) != tc.same {
			t.Errorf("%q: rename %+v %v", tc.uri, m, err)
		}
	}
}

// Like gopls, keep the text read at startup until a file is opened or closed.
func TestRenameServerProcess(t *testing.T) {
	root := os.Getenv("QUACK_RENAME_ROOT")
	if root == "" {
		return
	}
	type document struct {
		URI, Text string
		Version   int
	}
	load := func(uri string) document {
		data, _ := os.ReadFile(filepath.Join(root, localFile(root, uri)))
		return document{URI: uri, Text: string(data)}
	}
	b, c := fileURI(filepath.Join(root, "b.go")), fileURI(filepath.Join(root, "c.go"))
	docs := map[string]document{b: load(b), c: load(c)}
	r := bufio.NewReader(os.Stdin)
	s := server{in: os.Stdout}
	for {
		m, err := readMessage(r)
		if err != nil {
			os.Exit(1)
		}
		var p struct {
			TextDocument   document
			ContentChanges []struct{ Text string }
		}
		json.Unmarshal(m.Params, &p)
		uri := p.TextDocument.URI
		switch m.Method {
		case "initialize":
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"capabilities": struct{}{}}})
		case "textDocument/didOpen":
			docs[uri] = p.TextDocument
		case "textDocument/didChange":
			p.TextDocument.Text = p.ContentChanges[0].Text
			docs[uri] = p.TextDocument
		case "textDocument/didClose":
			docs[uri] = load(uri)
		case "textDocument/rename":
			var changes []any
			for uri, d := range docs {
				at := strings.Index(d.Text, "hello")
				// The current text of one file can lead to uses in another.
				if at < 0 || uri == c && docs[b].Version == 0 {
					continue
				}
				edit := map[string]any{"newText": "answer", "range": map[string]position{
					"start": lspbridge.EndPosition(d.Text[:at]), "end": lspbridge.EndPosition(d.Text[:at+5]),
				}}
				changes = append(changes, map[string]any{
					"textDocument": map[string]any{"uri": uri, "version": d.Version}, "edits": []any{edit},
				})
			}
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"documentChanges": changes}})
		case "shutdown":
			s.send(map[string]any{"id": m.ID, "result": nil})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestRenameChangedFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell launcher")
	}
	root, bin := t.TempDir(), t.TempDir()
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bin, "gopls"), "#!/bin/sh\nexec \"$QUACK_RENAME_EXE\" -test.run=^TestRenameServerProcess$\n", 0700)
	t.Setenv("PATH", bin)
	t.Setenv("QUACK_RENAME_EXE", os.Args[0])
	t.Setenv("QUACK_RENAME_ROOT", root)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	texts := map[string]string{"a.go": "hello\n", "b.go": "hello world\n", "c.go": "say hello\n"}
	for name, text := range texts {
		write(filepath.Join(root, name), text, 0600)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := project{root: root}
	defer p.close()
	q := lspbridge.Request{Action: lspbridge.Diagnostics, Name: "a.go", Text: texts["a.go"]}
	if _, err := p.query(ctx, q); err == nil || p.active != nil {
		t.Fatal("started gopls without approval")
	}
	q.Approved, _ = q.Lookup.Resolve(root, "gopls")
	original := q.Approved
	q.Approved.Target += ".changed"
	if _, err := p.query(ctx, q); err == nil || p.active != nil {
		t.Fatal("started gopls with a different target")
	}
	q.Approved = original
	if _, err := p.query(ctx, q); err != nil { // start the server before the files change
		t.Fatal(err)
	}
	q.Action, q.NewName = lspbridge.Rename, "answer"
	if err := os.Remove(filepath.Join(root, "c.go")); err != nil {
		t.Fatal(err)
	}
	if r, err := p.query(ctx, q); err == nil || !strings.Contains(err.Error(), "c.go") {
		t.Error("renamed in a missing file", r.Edits, err)
	}
	write(filepath.Join(root, "c.go"), texts["c.go"], 0600)
	for _, tc := range []struct{ disk, draft string }{
		{"hello world\n", ""},
		{"// 😀 other\n\tsay hello world\n", ""},
		{"other world\n\n\nhello\n", ""},
		{"\ufeffhello world\n", ""},
		{"other world\n", "unsaved\nhello\n"},
	} {
		write(filepath.Join(root, "b.go"), tc.disk, 0600)
		// The editor counts from behind a byte order mark.
		texts["b.go"], q.Drafts = strings.TrimPrefix(tc.disk, "\ufeff"), nil
		if tc.draft != "" {
			texts["b.go"], q.Drafts = tc.draft, map[string]string{"b.go": tc.draft}
		}
		r, err := p.query(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for name, text := range texts {
			at := strings.Index(text, "hello")
			want := lspbridge.TextEdit{NewText: "answer"}
			want.Range.Start, want.Range.End = lspbridge.EndPosition(text[:at]), lspbridge.EndPosition(text[:at+5])
			if got := r.Edits[name]; len(got) != 1 || got[0] != want {
				t.Errorf("%s %q: got %+v, want %+v", name, text, got, want)
			}
		}
	}
}
