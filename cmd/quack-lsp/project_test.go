package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestProjectReport(t *testing.T) {
	root := t.TempDir()
	uri := func(name string) string { return fileURI(filepath.Join(root, name)) }
	d := &diagnosticInbox{changed: make(chan struct{}, 1), project: make(chan struct{}, 1)}
	bad := []serverDiagnostic{{Diagnostic: lspbridge.Diagnostic{Message: "bad"}}}

	// A clean project still has to replace what an earlier server found.
	d.publish(uri("clean.go"), nil, nil)
	if len(d.project) != 1 {
		t.Fatal("no first report")
	}
	<-d.project
	if r := d.projectReport(root, "go"); !r.Reset || r.Group != "go" || len(r.Files) != 0 {
		t.Fatal("wrong first report", r)
	}
	d.publish(uri("clean.go"), nil, nil)
	if len(d.project) != 0 {
		t.Fatal("reported a file that never had problems")
	}

	d.track(uri("open.go"), 2)
	stale := 1
	d.publish(uri("open.go"), &stale, bad)
	d.publish(uri("closed.go"), nil, bad)
	d.publish(fileURI(filepath.Join(filepath.Dir(root), "outside.go")), nil, bad)
	r := d.projectReport(root, "go")
	if r.Reset || len(r.Files) != 1 || len(r.Files["closed.go"]) != 1 {
		t.Fatal("expected just the closed file in this project", r)
	}
	d.publish(uri("closed.go"), nil, nil)
	r = d.projectReport(root, "go")
	if items, ok := r.Files["closed.go"]; !ok || len(items) != 0 {
		t.Fatal("a fixed file was not cleared", r)
	}
}

func TestDiskChanges(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("same.go", "a")
	write("edit.go", "a")
	write("gone.go", "a")
	write("go.mod", "a")
	var out bytes.Buffer
	s := server{in: struct {
		io.Writer
		io.Closer
	}{&out, nil}}
	sync := func() {
		t.Helper()
		s.disk.next = time.Time{}
		if err := s.syncDisk(root, "go"); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	sync()
	if out.Len() != 0 {
		t.Fatal("reported files that did not change")
	}
	write("edit.go", "ab")
	write("go.mod", "ab")
	write("dir/new.go", "a")
	write("notes.txt", "a")
	write("node_modules/dep.go", "a")
	write(".cache/tmp.go", "a")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	sync()
	m, err := readMessage(bufio.NewReader(&out))
	if err != nil || m.Method != "workspace/didChangeWatchedFiles" {
		t.Fatal(m.Method, err)
	}
	var p struct {
		Changes []struct {
			URI  string
			Type int
		}
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range p.Changes {
		got = append(got, string(rune('0'+c.Type))+filepath.ToSlash(localFile(root, c.URI)))
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"1dir/new.go", "2edit.go", "2go.mod", "3gone.go"}) {
		t.Fatal(got)
	}
}

func TestOpenTabs(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.ts", "disk a")
	write("b.ts", "\ufeffdisk b")
	write("bad.ts", "\xff")
	write("c.go", "package c")
	var out bytes.Buffer
	s := server{in: struct {
		io.Writer
		io.Closer
	}{&out, nil}}
	sync := func(q lspbridge.Request) (got []string) {
		t.Helper()
		if err := s.syncWorkspace(root, q); err != nil {
			t.Fatal(err)
		}
		for r := bufio.NewReader(&out); r.Buffered()+out.Len() > 0; {
			m, err := readMessage(r)
			if err != nil {
				t.Fatal(err)
			}
			var p struct {
				TextDocument   struct{ URI, Text string }
				ContentChanges []struct{ Text string }
			}
			if err := json.Unmarshal(m.Params, &p); err != nil {
				t.Fatal(err)
			}
			text := p.TextDocument.Text
			if len(p.ContentChanges) > 0 {
				text = p.ContentChanges[0].Text
			}
			got = append(got, filepath.Base(m.Method)+" "+localFile(root, p.TextDocument.URI)+" "+text)
		}
		slices.Sort(got)
		return got
	}
	check := func(got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	q := lspbridge.Request{Name: "main.ts", Text: "draft", Open: []string{"a.ts", "b.ts", "bad.ts", "missing.ts", "c.go", "../out.ts"}}
	check(sync(q), "didOpen a.ts disk a", "didOpen b.ts disk b", "didOpen main.ts draft")
	check(sync(q))
	write("a.ts", "changed a")
	check(sync(q), "didChange a.ts changed a")
	// Editing a tab moves its text from the disk to the draft and back.
	q.Drafts = map[string]string{"a.ts": "edited"}
	q.Open = []string{"b.ts"}
	check(sync(q), "didChange a.ts edited")
	q.Drafts, q.Open = nil, []string{"a.ts"}
	check(sync(q), "didChange a.ts changed a", "didClose b.ts ")
}

// A late answer must not bring back problems of a closed or edited tab.
func TestLatePull(t *testing.T) {
	root := t.TempDir()
	d := &diagnosticInbox{changed: make(chan struct{}, 1), project: make(chan struct{}, 1)}
	uri := fileURI(filepath.Join(root, "a.ts"))
	bad := []serverDiagnostic{{Diagnostic: lspbridge.Diagnostic{Message: "bad"}}}
	files := func() int { return len(d.projectReport(root, "typescript").Files) }
	d.track(uri, 1)
	d.answer(uri, 1, bad)
	if files() != 1 {
		t.Fatal("lost an answer")
	}
	d.track(uri, 2)
	d.answer(uri, 1, bad)
	d.track(uri, 0)
	d.answer(uri, 2, bad)
	if files() != 0 {
		t.Fatal("accepted a late answer")
	}
}

// Servers that wait to be asked get a request for every tab.
func TestPullOpenTabs(t *testing.T) {
	input, in := io.Pipe()
	output, out := io.Pipe()
	s := &server{cmd: &exec.Cmd{Args: []string{"test"}}, in: in, pending: make(map[int]chan message), disconnected: make(chan struct{}), done: make(chan struct{}), provider: &struct{ Identifier string }{}}
	s.diagnostics.project = make(chan struct{}, 1)
	go s.receive(bufio.NewReader(output))
	defer func() {
		s.cancelPull()
		input.Close()
		out.Close()
		<-s.done
	}()
	go func() {
		fake, r := server{in: out}, bufio.NewReader(input)
		for {
			m, err := readMessage(r)
			if err != nil {
				return
			}
			if m.Method == "textDocument/diagnostic" {
				fake.send(map[string]any{"id": m.ID, "result": json.RawMessage(`{"kind":"full","items":[{"message":"bad"}]}`)})
			}
		}
	}()
	root := t.TempDir()
	for _, name := range []string{"a.ts", "b.ts"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.syncWorkspace(root, lspbridge.Request{Name: "main.ts", Open: []string{"a.ts", "b.ts"}}); err != nil {
		t.Fatal(err)
	}
	s.pullOpen(context.Background())
	found := map[string]bool{}
	for deadline := time.After(5 * time.Second); len(found) < 2; {
		select {
		case <-s.diagnostics.project:
			for name := range s.diagnostics.projectReport(root, "typescript").Files {
				found[name] = true
			}
		case <-deadline:
			t.Fatal("missing answers", found)
		}
	}
}
