package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncRestoreThreeVersions(t *testing.T) {
	for _, save := range []bool{false, true} {
		t.Run(map[bool]string{true: "save", false: "draft"}[save], func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			ctx := context.Background()
			root, run := syncFixture(t)
			put := func(path, val string) { must(t, os.WriteFile(filepath.Join(root, path), []byte(val+"\n"), 0644)) }
			put("a", "100")
			run("commit", "-am", "base")
			s := snapshotFor(t, root)
			run("switch", "-c", "incoming")
			put("a", "110")
			put("new", "server")
			run("add", ".")
			run("commit", "-m", "remote")
			run("update-ref", s.Pull.ref(), "HEAD")
			run("switch", s.Branch)
			put("a", "120")
			run("add", "a")
			put("a", "130")
			if save {
				put("a", "140")
			}
			put("new", "mine")
			put("notes", "ignore")
			s = snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			if !p.selected["new"] || p.selected["notes"] {
				t.Fatal(p.selected)
			}
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Target: s.Pull.ID, Strategy: "ff", Selected: p.selected}
			if !save {
				r.Items = []restoreItem{{Path: "a", HasDraft: true, Disk: syncFile{Data: []byte("130\n")}, Draft: syncFile{Data: []byte("140\n")}}}
			}
			must(t, stashBeforePull(ctx, s, r, p))
			if r.Stash == "" {
				t.Fatal("missing recovery stash")
			}
			must(t, integrate(ctx, s, r))
			for i := 0; i < 10; i++ {
				r, e = loadSyncRecord(root)
				must(t, e)
				if r.Conflict != nil {
					d := r.Conflict
					d.Result = d.Right
					if d.Stage == "untracked" {
						r.nextItem().Destination = "new.local"
						d.Name = "new.local"
						d.Before = syncFile{}
					}
					must(t, r.restoreFiles(ctx, true))
				} else {
					must(t, r.restoreFiles(ctx, false))
				}
				if r.Conflict == nil && (r.nextItem() == nil || r.nextItem().Step == 3) {
					break
				}
			}
			verify := func(path, want string) {
				v, e := os.ReadFile(filepath.Join(root, path))
				must(t, e)
				if strings.TrimSpace(string(v)) != want {
					t.Fatalf("%s got %q want %q", path, v, want)
				}
			}
			verify("a", map[bool]string{false: "130", true: "140"}[save])
			verify("new", "server")
			verify("new.local", "mine")
			verify("notes", "ignore")
			out, e := gitRun(ctx, root, "", "show", ":a")
			must(t, e)
			if out != "120" {
				t.Fatal("wrong staged version", out)
			}
			if !save {
				a := &app{session: &session{root: root, state: filepath.Join(t.TempDir(), "session.json")}}
				must(t, a.restoreDraft(r, r.nextItem()))
				if d := a.Tabs[0].doc; !d.dirty() || string(d.root.read(0, d.root.len())) != "140\n" {
					t.Fatal("draft lost")
				}
				a.Tabs[0].doc.close()
			}
			put("other", "unrelated")
			run("stash", "push", "-u", "-m", "newer")
			must(t, dropOwnStash(ctx, r))
			log, e := gitRun(ctx, root, "", "stash", "list")
			must(t, e)
			if !strings.Contains(log, "newer") {
				t.Fatal("removed unrelated stash")
			}
		})
	}
}
func TestSyncResumeWrite(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, run := syncFixture(t)
	before, e := diskVersion(root, "a")
	must(t, e)
	after := syncFile{"100644", []byte("resumed\n")}
	r := &syncRecord{Root: root, Items: []restoreItem{{Path: "a", Step: 1}}, Pending: &syncIntent{"saved", "a", before, after}}
	must(t, r.save())
	must(t, putVersion(root, "a", before, after))
	r, e = loadSyncRecord(root)
	must(t, e)
	must(t, r.pendingWrite(context.Background(), r.nextItem()))
	if r.Pending != nil || r.Items[0].Step != 2 {
		t.Fatal("pending write replayed")
	}
	run("status", "--short")
}

func TestSyncResumeChecksCompletedLayers(t *testing.T) {
	root, run := syncFixture(t)
	ctx := context.Background()
	base, e := indexVersion(ctx, root, "a")
	must(t, e)
	r := &syncRecord{Root: root, Items: []restoreItem{{Path: "a", Step: 2, Staged: base, Saved: base}}}
	must(t, r.save())
	must(t, r.checkLayers(ctx))
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("external\n"), 0644))
	if err := r.restoreFiles(ctx, false); err == nil || !strings.Contains(err.Error(), "Saved") {
		t.Fatal(err)
	}
	run("add", "a")
	if err := r.restoreFiles(ctx, false); err == nil || !strings.Contains(err.Error(), "Staged") {
		t.Fatal(err)
	}
	rec, e := loadSyncRecord(root)
	must(t, e)
	if rec == nil || rec.Items[0].Step != 2 {
		t.Fatal("lost backup")
	}
}
func TestSyncStashDeletion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("rm", "a")
	for _, name := range []string{"new", "notes"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("mine"), 0644))
	}
	p := pullPlan{s: s, tracked: []string{"a"}, untracked: []string{"new", "notes"}, selected: map[string]bool{"new": true}}
	id, e := gitRun(ctx, root, "", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "incoming")
	must(t, e)
	s.Pull.ID = id
	r := &syncRecord{Root: root, Project: root, Selected: p.selected}
	must(t, stashBeforePull(ctx, s, r, p))
	v, e := diskVersion(root, "a")
	must(t, e)
	if v.Mode == "" {
		t.Fatal("deleted path still missing")
	}
	v, e = diskVersion(root, "notes")
	must(t, e)
	if string(v.Data) != "mine" {
		t.Fatal("moved unselected file")
	}
}
