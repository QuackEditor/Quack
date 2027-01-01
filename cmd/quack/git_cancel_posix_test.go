//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelGitJob(t *testing.T) {
	for _, kind := range []string{"pre-commit", "post-commit", "checkout"} {
		checkout := kind == "checkout"
		root, run := gitFixture(t)
		run("config", "user.name", "Test")
		run("config", "user.email", "test@example.com")
		// Hold a commit in its hook and a checkout in its filter.
		pidFile := filepath.Join(t.TempDir(), "pid")
		slow := "#!/bin/sh\nsleep 60 &\necho $! > '" + pidFile + ".new'\nmv '" + pidFile + ".new' '" + pidFile + "'\nwait\n"
		script := filepath.Join(fixtureHooks(t, run), kind)
		must(t, os.MkdirAll(filepath.Dir(script), 0700))
		must(t, os.WriteFile(filepath.Join(root, "file"), []byte("one"), 0600))
		run("add", ".")
		run("commit", "-qm", "base")
		if checkout {
			run("branch", "next")
			must(t, os.WriteFile(filepath.Join(root, "file"), []byte("two"), 0600))
			must(t, os.WriteFile(filepath.Join(root, ".git", "info", "attributes"), []byte("file filter=slow\n"), 0600))
			run("commit", "-qam", "two")
			run("config", "--global", "filter.slow.smudge", "'"+script+"'")
		} else {
			must(t, os.WriteFile(filepath.Join(root, "new"), []byte("data"), 0600))
			run("add", ".")
		}
		must(t, os.WriteFile(script, []byte(slow), 0700))

		a := historyApp(t, root)
		a.w, a.h = 800, 600
		a.files.glyphs = map[rune]glyph{}
		for _, r := range "slow" {
			a.files.glyphs[r] = glyph{advance: 8}
		}
		before := a.git.head
		if checkout {
			a.toggleHistory()
			waitHistory(t, a)
			a.checkoutHistory(historyIndex(t, a, "base"), 0, false)
		} else {
			a.toggleGitView()
			a.commit.text = "slow"
			a.submitCommit()
		}
		if a.gitJob == nil {
			t.Fatal("job did not start", a.notice)
		}
		clicks := 0
		cancel := func() {
			if checkout {
				press(a, "Escape", 0)
				return
			}
			b := a.commitLayout().button
			clicks++
			for _, kind := range []int{evDown, evUp} {
				a.mouse(event{kind: kind, button: 1, clicks: clicks, x: b.x + b.w/2, y: b.y + b.h/2})
			}
		}
		cancel()
		if a.gitCancel == nil {
			t.Fatal("cancelled before the delay")
		}
		deadline := time.Now().Add(10 * time.Second)
		var child string
		for child == "" {
			data, _ := os.ReadFile(pidFile)
			child = strings.TrimSpace(string(data))
			if time.Now().After(deadline) {
				t.Fatal("slow command did not start", a.notice)
			}
			time.Sleep(time.Millisecond)
		}
		if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); checkout && err != nil {
			t.Fatal("expected Git to hold its lock", err)
		}
		a.gitCancelAt = time.Now()
		a.pollGitJob()
		if !a.canCancelGit() {
			t.Fatal("cancel not offered")
		}
		cancel()
		waitGitAction(t, a)
		if kind == "post-commit" {
			if g := readGitStatus(context.Background(), root, gitStatus{}); g.head == before || a.commit.text != "" || !strings.HasPrefix(a.notice, "Committed") {
				t.Fatal("finished commit was reported as cancelled", a.notice)
			}
			before = readGitStatus(context.Background(), root, gitStatus{}).head
		} else if !strings.Contains(a.notice, "cancelled") || strings.Contains(a.notice, "some files") != checkout {
			t.Fatal(a.notice)
		}
		if g := readGitStatus(context.Background(), root, gitStatus{}); g.head != before || g.branch != "test/main" {
			t.Fatal("cancelled job moved HEAD", g.branch, g.head)
		}
		if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); !os.IsNotExist(err) {
			t.Fatal("index.lock was left behind", err)
		}
		pid, err := strconv.Atoi(child)
		must(t, err)
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				t.Fatal("child process is still running")
			}
			time.Sleep(time.Millisecond)
		}
		if kind == "pre-commit" {
			if a.commit.text != "slow" {
				t.Fatal("cancel lost the commit message")
			}
			a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
			if !a.canCommit() {
				t.Fatal("expected Commit to be available again")
			}
			clicks = 1
			cancel()
			if a.gitJob != nil {
				t.Fatal("double-click on Cancel started a commit")
			}
		}
	}
}

