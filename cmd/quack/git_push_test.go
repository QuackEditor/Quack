package main

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSyncPush(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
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
	if _, e := p.receipt().verify(ctx, n, nil); e != nil {
		t.Fatal(e)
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
	if len(p.files.paths) != 1 || p.files.paths[0] != "a" {
		t.Fatal(p.files.paths)
	}
	must(t, p.send(ctx, nil))
	n = snapshotFor(t, root)
	p = pushReview{snapshot: n, target: n.target("origin", "new"), delete: true}
	must(t, p.prepare(ctx))
	must(t, p.send(ctx, nil))
	if snapshotFor(t, root).Refs[p.target.ref()] != "" {
		t.Fatal("branch still there")
	}
}

func TestSyncInterruptedPush(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, run := syncFixture(t)
	run("commit", "--allow-empty", "-qm", "lost response")
	s := snapshotFor(t, root)
	p := pushReview{snapshot: s, target: s.Push}
	must(t, p.prepare(ctx))
	must(t, p.receipt().record(s))
	run("push", "origin", "HEAD")
	pending, e := readReceipt(s)
	must(t, e)
	if pending == nil || *pending != p.receipt() {
		t.Fatal(pending)
	}
	if pending.record(s) == nil {
		t.Fatal("overwrote pending check")
	}
	status, e := pending.verify(ctx, s, nil)
	must(t, e)
	if status != "Server matches the requested update · "+s.Head[:7] {
		t.Fatal(status)
	}
	if r, e := readReceipt(s); e != nil || r != nil {
		t.Fatal(r, e)
	}
}
