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
				reviewed := readGitStatus(ctx, root, gitStatus{})
				must(t, os.WriteFile(filepath.Join(root, "b"), []byte("not reviewed\n"), 0644))
				run("add", "b")
				for _, msg := range []string{"merge", ""} {
					if err := advanceIntegration(ctx, after, r, stepContinue, msg, reviewed); err == nil || snapshotFor(t, root).Head != s.Head {
						t.Fatal("committed changes staged after review")
					}
				}
				must(t, advanceIntegration(ctx, after, r, stepContinue, "reviewed merge", readGitStatus(ctx, root, gitStatus{})))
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

func TestSyncRebaseStops(t *testing.T) {
	for _, outcome := range []string{"complete", "skip", "abort"} {
		t.Run(outcome, func(t *testing.T) {
			ctx := context.Background()
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			root, run := divergedFixture(t)
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte("second\n"), 0644))
			run("commit", "-am", "second")
			s := snapshotFor(t, root)
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Strategy: "rebase", Target: s.Refs["refs/heads/topic"]}
			must(t, integrate(ctx, s, r))
			for i, value := range []string{"first resolution\n", "second resolution\n"} {
				current := snapshotFor(t, root)
				r, e := loadSyncRecord(root)
				must(t, e)
				if r == nil || r.Phase != "conflicts" || current.Operation != "Rebase" || current.RebaseStep != []string{"1 of 2", "2 of 2"}[i] {
					t.Fatalf("stop %d missing: %#v", i, r)
				}
				files, e := indexEntries(ctx, root, true)
				must(t, e)
				d, e := readConflict(ctx, current, "a", files["a"])
				must(t, e)
				if i == 1 && outcome == "abort" {
					must(t, advanceIntegration(ctx, current, r, stepAbort, "", gitStatus{}))
					break
				}
				if i == 0 && outcome == "skip" {
					must(t, advanceIntegration(ctx, current, r, stepSkip, "", gitStatus{}))
					continue
				}
				d.Result = syncFile{"100644", []byte(value)}
				must(t, stagedConflict(ctx, root, d, true))
				if snapshotFor(t, root).Head != current.Head {
					t.Fatal("resolving advanced HEAD")
				}
				must(t, advanceIntegration(ctx, current, r, stepContinue, "", gitStatus{}))
			}
			after := snapshotFor(t, root)
			if after.Branch != s.Branch || after.Operation != "" || (after.Head == s.Head) != (outcome == "abort") {
				t.Fatal(after)
			}
			if n, _ := gitRun(ctx, root, "", "rev-list", "--count", "topic..HEAD"); n != map[string]string{"complete": "2", "skip": "1", "abort": "2"}[outcome] {
				t.Fatal("wrong number of commits after the rebase", n)
			}
			content, e := os.ReadFile(filepath.Join(root, "a"))
			must(t, e)
			want := "second resolution\n"
			if outcome == "abort" {
				want = "second\n"
			}
			if string(content) != want {
				t.Fatalf("got %q, want %q", content, want)
			}
			record, e := loadSyncRecord(root)
			must(t, e)
			if record != nil {
				t.Fatal(record)
			}
		})
	}
}

func TestSyncMergeMessage(t *testing.T) {
	const typed = "Join both sides\n\n# 1 stays"
	for _, c := range []struct{ name, typed, want, left string }{
		{"pull", typed, typed, ""},
		{"terminal", typed, typed, ""},
		{"empty field", "", "Merge origin/test/main into test/main", ""},
		{"rejected", typed, "test/main", typed},
		{"abort", typed, "test/main", typed},
		{"rebase", typed, "test/main", typed},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			root, run := divergedFixture(t)
			s := snapshotFor(t, root)
			if c.name == "terminal" {
				if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
					t.Fatal("no conflict")
				}
			} else {
				r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Strategy: "merge", Target: s.Refs["refs/heads/topic"]}
				if c.name == "rebase" {
					r.Strategy = "rebase"
				}
				must(t, integrate(ctx, s, r))
			}
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte("both\n"), 0644))
			run("add", "a")
			if c.name == "rejected" {
				hook := filepath.Join(root, ".git", "hooks", "commit-msg")
				must(t, os.MkdirAll(filepath.Dir(hook), 0700))
				must(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0700))
			}

			a := historyApp(t, root)
			a.toggleGitView()
			a.syncUI.snap = snapshotFor(t, root)
			a.commit.set(c.typed)
			if c.name == "abort" || c.typed == "" {
				r, e := loadSyncRecord(root)
				must(t, e)
				a.finishIntegration(a.syncUI.snap, r, map[bool]gitStep{true: stepAbort}[c.name == "abort"])
			} else {
				a.submitCommit()
			}
			waitSync(t, a)
			if got, e := gitRun(ctx, root, "", "log", "-1", "--format=%B"); e != nil || got != c.want {
				t.Errorf("committed %q, want %q (%v, %s)", got, c.want, e, a.notice)
			}
			if a.commit.text != c.left {
				t.Errorf("field holds %q, want %q", a.commit.text, c.left)
			}
			if open := snapshotFor(t, root).Operation != ""; open != (c.name == "rejected") {
				t.Error("operation open:", open, a.notice)
			}
		})
	}
}

func TestSyncPullNotStarted(t *testing.T) {
	for _, kind := range []string{"index.lock", "hook", "hook after stash"} {
		t.Run(kind, func(t *testing.T) {
			root, run := syncFixture(t)
			put := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0700)) }
			put("a", "updated\n")
			run("commit", "-qam", "remote")
			run("push", "-q")
			run("reset", "-q", "--hard", "HEAD~")
			strategy, block := "ff", filepath.Join(".git", "index.lock")
			if kind != "index.lock" {
				strategy, block = "rebase", filepath.Join(".git", "hooks", "pre-rebase")
				put("b", "local\n")
				run("add", "b")
				run("commit", "-qm", "local")
				must(t, os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0700))
			}
			stash := kind == "hook after stash"
			if stash {
				put("b", "edited\n")
			}
			put(block, "#!/bin/sh\nexit 1\n")

			a := historyApp(t, root)
			s := snapshotFor(t, root)
			p, e := planPull(context.Background(), s, nil)
			must(t, e)
			p.strategy = strategy
			if stash {
				a.prepareStash(p)
			} else {
				a.startPull(p, nil)
			}
			waitSync(t, a)
			if now := snapshotFor(t, root); now.Head != s.Head || now.Operation != "" || a.noticeIcon != iconWarning {
				t.Fatal("pull started", now.Operation, a.notice)
			}
			r, e := loadSyncRecord(root)
			must(t, e)
			if stash {
				if r == nil || r.Stash == "" || len(r.Items) != 1 {
					t.Fatal("lost the record of the stashed work", r)
				}
				return
			}
			if r != nil {
				t.Error("kept a record without files", r.Phase)
			}
			must(t, os.Remove(filepath.Join(root, block)))
			a.startPull(p, nil)
			waitSync(t, a)
			if now := snapshotFor(t, root); now.Head == s.Head || now.Pull.Count != 0 {
				t.Fatal("next pull refused:", a.notice)
			}
		})
	}
}
