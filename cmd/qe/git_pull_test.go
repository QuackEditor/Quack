package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncPullBehaviors(t *testing.T) {
	for _, strategy := range []string{"ff", "review", "merge", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			ctx := context.Background()
			root, run := syncFixture(t)
			s := snapshotFor(t, root)
			run("switch", "-c", "incoming")
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte("updated\n"), 0644))
			run("commit", "-am", "remote")
			run("update-ref", s.Pull.ref(), "HEAD")
			run("switch", s.Branch)
			must(t, os.WriteFile(filepath.Join(root, "b"), []byte("local\n"), 0644))
			run("add", "b")
			if strategy != "ff" {
				run("commit", "-m", "local")
			}
			s = snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			if len(p.blocked) > 0 {
				t.Fatal(p.blocked)
			}
			p, e = planPull(ctx, s, map[string]*tab{"a": {}})
			must(t, e)
			if len(p.blocked) == 0 {
				t.Fatal("draft ignored")
			}
			r := &syncRecord{Root: root, Head: s.Head, Strategy: strategy, Target: s.Pull.ID}
			must(t, integrate(ctx, s, r))
			after := snapshotFor(t, root)
			if strategy == "review" {
				if after.Operation != "Merge" || after.Head != s.Head {
					t.Fatal("committed before review")
				}
				run("merge", "--abort")
				return
			}
			if after.Head == s.Head || after.Pull.Count != 0 {
				t.Fatal(after)
			}
			out, e := gitRun(ctx, root, "", "show", ":b")
			must(t, e)
			if out != "local" {
				t.Fatal(out)
			}
			if r, e := loadSyncRecord(root); e != nil || r != nil {
				t.Fatal(r, e)
			}
		})
	}
}
