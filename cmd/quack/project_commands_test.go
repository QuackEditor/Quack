package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGitPickerFiltersBeforeLimiting(t *testing.T) {
	a := previewApp(t)
	a.git.paths = map[string]gitMark{"z/Last.go": {kind: gitModified}}
	for i := 0; i < maxResults; i++ {
		a.git.paths["a/"+strconv.Itoa(i)] = gitMark{kind: gitUntracked}
	}
	a.openFilePicker(changedFiles)
	if got := a.picker.matches; len(got) != maxResults || got[0].name != "a/0" || got[len(got)-1].name >= "z/Last.go" {
		t.Fatal("expected the first page in path order")
	}
	a.typed("last")
	if got := a.picker.matches; len(got) != 1 || got[0].name != "z/Last.go" || got[0].id != pickGitFile {
		t.Fatal("missing match outside first page")
	}
}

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
		"a.go": {kind: gitModified, work: gitModified}, "a.old": {kind: gitRenamed, work: gitRenamed},
		"b.go": {kind: gitDeleted, work: gitDeleted}, "bbb": {kind: gitUntracked, work: gitUntracked},
		"c.go": {kind: gitIgnored}, "d.go": {kind: gitAdded, staged: true},
		"missing": {kind: gitModified, work: gitModified},
	}
	a.git.staged = map[string]stagedFile{"d.go": {kind: gitAdded}}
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

func TestShortcutAndFilePickers(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	choose(t, a, "Ctrl + /", existingKey)
	if contents(a.doc().root) != "// hello world\n" {
		t.Fatal("shortcut did not toggle comment")
	}
	a.open("b.go")
	choose(t, a, "unsaved tabs", unsavedTabs)
	if a.picker == nil || len(a.picker.matches) != 1 || a.picker.matches[0].name != "a.go" {
		t.Fatal("unsaved list")
	}
	press(a, "Return", 0)
	if a.activeName() != "a.go" {
		t.Fatal(a.activeName())
	}
	a.git.paths = map[string]gitMark{"a.go": {kind: gitModified}, "c.go": {kind: gitUntracked}, "b.go": {kind: gitDeleted}}
	choose(t, a, "git changed file", changedFiles)
	if len(a.picker.matches) != 2 {
		t.Fatal(a.picker.matches)
	}
	a.typed("c.go")
	press(a, "Return", 0)
	if a.activeName() != "c.go" {
		t.Fatal(a.activeName())
	}
	diff, ok := readHunks(strings.NewReader("@@ -1 +1 @@\n-old\n+new\n@@ -3,2 +3 @@\n-start\n-end\n+new\n"))
	if !ok {
		t.Fatal("diff")
	}
	a.changes = diffTracker{diffKey: diffKey{name: a.activeName(), snapshot: a.doc().root}, gitDiff: diff, open: &diff.hunks[1]}
	if a.originalLines() != "start\nend\n" {
		t.Fatal(a.originalLines())
	}
	a.changes.snapshot = nil
	if a.originalLines() != "" {
		t.Fatal("stale Git lines")
	}
}
