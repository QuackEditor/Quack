package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func stashes(t *testing.T, a *app) (labels []string) {
	t.Helper()
	list, err := readStashes(context.Background(), a.root)
	must(t, err)
	for _, e := range list {
		labels = append(labels, e.label)
	}
	return labels
}

func (a *app) stashMenuFor(t *testing.T, label string, picks ...string) {
	t.Helper()
	a.pickStash(snapshotFor(t, a.root))
	waitSync(t, a)
	for _, pick := range append([]string{label}, picks...) {
		pickMenu(t, a, pick)
	}
}

func TestSyncStashChanges(t *testing.T) {
	a, run, git := rebaseApp(t)
	stash := func(picks ...string) {
		t.Helper()
		a.stashChanges(snapshotFor(t, a.root))
		waitSync(t, a)
		for _, pick := range picks {
			pickMenu(t, a, pick)
		}
	}
	if stash(); a.notice != "No local changes to stash" || a.picker != nil {
		t.Fatal(a.notice)
	}
	write(t, a, "one", "staged\n")
	run("add", "one")
	write(t, a, "two", "work\n")
	write(t, a, "new", "new\n")
	stash("[ ] Include 1 untracked file", "Stash with")
	a.picker.field.set("Try something")
	press(a, "Return", 0)
	waitSync(t, a)
	if git("status", "--porcelain") != "" || !slices.Equal(stashes(t, a), []string{"Try something"}) {
		t.Fatal(a.notice, git("status", "--porcelain"))
	}
	// What was staged comes back staged.
	a.stashMenuFor(t, "Try something on test/main · ", "Apply")
	if got := git("status", "--porcelain"); got != "M  one\n M two\n?? new" || len(stashes(t, a)) != 1 {
		t.Fatalf("%q %s", got, a.notice)
	}
	stash("[ ] ", "Stash")
	if got := stashes(t, a); !slices.Equal(got, []string{"After four", "Try something"}) {
		t.Fatal(got)
	}
	a.stashMenuFor(t, "Try something", "Pop")
	if got := stashes(t, a); !slices.Equal(got, []string{"After four"}) || disk(t, a, "new") != "new\n" {
		t.Fatal(got, a.notice)
	}
	a.stashMenuFor(t, "After four", "Drop", "Drop")
	if got := stashes(t, a); len(got) != 0 {
		t.Fatal(got, a.notice)
	}
}

// Drafts go into the stash as files, or stay out of its way.
func TestSyncStashDrafts(t *testing.T) {
	a, _, git := rebaseApp(t)
	a.open("one")
	a.regularText("draft ")
	if len(a.currentDrafts(snapshotFor(t, a.root))) != 1 {
		t.Fatal("no draft")
	}
	a.stashChanges(snapshotFor(t, a.root))
	waitSync(t, a)
	pickMenu(t, a, "Save 1 file and stash")
	a.finishSave(true)
	waitSync(t, a)
	if got := git("show", "stash@{0}:one"); got != "draft one" || disk(t, a, "one") != "one\n" {
		t.Fatalf("%q %s", got, a.notice)
	}
	a.checkDisk()
	a.focus = "code"
	a.regularText("other ")
	a.stashMenuFor(t, "After four", "Pop")
	if a.notice != "Save or close first · one" || disk(t, a, "one") != "one\n" || len(stashes(t, a)) != 1 {
		t.Fatal(a.notice)
	}
}

func TestSyncStashConflict(t *testing.T) {
	a, run, git := rebaseApp(t)
	write(t, a, "one", "stashed\n")
	run("stash", "push", "-q", "-m", "mine")
	write(t, a, "one", "committed\n")
	run("commit", "-qam", "change one")
	a.stashMenuFor(t, "mine", "Pop")
	if a.notice != errStashConflicts.Error() || len(stashes(t, a)) != 1 || a.gitView == nil {
		t.Fatal(a.notice)
	}
	a.stashMenuFor(t, "mine", "Apply")
	if !strings.HasPrefix(a.notice, "Resolve the conflicts in") {
		t.Fatal(a.notice)
	}
	a.syncUI.snap = snapshotFor(t, a.root)
	a.openConflictFile("one")
	waitSync(t, a)
	c := a.syncUI.editor
	if c == nil {
		t.Fatal(a.notice)
	}
	if _, uses := c.sideNames(); uses[1] != "Use stashed" {
		t.Fatal(uses)
	}
	c.field.set("both\n")
	a.finishMergeEdit(c, 5)
	waitSync(t, a)
	if r, err := loadSyncRecord(a.root); r != nil || err != nil {
		t.Fatal("the record would block a checkout", err)
	}
	if git("ls-files", "-u") != "" || disk(t, a, "one") != "both\n" {
		t.Fatal(a.notice)
	}
}

