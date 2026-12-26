package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSyncCherryPick(t *testing.T) {
	a, _, git := mergeApp(t, false)
	must(t, os.WriteFile(filepath.Join(a.root, "a"), []byte("unfinished\n"), 0644))
	a.pickCommit(snapshotFor(t, a.root), "cherry-pick", git("rev-parse", "topic"))
	waitSync(t, a)
	if a.picker != nil || git("log", "-1", "--format=%s") != "change topic on topic" || !strings.HasPrefix(a.notice, "Cherry-picked ") {
		t.Fatal(menuNames(a), a.notice)
	}
	if git("diff", "--name-only") != "a" {
		t.Fatal("lost an unrelated edit")
	}

	// The same commit again has nothing to add.
	for _, step := range []string{"Abort", "Skip"} {
		head := git("rev-parse", "HEAD")
		a.pickCommit(snapshotFor(t, a.root), "cherry-pick", git("rev-parse", "topic"))
		waitSync(t, a)
		pickMenu(t, a, step)
		if s := snapshotFor(t, a.root); s.Operation != "" || s.Head != head {
			t.Fatal(step, s.Operation, a.notice)
		}
		if r, err := loadSyncRecord(a.root); r != nil || err != nil {
			t.Fatal(step, r, err)
		}
	}

	a.pickCommit(snapshotFor(t, a.root), "revert", git("rev-parse", "HEAD"))
	waitSync(t, a)
	if _, err := os.Stat(filepath.Join(a.root, "topic")); !os.IsNotExist(err) || !strings.HasPrefix(a.notice, "Reverted ") {
		t.Fatal(err, a.notice)
	}
}

func TestSyncPickConflicts(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"cherry-pick", "revert"} {
		for _, step := range []gitStep{stepContinue, stepAbort, stepSkip} {
			a, run, git := mergeApp(t, true)
			id := git("rev-parse", "topic")
			if kind == "revert" {
				id = git("rev-parse", "HEAD")
				must(t, os.WriteFile(filepath.Join(a.root, "a"), []byte("later\n"), 0644))
				run("commit", "-qam", "later")
			}
			head := git("rev-parse", "HEAD")
			a.pickCommit(snapshotFor(t, a.root), kind, id)
			waitSync(t, a)
			s := snapshotFor(t, a.root)
			if !strings.EqualFold(s.Operation, kind) || a.gitView == nil {
				t.Fatal(kind, s.Operation, a.notice)
			}
			files, err := indexEntries(ctx, a.root, true)
			must(t, err)
			d, err := readConflict(ctx, s, "a", files["a"])
			must(t, err)
			want := map[string]string{"cherry-pick": "topic\n", "revert": "base\n"}[kind]
			if string(d.Right.Data) != want {
				t.Fatalf("%s: incoming side is %q", kind, d.Right.Data)
			}
			names, _ := (&mergeEditor{snap: s, record: &syncRecord{Conflict: d}, incoming: incomingName(s)}).sideNames()
			if !strings.HasSuffix(names[1], " commit · "+id[:7]) {
				t.Fatal(names)
			}
			r, err := loadSyncRecord(a.root)
			must(t, err)
			if step == stepContinue {
				d.Result = syncFile{"100644", []byte("resolved\n")}
				must(t, stagedConflict(ctx, a.root, d, true))
			}
			a.syncUI.snap = s
			a.finishIntegration(s, r, step)
			waitSync(t, a)
			if now := snapshotFor(t, a.root); now.Operation != "" || (now.Head == head) != (step != stepContinue) {
				t.Fatal(kind, step, now.Operation, a.notice)
			}
		}
	}
}

// Undoing a merge needs to know which side to keep.
func TestSyncRevertMerge(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("merge", "-q", "--no-edit", "topic")
	a.pickCommit(snapshotFor(t, a.root), "revert", git("rev-parse", "HEAD"))
	waitSync(t, a)
	names := menuNames(a)
	if len(names) != 2 || !strings.HasSuffix(names[0], "change local on main · Parent 1") {
		t.Fatal(names)
	}
	pickMenu(t, a, names[0])
	if files := strings.Fields(git("ls-files")); !slices.Equal(files, []string{"a", "local"}) {
		t.Fatal(files, a.notice)
	}
}

// The parents keep their numbers when the second one is newer.
func TestSyncMergeParentOrder(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("switch", "-q", "topic")
	t.Setenv("GIT_COMMITTER_DATE", "2099-01-01 00:00:00 +0000")
	run("commit", "-q", "--allow-empty", "-m", "newer")
	run("switch", "-q", "test/main")
	run("merge", "-q", "--no-edit", "topic")
	a.pickCommit(snapshotFor(t, a.root), "revert", git("rev-parse", "HEAD"))
	waitSync(t, a)
	names := menuNames(a)
	if len(names) != 2 || !strings.HasSuffix(names[0], "change local on main · Parent 1") || !strings.HasSuffix(names[1], "newer · Parent 2") {
		t.Fatal(names)
	}
}

// Continuing after a conflict keeps lines like "#12" in the message.
func TestSyncConflictKeepsMessage(t *testing.T) {
	for _, kind := range []string{"cherry-pick", "rebase"} {
		a, run, git := mergeApp(t, true)
		var g gitGoal
		if kind == "rebase" {
			run("commit", "-q", "--amend", "-m", "change\n\n#12 stays")
			g = branchGoal(kind, snapshotFor(t, a.root), "refs/heads/topic")
		} else {
			run("switch", "-q", "topic")
			run("commit", "-q", "--amend", "-m", "change\n\n#12 stays")
			run("switch", "-q", "test/main")
			g = commitGoal(kind, git("rev-parse", "topic"))
		}
		s := snapshotFor(t, a.root)
		r := &syncRecord{Root: s.Root, Project: s.Root, Branch: s.Branch, Head: s.Head, Target: g.ID, Strategy: kind, Goal: g}
		must(t, integrate(context.Background(), s, r))
		write(t, a, "a", "resolved\n")
		run("add", "a")
		must(t, advanceIntegration(context.Background(), snapshotFor(t, a.root), r, stepContinue, "", gitStatus{}))
		if got := git("log", "-1", "--format=%B"); got != "change\n\n#12 stays" {
			t.Fatalf("%s: %q", kind, got)
		}
	}
}

// Git writes no head file between two commits of a series.
func TestSyncDetectsSequence(t *testing.T) {
	a, _, git := mergeApp(t, true)
	if _, err := gitRun(context.Background(), a.root, "", "cherry-pick", "topic", "topic~1"); err == nil {
		t.Fatal("expected a conflict")
	}
	must(t, os.WriteFile(filepath.Join(a.root, "a"), []byte("resolved\n"), 0644))
	git("commit", "-qam", "resolved in a terminal")
	s := snapshotFor(t, a.root)
	if s.Operation != "Cherry-pick" {
		t.Fatal(s.Operation)
	}
	a.finishIntegration(s, nil, stepContinue)
	waitSync(t, a)
	if now := snapshotFor(t, a.root); now.Operation != "" || git("log", "-1", "--format=%s") != "change topic on topic" {
		t.Fatal(now.Operation, a.notice)
	}
}
