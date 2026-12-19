package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResultFileCommands(t *testing.T) {
	a := previewApp(t)
	a.search.set("l")
	a.output = make(chan result, 10)
	for _, name := range []string{"c.go", "a.go", "b.go", "a.go"} {
		a.output <- result{path: name, pos: 2}
		a.output <- result{path: name, pos: 3}
	}
	a.drain()
	paths, msg := a.matchingPaths()
	if paths != "c.go\na.go\nb.go" || !strings.Contains(msg, "in progress") {
		t.Fatal(paths, msg)
	}
	a.output <- result{problem: "First 3,000 matches · refine search"}
	close(a.output)
	a.drain()
	if _, msg = a.matchingPaths(); !strings.Contains(msg, "3,000") || strings.Contains(msg, "in progress") {
		t.Fatal(msg)
	}
	choose(t, a, "next matching file", nextMatchingFile)
	if a.activeName() != "c.go" || a.resultSelect != 1 {
		t.Fatal("initial result")
	}
	press(a, "F4", 0)
	if a.resultSelect != 2 {
		t.Fatal("step within file")
	}
	choose(t, a, "next matching file", nextMatchingFile)
	if a.activeName() != "a.go" || a.resultSelect != 4 {
		t.Fatal("skip file")
	}
	choose(t, a, "previous matching file", prevMatchingFile)
	if a.activeName() != "c.go" || a.resultSelect != 1 {
		t.Fatal("previous file")
	}
	a.stepResultFile(true)
	if a.activeName() != "a.go" || a.resultSelect != 10 {
		t.Fatal("wrap")
	}
	a.stepResultFile(false)
	if a.activeName() != "c.go" || a.resultSelect != 1 {
		t.Fatal("second a.go group")
	}
}

func TestCachedGitCommands(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	must(t, os.Mkdir(filepath.Join(a.root, "bbb"), 0700))
	a.git.paths = map[string]gitMark{
		"a.go": {kind: gitModified}, "a.old": {kind: gitRenamed},
		"b.go": {kind: gitDeleted}, "bbb": {kind: gitUntracked},
		"c.go": {kind: gitIgnored}, "d.go": {kind: gitAdded, staged: true},
		"missing": {kind: gitModified},
	}
	choose(t, a, "next changed file", nextChangedFile)
	if a.activeName() != "d.go" {
		t.Fatal(a.activeName())
	}
	a.stepChangedFile(false)
	if a.activeName() != "a.go" {
		t.Fatal("wrap")
	}
	choose(t, a, "previous changed file", prevChangedFile)
	if a.activeName() != "d.go" {
		t.Fatal("reverse")
	}
	g, d := &a.changes, a.doc()
	g.name, g.snapshot = a.activeName(), d.root
	g.hunks = []gitHunk{{line: 0, added: 1}, {line: d.root.lines(), removed: 1}}
	choose(t, a, "toggle current git", toggleChange)
	if g.open != &g.hunks[0] {
		t.Fatal("did not open inline change")
	}
	a.toggleChange()
	if g.open != nil {
		t.Fatal("did not close")
	}
	d.set(point(d.root.len()))
	a.toggleChange()
	if g.open != &g.hunks[1] {
		t.Fatal("EOF deletion")
	}
	a.closeHunk()
	g.due = time.Now()
	a.toggleChange()
	if g.open != nil {
		t.Fatal("stale comparison")
	}
	g.due = time.Time{}
	g.snapshot = tiny("previous")
	a.toggleChange()
	if g.open != nil {
		t.Fatal("stale snapshot")
	}
}
