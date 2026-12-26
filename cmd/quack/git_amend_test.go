package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func amendApp(t *testing.T) (*app, func(...string), func(...string) string) {
	t.Helper()
	a, run, git := rebaseApp(t)
	a.toggleGitView()
	return a, run, git
}

func (a *app) readStatus() {
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	a.checkAmend()
}

func write(t *testing.T, a *app, name, text string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(a.root, name), []byte(text), 0644))
}

func disk(t *testing.T, a *app, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.root, name))
	must(t, err)
	return string(b)
}

func TestSyncAmend(t *testing.T) {
	a, run, git := amendApp(t)
	before := git("rev-parse", "HEAD~1")
	a.commit.set("a draft")
	l := a.commitLayout()
	clickAt(a, l.amend.x+5, l.amend.y+5)
	waitSync(t, a)
	if !a.amending() || a.commit.text != "four\n\n#four in the body" || a.focus != "commit" || a.canCommit() {
		t.Fatal(a.commit.text, a.focus)
	}
	clickAt(a, l.amend.x+5, l.amend.y+5)
	if a.amending() || a.commit.text != "a draft" {
		t.Fatal("expected the draft back", a.commit.text)
	}
	// A new message is enough.
	a.startAmend()
	waitSync(t, a)
	a.commit.set("4\n\n#12 stays")
	press(a, "Return", ctrl)
	waitGitAction(t, a)
	if git("log", "-1", "--format=%B") != "4\n\n#12 stays" || git("rev-parse", "HEAD~1") != before || a.amend != (amendState{}) || a.commit.text != "a draft" {
		t.Fatal(a.notice, a.commit.text)
	}
	// Staged changes go into the same commit.
	write(t, a, "four", "4\n")
	run("add", "four")
	a.readStatus()
	a.startAmend()
	waitSync(t, a)
	if !a.canCommit() {
		t.Fatal("nothing to amend")
	}
	a.submitCommit()
	waitGitAction(t, a)
	if git("show", "HEAD:four") != "4" || git("rev-parse", "HEAD~1") != before {
		t.Fatal(a.notice)
	}
}

// Another commit must neither be amended nor get the old message.
func TestSyncAmendEnds(t *testing.T) {
	for _, typed := range []string{"", "edited"} {
		a, run, git := amendApp(t)
		a.commit.set("a draft")
		a.startAmend()
		waitSync(t, a)
		want := "a draft"
		if typed != "" {
			a.commit.set(typed)
			want = "edited\n\na draft"
		}
		// A restart keeps the choice.
		w := a.captureWorld()
		a.amend = amendState{}
		a.recallWorld(w)
		if !a.amending() {
			t.Fatal("forgot to amend")
		}
		write(t, a, "five", "five\n")
		run("add", "five")
		run("commit", "-qm", "five")
		head := git("rev-parse", "HEAD")
		a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
		if a.canCommit() {
			t.Fatal("could commit before the change was noticed")
		}
		a.checkAmend()
		if a.amend.Head != "" || a.commit.text != want || git("rev-parse", "HEAD") != head {
			t.Fatalf("%q", a.commit.text)
		}
	}
}

func TestSyncUndoCommit(t *testing.T) {
	a, run, git := amendApp(t)
	parent := git("rev-parse", "HEAD~1")
	a.commit.set("a draft")
	a.toggleGitView()
	a.undoCommit(snapshotFor(t, a.root))
	waitSync(t, a)
	if git("rev-parse", "HEAD") != parent || git("diff", "--cached", "--name-only") != "four" || a.commit.text != "four\n\n#four in the body\n\na draft" || a.focus != "commit" {
		t.Fatal(a.notice, a.commit.text, a.focus)
	}
	// Ask before taking back what others can have.
	run("update-ref", "refs/remotes/origin/main", "HEAD")
	a.undoCommit(snapshotFor(t, a.root))
	waitSync(t, a)
	if !slices.Contains(menuNames(a), "Cancel") || git("rev-parse", "HEAD") != parent {
		t.Fatal(menuNames(a))
	}
	pickMenu(t, a, "Undo it anyway")
	if git("log", "-1", "--format=%s") != "two" {
		t.Fatal(a.notice)
	}
	run("reset", "-q", "--hard", git("rev-list", "--max-parents=0", "HEAD"))
	a.undoCommit(snapshotFor(t, a.root))
	waitSync(t, a)
	if !strings.HasPrefix(a.notice, "The first commit") {
		t.Fatal(a.notice)
	}
}