func TestSyncStashMoves(t *testing.T) {
	a, run, git := rebaseApp(t)
	write(t, a, "one", "1\n")
	run("stash", "push", "-q", "-m", "first")
	s := snapshotFor(t, a.root)
	list, err := readStashes(context.Background(), a.root)
	must(t, err)
	write(t, a, "two", "2\n")
	run("stash", "push", "-q", "-m", "second")
	// The first one is stash@{1} by now.
	must(t, dropStash(context.Background(), s, list[0].id))
	if got := stashes(t, a); !slices.Equal(got, []string{"second"}) {
		t.Fatal(got)
	}
	if err := dropStash(context.Background(), s, list[0].id); err == nil {
		t.Fatal("dropped it twice")
	}
	// Another working tree still needs this one.
	other := filepath.Join(t.TempDir(), "other")
	run("worktree", "add", "-q", "-b", "side", other)
	id := git("rev-parse", "stash@{0}")
	r := &syncRecord{Root: snapshotFor(t, other).Root, Stash: id}
	must(t, r.save())
	a.stashMenuFor(t, "second", "Pop")
	if !strings.HasPrefix(a.notice, "A paused Git operation") || disk(t, a, "two") != "two\n" || len(stashes(t, a)) != 1 {
		t.Fatal(a.notice)
	}
	must(t, r.clear())
	run("reset", "-q", "--hard", "HEAD~1")
	a.stashMenuFor(t, "second", "Create Branch")
	a.picker.field.set("bad name")
	press(a, "Return", 0)
	waitSync(t, a)
	if a.notice != "Invalid branch name" {
		t.Fatal(a.notice)
	}
	a.stashMenuFor(t, "second", "Create Branch")
	a.picker.field.set("from-stash")
	press(a, "Return", 0)
	waitSync(t, a)
	if git("symbolic-ref", "--short", "HEAD") != "from-stash" || git("log", "-1", "--format=%s") != "four" || disk(t, a, "two") != "2\n" || len(stashes(t, a)) != 0 {
		t.Fatal(a.notice)
	}
}

func TestSyncStashInspect(t *testing.T) {
	a, run, git := rebaseApp(t)
	write(t, a, "one", "1\n")
	write(t, a, "new", "new\n")
	run("stash", "push", "-q", "-u", "-m", "both")
	for pick, want := range map[string]string{"Inspect": "stash@{0}", "Inspect Untracked": "stash@{0}^3"} {
		a.stashMenuFor(t, "both", pick)
		if v := a.inspection(); v == nil || v.ref.ID != git("rev-parse", want) {
			t.Fatal(pick, a.notice)
		}
		a.leaveInspection()
	}
}

// A stash that can't stage its files again is the only copy of what was
// staged.
func TestSyncPopKeepsStagedVersion(t *testing.T) {
	a, run, git := rebaseApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "one"), []byte("1\n2\n3\n4\n5\n6\n7\n8\n9\n"), 0644))
	run("commit", "-qam", "lines")
	write(t, a, "one", "staged\n2\n3\n4\n5\n6\n7\n8\n9\n")
	run("add", "one")
	write(t, a, "one", "1\n2\n3\n4\n5\n6\n7\n8\nsaved\n")
	run("stash", "push", "-q", "-m", "mine")
	write(t, a, "one", "later\n2\n3\n4\n5\n6\n7\n8\n9\n")
	run("commit", "-qam", "later")
	a.stashMenuFor(t, "mine", "Pop")
	if a.notice != "Applied without staging · the stash is kept" || len(stashes(t, a)) != 1 || git("show", "stash@{0}^2:one")[:6] != "staged" {
		t.Fatal(a.notice, stashes(t, a))
	}
	if disk(t, a, "one") != "later\n2\n3\n4\n5\n6\n7\n8\nsaved\n" {
		t.Fatal(disk(t, a, "one"))
	}
}

func TestSyncStashBranchKeepsIgnored(t *testing.T) {
	a, run, _ := rebaseApp(t)
	write(t, a, "one", "1\n")
	run("stash", "push", "-q", "-m", "mine")
	run("rm", "-q", "two")
	write(t, a, ".gitignore", "two\n")
	run("add", ".gitignore")
	run("commit", "-qm", "ignore two")
	must(t, os.WriteFile(filepath.Join(a.root, "two"), []byte("private\n"), 0644))
	a.stashMenuFor(t, "mine", "Create Branch")
	a.picker.field.set("from-stash")
	press(a, "Return", 0)
	waitSync(t, a)
	if a.notice != "Move ignored file first · two" || disk(t, a, "two") != "private\n" || len(stashes(t, a)) != 1 {
		t.Fatal(a.notice)
	}
}

// The stash holds a new file whose folder is ignored by now.
func TestSyncStashKeepsIgnored(t *testing.T) {
	a, run, _ := rebaseApp(t)
	must(t, os.Mkdir(filepath.Join(a.root, "notes"), 0755))
	must(t, os.WriteFile(filepath.Join(a.root, "notes", "a"), []byte("stashed\n"), 0644))
	run("add", "notes")
	run("stash", "push", "-q", "-m", "mine")
	must(t, os.MkdirAll(filepath.Join(a.root, ".git", "info"), 0755))
	must(t, os.WriteFile(filepath.Join(a.root, ".git", "info", "exclude"), []byte("notes/\n"), 0644))
	must(t, os.MkdirAll(filepath.Join(a.root, "notes"), 0755))
	for _, name := range []string{"a", "b"} {
		must(t, os.WriteFile(filepath.Join(a.root, "notes", name), []byte("private\n"), 0644))
	}
	for _, pick := range []string{"Apply", "Pop", "Create Branch"} {
		a.stashMenuFor(t, "mine", pick)
		if pick == "Create Branch" {
			a.picker.field.set("from-stash")
			press(a, "Return", 0)
			waitSync(t, a)
		}
		if !strings.HasPrefix(a.notice, "Move ignored file first · notes") || disk(t, a, "notes/a") != "private\n" || len(stashes(t, a)) != 1 {
			t.Fatal(pick, a.notice)
		}
	}
	// The other file in the folder is not in the way.
	must(t, os.Remove(filepath.Join(a.root, "notes", "a")))
	a.stashMenuFor(t, "mine", "Pop")
	if a.notice != "Popped mine" || disk(t, a, "notes/a") != "stashed\n" || disk(t, a, "notes/b") != "private\n" {
		t.Fatal(a.notice)
	}
}
