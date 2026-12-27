package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func syncFixture(t *testing.T) (string, func(...string)) {
	root, run := gitFixture(t)
	run("config", "user.name", "Quack")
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

func TestSyncRefreshRepaint(t *testing.T) {
	root, git := syncFixture(t)
	a := &app{session: &session{root: root}, gitView: &gitView{}, focused: true}
	a.git.branch = "test/main"
	refresh := func(want bool) {
		t.Helper()
		a.syncUI.next = time.Time{}
		a.paint = false
		a.pollSync(time.Now())
		if a.syncUI.busy == nil || a.paint {
			t.Fatal("expected a silent sync refresh")
		}
		deadline := time.Now().Add(5 * time.Second)
		for a.syncUI.busy != nil && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			a.pollSync(time.Now())
		}
		if a.syncUI.busy != nil || a.notice != "" || a.paint != want {
			t.Fatalf("refresh paint = %v, want %v, notice %q", a.paint, want, a.notice)
		}
	}
	refresh(true)
	refresh(false)
	git("commit", "--allow-empty", "-qm", "advance")
	refresh(true)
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
func TestSyncBranchProtection(t *testing.T) {
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("branch", "draft")
	must(t, branchCheck(context.Background(), s, "draft", s.Head))
	other := filepath.Join(t.TempDir(), "worktree")
	run("worktree", "add", other, "draft")
	if branchCheck(context.Background(), s, "draft", s.Head) == nil {
		t.Fatal("allowed modification of checked-out branch")
	}
	run("worktree", "remove", other)
	run("commit", "--allow-empty", "-qm", "advance")
	run("branch", "-f", "draft", "HEAD")
	if branchCheck(context.Background(), s, "draft", s.Head) == nil {
		t.Fatal("moved branch accepted")
	}
	for _, addr := range []string{
		"-o",
		"ext::bad",
		"ext::sh -c echo[0]",
		"foo::bar[0]",
		"ext::https://example.org/repo",
		"ext::[::1]:repo",
		"[ext::bad]:repo",
		"https://user:token@example.org/repo",
		"https://example.org/repo?secret=token",
	} {
		if checkRemoteURL(addr) == nil {
			t.Fatal(addr)
		}
	}
	for _, addr := range []string{
		"git@example.org:repo",
		"git@[::1]:repo",
		"[2001:db8::1]:org/repo.git",
		"./repos/[archive]::backup.git",
		"./[archive]/release::notes.git",
		"ssh://git@[2001:db8::1]:2222/repo",
		"https://[::1]/repo",
		"ssh://git@example.org/repo",
		"https://example.org/repo",
	} {
		must(t, checkRemoteURL(addr))
	}
}

func TestHasRemoteHelper(t *testing.T) {
	for _, addr := range []string{
		"ext::bad",
		"ext::sh -c echo[0]",
		"foo::bar[0]",
		"ext::https://example.org/repo",
		"ext::[::1]:repo",
	} {
		helper, err := hasRemoteHelper(addr)
		if !helper || err != nil {
			t.Fatalf("hasRemoteHelper(%q) = (%v, %v), want (true, nil)", addr, helper, err)
		}
		if err := checkRemoteURL(addr); err == nil || err.Error() != "Remote helpers are not supported" {
			t.Fatalf("checkRemoteURL(%q) = %v, want remote helper error", addr, err)
		}
	}
	for _, addr := range []string{
		"git@example.org:repo",
		"git@[::1]:repo",
		"[2001:db8::1]:org/repo.git",
		"./repos/[archive]::backup.git",
		"./[archive]/release::notes.git",
		"https://[::1]/repo",
	} {
		helper, err := hasRemoteHelper(addr)
		if helper || err != nil {
			t.Fatalf("hasRemoteHelper(%q) = (%v, %v), want (false, nil)", addr, helper, err)
		}
		must(t, checkRemoteURL(addr))
	}
	for _, tc := range []struct {
		addr string
		want string
	}{
		{"::bad", "unexpected ::"},
		{"user@host::repo", "unexpected ::"},
		{"[::1]", "malformed bracketed remote host"},
		{"[::1]:", "empty remote path"},
		{"[ext::bad]:repo", "invalid IPv6 host"},
		{"[127.0.0.1]::repo", "not IPv6"},
	} {
		helper, err := hasRemoteHelper(tc.addr)
		if helper || err == nil {
			t.Fatalf("hasRemoteHelper(%q) = (%v, %v), want (false, error)", tc.addr, helper, err)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("hasRemoteHelper(%q) error = %q, want substring %q", tc.addr, err, tc.want)
		}
		got := checkRemoteURL(tc.addr)
		if got == nil || !strings.HasPrefix(got.Error(), "Invalid remote address · ") || !strings.Contains(got.Error(), tc.want) || errors.Unwrap(got) == nil {
			t.Fatalf("checkRemoteURL(%q) = %v, want wrapped invalid remote address error containing %q", tc.addr, got, tc.want)
		}
	}
}
