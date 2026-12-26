package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An app on a repository where topic and test/main changed the same line.
func mergeApp(t *testing.T, conflict bool) (*app, func(...string), func(...string) string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, run := syncFixture(t)
	commit := func(name, text string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644))
		run("add", name)
		run("commit", "-qm", "change "+name+" on "+strings.TrimSpace(text))
	}
	run("switch", "-qc", "topic")
	commit("topic", "topic\n")
	if conflict {
		commit("a", "topic\n")
	}
	run("switch", "-q", "test/main")
	commit("local", "main\n")
	if conflict {
		commit("a", "main\n")
	}
	a := historyApp(t, root)
	a.palette = &themes[0]
	return a, run, func(args ...string) string {
		t.Helper()
		out, err := gitRun(context.Background(), root, "", args...)
		must(t, err)
		return out
	}
}

func rowMenu(t *testing.T, a *app, c historyCommit) (names []string) {
	t.Helper()
	for _, item := range (graphMenu{a: a, h: a.commits(), s: a.syncUI.snap, c: c}).commitActions() {
		names = append(names, strings.TrimSuffix(item.label, " "+c.id[:7]))
	}
	return names
}

func TestSyncMergeBranch(t *testing.T) {
	a, run, git := mergeApp(t, false)
	merge := func(ref string) {
		t.Helper()
		s := snapshotFor(t, a.root)
		a.mergeBranch(s, branchGoal("merge", s, ref))
		waitSync(t, a)
	}
	merge("refs/heads/topic")
	pickMenu(t, a, "Merge topic")
	if got := git("log", "-1", "--format=%s|%p"); !strings.HasPrefix(got, "Merge branch 'topic' into test/main|") || strings.Count(got, " ") != 5 {
		t.Fatal(got, a.notice)
	}
	if a.notice != "Merged topic into test/main" {
		t.Fatal(a.notice)
	}
	merge("refs/heads/topic")
	if a.picker != nil || !strings.Contains(a.notice, "already part of") {
		t.Fatal(menuNames(a), a.notice)
	}

	// The branch is only ahead now. Both ways of merging are offered.
	for _, pick := range []string{"Fast-forward", "Create a merge commit"} {
		run("branch", "-f", "ahead", git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "ahead"))
		merge("refs/heads/ahead")
		pickMenu(t, a, pick)
		if ff := git("rev-parse", "HEAD") == git("rev-parse", "ahead"); ff != (pick == "Fast-forward") {
			t.Fatal(pick, ff, a.notice)
		}
	}
}

func TestSyncMergeReview(t *testing.T) {
	a, _, git := mergeApp(t, false)
	s := snapshotFor(t, a.root)
	a.mergeBranch(s, branchGoal("merge", s, "refs/heads/topic"))
	waitSync(t, a)
	pickMenu(t, a, "[ ] Review")
	pickMenu(t, a, "Merge topic")
	if now := snapshotFor(t, a.root); now.Operation != "Merge" || now.Head != s.Head || a.commit.text != "Merge branch 'topic' into test/main" {
		t.Fatal(now.Operation, a.commit.text, a.notice)
	}
	if name := incomingName(snapshotFor(t, a.root)); name != "topic" {
		t.Fatal(name)
	}
	if git("diff", "--cached", "--name-only") != "topic" {
		t.Fatal("the merge isn't staged")
	}
}

func TestSyncRebaseBranch(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("push", "-q", "origin", "HEAD")
	must(t, os.WriteFile(filepath.Join(a.root, "local"), []byte("unfinished\n"), 0644))
	must(t, os.WriteFile(filepath.Join(a.root, "topic"), []byte("in the way\n"), 0644))
	s := snapshotFor(t, a.root)
	a.rebaseBranch(s, branchGoal("rebase", s, "refs/heads/topic"))
	waitSync(t, a)
	pickMenu(t, a, "Rebase 1 commit · 1 already pushed")
	if names := menuNames(a); !slices.Contains(names, "Stash & Rebase · topic") || !slices.Contains(names, "[x] topic · incoming conflict") {
		t.Fatal(names)
	}
	pickMenu(t, a, "Stash & Rebase")
	if git("rev-parse", "HEAD^") != git("rev-parse", "topic") {
		t.Fatal("not rebased", a.notice)
	}
	text, err := os.ReadFile(filepath.Join(a.root, "local"))
	must(t, err)
	if string(text) != "unfinished\n" {
		t.Fatal("lost local work", string(text))
	}
	// The untracked file has to be restored beside the one from the branch.
	if r, err := loadSyncRecord(a.root); err != nil || r == nil || r.Conflict == nil || r.Conflict.Stage != "untracked" {
		t.Fatal(r, err, a.notice)
	}
}

// Someone else moves the branch while its menu is open.
func TestSyncMergeMovedBranch(t *testing.T) {
	a, run, git := mergeApp(t, false)
	s := snapshotFor(t, a.root)
	a.mergeBranch(s, branchGoal("merge", s, "refs/heads/topic"))
	waitSync(t, a)
	run("branch", "-f", "topic", "HEAD~1")
	pickMenu(t, a, "Merge topic")
	if a.notice != errCheckoutMoved.Error() || git("rev-parse", "HEAD") != s.Head {
		t.Fatal(a.notice)
	}
	if r, err := loadSyncRecord(a.root); r != nil || err != nil {
		t.Fatal(r, err)
	}
}

func TestGraphMergeMenu(t *testing.T) {
	a, _, _ := mergeApp(t, false)
	a.syncUI.snap = snapshotFor(t, a.root)
	a.toggleHistory()
	t.Cleanup(a.closeHistory)
	waitGraph(t, a)
	want := map[string][]string{
		"change topic on topic": {"Cherry-pick", "Merge topic into test/main", "Rebase test/main onto topic", "Reset test/main to Here"},
		"change local on main":  {"Revert", "Amend Last Commit", "Undo Last Commit", "Edit Commit", "Interactive Rebase from Here"},
		"root":                  {"Revert", "Edit Commit", "Interactive Rebase from Here", "Reset test/main to Here"},
	}
	for subject, names := range want {
		if got := rowMenu(t, a, a.history.rows[historyIndex(t, a, subject)]); !slices.Equal(got, names) {
			t.Fatal(subject, got)
		}
	}
	a.history.query.set("file:topic")
	a.updateHistoryQuery()
	waitGraph(t, a)
	if len(a.history.rows) != 1 || a.history.rows[0].place != placeUnknown {
		t.Fatal(a.history.rows)
	}
}