func TestSyncReset(t *testing.T) {
	for _, c := range []struct {
		name         string
		picks        []string
		index        string // staged files
		local, stash string
	}{
		{"staged", []string{"Keep changes staged"}, "four three", "mine\n", ""},
		{"unstaged", []string{"Keep changes unstaged"}, "", "mine\n", ""},
		{"stash", []string{"Reset files too", "Stash"}, "", "one\n", "Before reset to "},
		{"cancel", []string{"Reset files too", "Cancel"}, "", "mine\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, _, git := amendApp(t)
			head, id := git("rev-parse", "HEAD"), git("rev-parse", "HEAD~2")
			write(t, a, "one", "mine\n")
			a.resetTo(snapshotFor(t, a.root), id)
			waitSync(t, a)
			if a.picker == nil || !strings.HasSuffix(a.picker.hint, "leaves out 2 commits") {
				t.Fatal(a.notice)
			}
			for _, pick := range c.picks {
				pickMenu(t, a, pick)
			}
			want := id
			if c.name == "cancel" {
				want = head
			}
			index := strings.Join(strings.Fields(git("diff", "--cached", "--name-only")), " ")
			if got := git("rev-parse", "HEAD"); got != want || index != c.index || disk(t, a, "one") != c.local {
				t.Fatal(a.notice, index, disk(t, a, "one"))
			}
			if list := git("stash", "list"); !strings.Contains(list, c.stash) || (list == "") != (c.stash == "") {
				t.Fatal(list)
			}
			if want == id && !strings.HasSuffix(a.notice, "was "+head[:7]) {
				t.Fatal(a.notice)
			}
		})
	}
}

func TestSyncResetDiscards(t *testing.T) {
	a, _, git := amendApp(t)
	head, id := git("rev-parse", "HEAD"), git("rev-parse", "HEAD~2")
	write(t, a, "one", "mine\n")
	reset := func(id string) {
		t.Helper()
		a.resetTo(snapshotFor(t, a.root), id)
		waitSync(t, a)
		pickMenu(t, a, "Reset files too")
	}
	reset(id)
	pickMenu(t, a, "Discard them")
	a.picker.field.set("other")
	press(a, "Return", 0)
	waitSync(t, a)
	if git("rev-parse", "HEAD") != head || disk(t, a, "one") != "mine\n" {
		t.Fatal("reset without the branch name")
	}
	reset(id)
	pickMenu(t, a, "Discard them")
	a.picker.field.set("test/main")
	press(a, "Return", 0)
	waitSync(t, a)
	if git("rev-parse", "HEAD") != id || disk(t, a, "one") != "one\n" || git("status", "--porcelain") != "" {
		t.Fatal(a.notice)
	}
	// Going forward again must not overwrite a file that Git doesn't know.
	write(t, a, "four", "precious\n")
	reset(head)
	if git("rev-parse", "HEAD") != id || disk(t, a, "four") != "precious\n" || !strings.Contains(a.notice, "untracked") {
		t.Fatal(a.notice)
	}
	must(t, os.Remove(filepath.Join(a.root, "four")))
	reset(head)
	if git("rev-parse", "HEAD") != head || disk(t, a, "four") != "four\n" {
		t.Fatal(a.notice)
	}
}

// Pushing after Amend was switched on must not go unnoticed.
func TestSyncAmendAfterPush(t *testing.T) {
	a, run, git := amendApp(t)
	head := git("rev-parse", "HEAD")
	a.startAmend()
	waitSync(t, a)
	a.commit.set("changed")
	run("update-ref", "refs/remotes/origin/main", "HEAD")
	a.submitCommit()
	waitGitAction(t, a)
	if git("rev-parse", "HEAD") != head || !slices.Contains(menuNames(a), "Cancel") {
		t.Fatal("amended a pushed commit without asking", a.notice)
	}
	pickMenu(t, a, "Cancel")
	if !a.amending() || a.commit.text != "changed" {
		t.Fatal("lost the message", a.commit.text)
	}
	a.submitCommit()
	waitGitAction(t, a)
	pickMenu(t, a, "Amend it anyway")
	waitGitAction(t, a)
	if git("log", "-1", "--format=%s") != "changed" || a.amend != (amendState{}) {
		t.Fatal(a.notice)
	}
}

// An ignored file is only in the way of a reset that writes files.
func TestSyncResetKeepsIgnored(t *testing.T) {
	a, run, git := amendApp(t)
	id := git("rev-parse", "HEAD")
	write(t, a, ".gitignore", "four\n")
	run("rm", "-q", "--cached", "four")
	run("add", ".gitignore")
	run("commit", "-qm", "ignore four")
	head := git("rev-parse", "HEAD")
	write(t, a, "four", "mine\n")
	a.resetTo(snapshotFor(t, a.root), id)
	waitSync(t, a)
	pickMenu(t, a, "Reset files too")
	if git("rev-parse", "HEAD") != head || disk(t, a, "four") != "mine\n" || !strings.HasPrefix(a.notice, "Move ignored file first") {
		t.Fatal(a.notice)
	}
	a.resetTo(snapshotFor(t, a.root), id)
	waitSync(t, a)
	pickMenu(t, a, "Keep changes unstaged")
	if git("rev-parse", "HEAD") != id || disk(t, a, "four") != "mine\n" {
		t.Fatal(a.notice)
	}
}
