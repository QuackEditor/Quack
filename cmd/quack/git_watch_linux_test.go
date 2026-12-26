package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGitQuietIntervals(t *testing.T) {
	root, git := gitFixture(t)
	sub := filepath.Join(root, "sub")
	must(t, os.MkdirAll(filepath.Join(sub, "src"), 0700))
	name := filepath.Join(sub, "src", "x")
	must(t, os.WriteFile(name, []byte("one"), 0600))
	git("add", ".")
	git("commit", "-qm", "start")
	w := newGitWatch()
	defer w.close()
	arm := func() { w.arm(context.Background(), sub, "sub/") }
	arm()
	if w.fd < 0 {
		t.Skip("no local inotify coverage")
	}
	if !w.quiet(time.Now()) || w.quiet(time.Now().Add(2*time.Minute)) {
		t.Fatal("only skip scans within the quiet interval")
	}
	must(t, os.WriteFile(name, []byte("two"), 0600))
	if w.quiet(time.Now()) {
		t.Fatal("missed edit in a subdirectory")
	}
	arm()
	must(t, os.Mkdir(filepath.Join(sub, "new"), 0700))
	if w.quiet(time.Now()) {
		t.Fatal("new directory needs its own watch")
	}
	arm()
	must(t, os.WriteFile(filepath.Join(sub, "new", "test"), nil, 0600))
	if w.quiet(time.Now()) {
		t.Fatal("missed new untracked file")
	}
	must(t, os.WriteFile(filepath.Join(root, "outside"), nil, 0600))
	arm()
	git("add", "outside")
	if w.quiet(time.Now()) {
		t.Fatal("missed index change outside project")
	}
	w.close()
	arm()
	if w.quiet(time.Now()) {
		t.Fatal("a late worker reopened the watch")
	}
}

func TestGitWatchFallback(t *testing.T) {
	dir, _ := gitFixture(t)
	must(t, os.WriteFile(filepath.Join(dir, ".gitmodules"), nil, 0600))
	w := newGitWatch()
	defer w.close()
	w.arm(context.Background(), dir, "")
	if w.quiet(time.Now()) {
		t.Fatal("cannot assume submodule metadata lives in the worktree")
	}
}

type countErrContext struct {
	context.Context
	calls int
}

func (c *countErrContext) Err() error {
	c.calls++
	return c.Context.Err()
}

func TestGitWatchStopsOnFirstError(t *testing.T) {
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".git", "info"), 0700))
	must(t, os.MkdirAll(filepath.Join(root, "sub"), 0700))
	ctx := &countErrContext{Context: context.Background()}
	fd, err := watchCheckout(ctx, root, "")
	if fd >= 0 || err == nil {
		t.Fatalf("expected error without .git/refs, got fd=%d err=%v", fd, err)
	}
	if ctx.calls < 2 {
		t.Skip("local inotify watch could not be installed")
	}
	// Only .git and missing .git/refs should be attempted; .git/info and root must not be walked.
	if ctx.calls != 2 {
		t.Fatalf("continued walking after refs failed: %d add attempts", ctx.calls)
	}
}
