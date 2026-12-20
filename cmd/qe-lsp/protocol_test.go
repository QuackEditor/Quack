package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qe/internal/lspbridge"
)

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
		lang, command, args := p.languageFor("src/view.tsx")
		want, flags := "typescript-language-server", []string{"--stdio"}
		if version == "7.1.2" {
			want, flags = "node", []string{launcher, "--lsp", "--stdio"}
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
	if p := endPosition("line\r\n\t😀é"); p != (position{Line: 1, Character: 4}) {
		t.Fatal(p)
	}
	for input, want := range map[string]string{
		`{"contents":[{"language":"go","value":"func f()"},"docs"]}`: "func f()\ndocs",
		`{"contents":{"kind":"plaintext","value":"hi"}}`:             "hi",
		`{"contents":"info"}`: "info",
		`null`:                "",
	} {
		got, err := hover([]byte(input))
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}

// Run the test binary as a real stdio server with no external tools installed.
func TestServerProcess(t *testing.T) {
	if os.Getenv("QE_TEST_SERVER") != "1" {
		return
	}
	r := bufio.NewReader(os.Stdin)
	s := server{in: os.Stdout}
	for _, method := range []string{"initialize", "initialized", "textDocument/didOpen", "textDocument/hover", "textDocument/didChange", "textDocument/definition", "shutdown", "exit"} {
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
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"capabilities": map[string]int{"textDocumentSync": 2}}})
		case "textDocument/hover":
			s.notify("textDocument/publishDiagnostics", nil)
			s.send(map[string]any{"id": m.ID, "result": map[string]string{"contents": "first"}})
		case "textDocument/didChange":
			if !strings.Contains(string(m.Params), `"end":{"line":1,"character":4}`) {
				os.Exit(4)
			}
		case "textDocument/definition":
			s.send(map[string]any{"id": m.ID, "result": []any{}})
		case "shutdown":
			s.send(map[string]any{"id": m.ID, "result": nil})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestServerSession(t *testing.T) {
	t.Setenv("QE_TEST_SERVER", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := startServer(os.Args[0], []string{"-test.run=^TestServerProcess$"}, map[string]string{"uri": fileURI(t.TempDir())})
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
	for i, text := range []string{"a\r\n\t😀z", "a\r\n\t😀z", "changed"} {
		if err := s.syncDraft("file:///demo.go", "go", text); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			body, err := s.call(ctx, "textDocument/hover", nil)
			if err != nil || string(body) != `{"contents":"first"}` {
				t.Fatal(string(body), err)
			}
		}
	}
	if _, err := s.call(ctx, "textDocument/definition", nil); err != nil {
		t.Fatal(err)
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
