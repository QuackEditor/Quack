package main

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSyncPush(t *testing.T) {
	ctx := context.Background()
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("commit", "--allow-empty", "-qm", "first")
	next := snapshotFor(t, root)
	p := pushReview{snapshot: next, target: next.Push}
	must(t, p.prepare(ctx))
	must(t, p.send(ctx, nil))
	run("switch", "--detach", s.Head)
	run("commit", "--allow-empty", "-qm", "rewrite")
	run("branch", "-f", s.Branch)
	run("switch", s.Branch)
	n := snapshotFor(t, root)
	p = pushReview{snapshot: n, target: n.Push}
	must(t, p.prepare(ctx))
	if p.send(ctx, nil) == nil {
		t.Fatal("normal push rewrote history")
	}
	p.force = true
	other := filepath.Join(t.TempDir(), "other")
	run("clone", "-b", s.Branch, p.url, other)
	run("-C", other, "commit", "--allow-empty", "-qm", "remote")
	run("-C", other, "push")
	if p.send(ctx, nil) == nil {
		t.Fatal("replaced unreviewed server commit")
	}
	run("fetch")
	if p.send(ctx, nil) == nil {
		t.Fatal("fetch bypassed lease")
	}
	n = snapshotFor(t, root)
	p = pushReview{snapshot: n, target: n.Push, force: true}
	must(t, p.prepare(ctx))
	must(t, p.send(ctx, nil))
	n = snapshotFor(t, root)
	if n.Push.ID != n.Head {
		t.Fatal(n)
	}
	p = pushReview{snapshot: n, target: n.target("origin", "new")}
	must(t, p.prepare(ctx))
	must(t, p.send(ctx, nil))
	n = snapshotFor(t, root)
	p = pushReview{snapshot: n, target: n.target("origin", "new"), delete: true}
	must(t, p.prepare(ctx))
	must(t, p.send(ctx, nil))
	if snapshotFor(t, root).Refs[p.target.ref()] != "" {
		t.Fatal("branch still there")
	}
}