// A hook can start a process that keeps the output of Git open.
func TestCommitBackgroundHook(t *testing.T) {
	for _, tc := range []struct{ hook, script, want string }{
		{"post-commit", "", ""},
		{"pre-commit", "", ""},
		{"pre-commit", "echo rejected\nexit 1\n", "Commit failed · rejected"},
	} {
		t.Run(tc.hook+tc.want, func(t *testing.T) {
			root, run := gitFixture(t)
			run("config", "user.name", "Test")
			run("config", "user.email", "test@example.com")
			hooks, pidFile := fixtureHooks(t, run), filepath.Join(t.TempDir(), "pid")
			must(t, os.MkdirAll(hooks, 0700))
			must(t, os.WriteFile(filepath.Join(hooks, tc.hook), []byte("#!/bin/sh\nsleep 60 &\necho $! > '"+pidFile+"'\n"+tc.script), 0700))
			must(t, os.WriteFile(filepath.Join(root, "new"), []byte("data"), 0600))
			run("add", ".")
			ctx := context.Background()
			before, got := readGitStatus(ctx, root, gitStatus{}), ""
			if err := commitStaged(ctx, root, before, "subject", false); err != nil {
				got = err.Error()
			}
			data, err := os.ReadFile(pidFile)
			must(t, err)
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			must(t, err)
			must(t, syscall.Kill(pid, syscall.SIGKILL)) // fails if the process did not outlive Git
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if head := readGitStatus(ctx, root, gitStatus{}).head; (head != before.head) != (tc.want == "") {
				t.Errorf("HEAD moved from %q to %q", before.head, head)
			}
		})
	}
}

// Closing the window cancels the running sync operation.
func TestCancelSync(t *testing.T) {
	for _, kind := range []string{"pull", "branch", "fetch"} {
		t.Run(kind, func(t *testing.T) {
			root, run := syncFixture(t)
			dir := t.TempDir()
			pidFile, signal := filepath.Join(dir, "pid"), filepath.Join(dir, "signal")
			script := filepath.Join(dir, "slow")
			lock := filepath.Join(root, ".git", "index.lock")
			slow := "#!/bin/sh\n"
			switch kind {
			case "pull":
				fixtureHooks(t, run)
				// Hold the update of the working tree in a filter.
				must(t, os.WriteFile(filepath.Join(root, "a"), []byte("updated\n"), 0600))
				run("commit", "-qam", "remote")
				run("push", "-q")
				run("reset", "-q", "--hard", "HEAD~")
				must(t, os.WriteFile(filepath.Join(root, ".git", "info", "attributes"), []byte("a filter=slow\n"), 0600))
				run("config", "--global", "filter.slow.smudge", "'"+script+"'")
			case "branch":
				script = filepath.Join(fixtureHooks(t, run), "reference-transaction")
				lock = filepath.Join(root, ".git", "refs", "heads", "new.lock")
				slow += "[ \"$1\" = prepared ] || exit 0\n"
			case "fetch":
				run("remote", "set-url", "origin", "ssh://host.invalid/repo")
				t.Setenv("GIT_SSH_COMMAND", "'"+script+"'")
			}
			slow += "trap 'echo TERM > \"" + signal + "\"' TERM\n" +
				"echo $$ > '" + pidFile + ".new'\nmv '" + pidFile + ".new' '" + pidFile + "'\n"
			if kind == "fetch" {
				// A connection that does not react to SIGTERM.
				slow += "while :; do sleep 1; done\n"
			} else {
				slow += "sleep 60 &\nwait\nexit 1\n"
			}
			must(t, os.MkdirAll(filepath.Dir(script), 0700))
			must(t, os.WriteFile(script, []byte(slow), 0700))

			a := historyApp(t, root)
			s := snapshotFor(t, root)
			switch kind {
			case "pull":
				p, err := planPull(context.Background(), s, nil)
				must(t, err)
				a.startPull(p, nil)
			case "branch":
				a.syncChange(s, "Create branch", false, func(ctx context.Context) error {
					_, err := gitRun(ctx, root, "", "branch", "new")
					return err
				}, nil)
			case "fetch":
				a.fetchSync(s, []string{"origin"}, false, nil)
			}
			if a.syncUI.cancel == nil {
				t.Fatal("operation did not start", a.notice)
			}
			deadline := time.Now().Add(20 * time.Second)
			var child string
			for child == "" {
				data, _ := os.ReadFile(pidFile)
				child = strings.TrimSpace(string(data))
				if time.Now().After(deadline) {
					a.syncUI.cancel()
					t.Fatal("slow command did not start")
				}
				time.Sleep(time.Millisecond)
			}
			pid, err := strconv.Atoi(child)
			must(t, err)
			defer syscall.Kill(pid, syscall.SIGKILL)
			if _, err := os.Stat(lock); kind != "fetch" && err != nil {
				t.Fatal("expected Git to hold its lock", err)
			}
			cancelled := time.Now()
			a.syncUI.cancel()
			for a.syncUI.busy != nil {
				a.pollSync(time.Now())
				if time.Now().After(deadline) {
					t.Fatal("cancel timed out")
				}
				time.Sleep(time.Millisecond)
			}
			_, err = os.Stat(signal)
			if kind == "fetch" {
				if err == nil || time.Since(cancelled) > 3*time.Second {
					t.Fatal("stalled transfer was not killed at once", time.Since(cancelled))
				}
			} else if err != nil {
				t.Error("Git was killed without SIGTERM", err)
			}
			if _, err := os.Stat(lock); !os.IsNotExist(err) {
				t.Error("lock was left behind", err)
			}
			if now := snapshotFor(t, root); now.Head != s.Head || now.Refs["refs/heads/new"] != "" {
				t.Error("cancelled operation moved a branch", now.Refs)
			}
			if r, err := loadSyncRecord(root); err != nil || r != nil {
				t.Error("cancelled pull blocks the next one", err)
			}
		})
	}
}
