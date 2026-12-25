package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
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
