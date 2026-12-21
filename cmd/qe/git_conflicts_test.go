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
func TestSyncRenames(t *testing.T) {
	for _, both := range []bool{false, true} {
		ctx := context.Background()
		root, run := syncFixture(t)
		run("switch", "-c", "rename")
		run("mv", "a", "b")
		run("commit", "-qm", "theirs")
		run("switch", "test/main")
		run("mv", "a", "c")
		run("commit", "-qm", "mine")
		if _, e := gitRun(ctx, root, "", "merge", "rename"); e == nil {
			t.Fatal("no rename conflict")
		}
		s := snapshotFor(t, root)
		files, e := indexEntries(ctx, root, true)
		must(t, e)
		g := renameGroups(ctx, s, files)["a"]
		if g == nil || g.Left != "c" || g.Right != "b" {
			t.Fatal(files, g)
		}
		d, e := g.draft(ctx, s, "b", files)
		must(t, e)
		g.KeepBoth = both
		must(t, stagedConflict(ctx, root, d, true))
		v, e := indexEntries(ctx, root, false)
		must(t, e)
		if (v["c"][0].id != "") != both || v["b"][0].id == "" || len(v) > 2 {
			t.Fatal(v)
		}
	}
}
func TestSyncDeleteAndBinary(t *testing.T) {
	for _, binary := range []bool{false, true} {
		ctx := context.Background()
		root, run := syncFixture(t)
		run("switch", "-c", "topic")
		if binary {
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte{0, 3}, 0644))
		} else {
			run("rm", "a")
		}
		run("commit", "-qam", "topic")
		run("switch", "test/main")
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte{0, 5}, 0644))
		run("commit", "-qam", "mine")
		if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
			t.Fatal("missing conflict")
		}
		s := snapshotFor(t, root)
		m, e := indexEntries(ctx, root, true)
		must(t, e)
		d, e := readConflict(ctx, s, "a", m["a"])
		must(t, e)
		if d.Left.text() || d.Right.text() {
			t.Fatal("unexpected text")
		}
		d.Result = d.Right
		must(t, stagedConflict(ctx, root, d, true))
		v, e := diskVersion(root, "a")
		must(t, e)
		if !v.same(d.Right) {
			t.Fatal(v)
		}
	}
}
