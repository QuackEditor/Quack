package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHistoryFullSearch(t *testing.T) {
	root, _ := gitFixture(t)
	var data strings.Builder
	for i := 0; i < historyPage+4; i++ {
		message := fmt.Sprintf("commit %d", i)
		if i == 0 {
			message += "\n\nUnique body needle"
		}
		fmt.Fprintf(&data, "commit refs/heads/test/main\ncommitter QuEdit <test@example.org> %d +0000\ndata %d\n%s\n\n", 1700000000+i, len(message), message)
	}
	_, err := gitRun(context.Background(), root, data.String(), "fast-import", "--quiet")
	must(t, err)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	graph := a.history
	graph.row = 6
	graph.selected = 9
	press(a, "F", ctrl)
	if a.focus != "historyQuery" {
		t.Fatal(a.focus)
	}
	a.typed("stale")
	press(a, "A", ctrl)
	a.typed("author:QuEdit unique body")
	waitHistory(t, a)
	if h := a.history; h.graph != graph || len(h.rows) != 1 || h.rows[0].subject != "commit 0" {
		t.Fatal("failed search", h.query.text, h.err, len(h.rows))
	}
	id := a.history.rows[0].id
	press(a, "Return", 0)
	waitHistory(t, a)
	if v := a.inspection(); v == nil || v.id != id {
		t.Fatal(v)
	}
	press(a, "Escape", 0)
	if a.history.query.text != "author:QuEdit unique body" {
		t.Fatal("lost query")
	}
	press(a, "Escape", 0)
	if a.history != graph || a.history.row != 6 || a.history.selected != 9 {
		t.Fatal("lost graph")
	}
	press(a, "F", ctrl)
	a.typed(id[:9])
	waitHistory(t, a)
	if len(a.history.rows) != 1 || a.history.rows[0].id != id {
		t.Fatal("hash")
	}
	press(a, "A", ctrl)
	a.typed("canceled query")
	a.closeHistory()
	a.pollHistory()
	if a.history != nil || a.focus == "historyQuery" {
		t.Fatal("closing a pending query left history active")
	}
}

func TestGitHistoryFileSearch(t *testing.T) {
	root, run := gitFixture(t)
	name := "outside [a].go"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("text\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "add")
	run("switch", "-qc", "other")
	run("mv", name, "new.go")
	run("commit", "-qm", "rename")
	run("switch", "-q", "test/main")
	dir := filepath.Join(root, "nested")
	must(t, os.Mkdir(dir, 0755))
	a := historyApp(t, dir)
	a.toggleHistory()
	waitHistory(t, a)
	press(a, "F", ctrl)
	a.typed("file:\"outside [a].go\"")
	waitHistory(t, a)
	if len(a.history.rows) != 2 || a.history.rows[0].subject != "rename" {
		t.Fatal(a.history.rows, a.history.err)
	}
	press(a, "Return", 0)
	waitHistory(t, a)
	if v := a.inspection(); v == nil || len(v.paths) != 1 || v.paths[0] != "new.go" || a.revision == nil {
		t.Fatal(v)
	}
}
