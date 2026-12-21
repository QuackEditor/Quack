package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func syncFixture(t *testing.T) (string, func(...string)) {
	root, run := gitFixture(t)
	run("config", "user.name", "QuEdit")
	run("config", "user.email", "test@example.org")
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("base\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "root")
	bare := filepath.Join(t.TempDir(), "origin.git")
	run("init", "--bare", bare)
	run("remote", "add", "origin", bare)
	run("push", "-u", "origin", "HEAD")
	return root, run
}
func snapshotFor(t *testing.T, root string) syncSnapshot {
	t.Helper()
	s, err := syncRead(context.Background(), root, syncSnapshot{})
	must(t, err)
	return s
}
func TestSyncTargets(t *testing.T) {
	root, run := syncFixture(t)
	first := snapshotFor(t, root)
	if first.Pull.Count != 0 || first.Push.Count != 0 || first.Head == "" {
		t.Fatal(first)
	}
	run("remote", "add", "fork", t.TempDir())
	run("config", "branch.test/main.pushRemote", "fork")
	run("update-ref", "refs/remotes/fork/test/main", "HEAD")
	run("commit", "--allow-empty", "-qm", "mine")
	run("switch", "--detach", first.Head)
	run("commit", "--allow-empty", "-qm", "other")
	run("update-ref", "refs/remotes/origin/test/main", "HEAD")
	run("switch", "test/main")
	s := snapshotFor(t, root)
	if s.Pull.Count != 1 || s.Push.Count != 1 || s.Push.Remote != "fork" || s.Pull.Remote != "origin" {
		t.Fatal(s)
	}
	run("update-ref", s.Pull.ref(), "HEAD")
	next, err := syncRead(context.Background(), root, s)
	must(t, err)
	if next.Pull.Count != 0 || next.Push.Count != 1 {
		t.Fatal(next)
	}
}
