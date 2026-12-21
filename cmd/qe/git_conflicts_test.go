package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func divergedFixture(t *testing.T) (string, func(...string)) {
	root, run := syncFixture(t)
	for _, name := range []string{"topic", "test/main"} {
		if name == "topic" {
			run("switch", "-c", name)
		} else {
			run("switch", name)
		}
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte(name+"\n"), 0644))
		run("commit", "-am", name)
	}
	return root, run
}
func TestSyncThreePane(t *testing.T) {
	ctx := context.Background()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, _ := divergedFixture(t)
	if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
		t.Fatal("no conflict")
	}
	s := snapshotFor(t, root)
	files, e := indexEntries(ctx, root, true)
	must(t, e)
	d, e := readConflict(ctx, s, "a", files["a"])
	must(t, e)
	if s.Operation != "Merge" || string(d.Left.Data) != "test/main\n" || string(d.Right.Data) != "topic\n" {
		t.Fatal(d)
	}
	c := &mergeEditor{record: &syncRecord{Root: root, Conflict: d}}
	c.field.set(string(d.Result.Data))
	c.field.multiline = true
	c.accept(2)
	if c.field.text != "test/main\ntopic\n" || !c.save() {
		t.Fatal(c.field.text)
	}
	r, e := loadSyncRecord(root)
	must(t, e)
	must(t, stagedConflict(ctx, root, r.Conflict, true))
	left, e := indexEntries(ctx, root, true)
	must(t, e)
	if len(left) != 0 {
		t.Fatal(left)
	}
	out, e := gitRun(ctx, root, "", "show", ":a")
	must(t, e)
	if out != "test/main\ntopic" {
		t.Fatal(out)
	}
	if stagedConflict(ctx, root, r.Conflict, true) == nil {
		t.Fatal("accepted stale conflict")
	}
}
func TestSyncMergeBlocks(t *testing.T) {
	text := "a\n<<<<<<< left\nL\n||||||| base\nb\n=======\nR\n>>>>>>> right\nz\n"
	c := &mergeEditor{}
	c.field.set(strings.Repeat(text, 2))
	c.field.at = 0
	c.field.multiline = true
	c.accept(0)
	c.accept(1)
	if c.field.text != "a\nL\nz\na\nR\nz\n" {
		t.Fatal(c.field.text)
	}
}
