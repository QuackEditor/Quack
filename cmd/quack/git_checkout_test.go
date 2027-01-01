package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func waitBranchPicker(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.syncUI.busy != nil && time.Now().Before(deadline) {
		a.pollSync(time.Now())
		time.Sleep(time.Millisecond)
	}
	if a.syncUI.busy != nil || a.picker == nil {
		t.Fatal("branch picker unavailable", a.notice)
	}
}

func TestBranchPickerLoadingDelay(t *testing.T) {
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	u := &a.syncUI
	for _, slow := range []bool{false, true} {
		start := time.Now()
		a.pickBranch()
		at := u.labelAt
		if at.Before(start.Add(100*time.Millisecond)) || at.After(time.Now().Add(100*time.Millisecond)) {
			t.Fatal("expected a 100 ms delay from branch lookup")
		}
		a.typed("missing")
		// Hold the result so the timing checks don't depend on Git's speed.
		var done func()
		select {
		case done = <-u.busy:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out reading branches")
		}
		a.paint = false
		a.pollSync(at.Add(-time.Millisecond))
		a.pollGitProgress(at.Add(-time.Millisecond))
		if a.paint || u.visibleLabel() != "" || a.emptyPickerMessage() != "" {
			t.Fatal("showed progress before 100 ms")
		}
		if wait := a.inputTimeout(32, at.Add(-time.Millisecond)); wait != 1 {
			t.Fatal("expected to wake at the progress deadline, got wait", wait)
		}
		if slow {
			a.pollSync(at)
			a.pollGitProgress(at)
			if !a.paint || u.visibleLabel() != "Reading branches" || a.emptyPickerMessage() != "Reading branches…" {
				t.Fatal("missing progress at 100 ms")
			}
			a.paint = false
		}
		u.busy <- done
		a.pollSync(at.Add(time.Millisecond))
		a.pollGitProgress(at.Add(time.Millisecond))
		if !a.paint || !u.labelAt.IsZero() || u.visibleLabel() != "" || a.emptyPickerMessage() != "No matching branches" {
			t.Fatal("completed lookup did not show the filtered result")
		}
		press(a, "Escape", 0)
	}
}

func TestBranchPickerSidebars(t *testing.T) {
	root, git := syncFixture(t)
	git("branch", "gh-pages")
	git("update-ref", "refs/remotes/origin/gh-pages", "gh-pages")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/test/main")
	git("commit", "--allow-empty", "-qm", "advance main")
	git("update-ref", "refs/remotes/origin/new/topic", "HEAD")
	a := historyApp(t, root)
	a.h = 560
	prepareStatusPainter(a)
	a.strong = a.small
	a.toggleHistory()
	waitHistory(t, a)
	open := func(query string) {
		t.Helper()
		a.syncUI.snap = snapshotFor(t, root)
		a.drawStatus()
		clickAt(a, a.status.branches.x+5, a.status.branches.y+10)
		if a.picker == nil {
			t.Fatal("missing branch caret", a.Width)
		}
		a.typed(query) // typing before the worker returns must filter the results
		waitBranchPicker(t, a)
	}
	open("")
	names := menuNames(a)
	if !slices.Equal(names, []string{"", "test/main · Current", "gh-pages · now", "", "origin/new/topic · Track remote", "origin/test/main · now"}) || a.picker.selected != 1 {
		t.Fatal(names, a.picker.selected)
	}
	a.typed("missing")
	press(a, "Return", 0)
	if a.picker == nil || len(a.picker.matches) != 0 || a.gitJob != nil {
		t.Fatal("empty search started a checkout")
	}
	press(a, "Escape", 0)
	if a.picker != nil || a.focus != "tree" || a.gitJob != nil {
		t.Fatal("cancel did not restore the graph")
	}
	open("GHP")
	press(a, "Return", 0)
	waitHistory(t, a)
	if a.git.branch != "gh-pages" || a.history.branch != "gh-pages" {
		t.Fatal(a.git.branch, a.notice)
	}

	a.toggleGitView()
	a.Width = 150
	open("new/topic")
	press(a, "Return", 0)
	waitGitAction(t, a)
	upstream, err := gitRun(context.Background(), root, "", "rev-parse", "--abbrev-ref", "@{upstream}")
	must(t, err)
	if upstream != "origin/new/topic" || a.gitView == nil || a.history != nil {
		t.Fatal("tracking checkout from Changes", upstream, a.notice)
	}
}

func TestBranchPickerCommand(t *testing.T) {
	root, git := syncFixture(t)
	git("branch", "gh-pages")
	git("commit", "--allow-empty", "-qm", "advance main")
	a := historyApp(t, root)
	a.open("a")
	open := func() {
		t.Helper()
		press(a, "P", ctrl|shift)
		a.typed("checkout branch")
		press(a, "Return", 0)
		a.typed("gh-pages")
		waitBranchPicker(t, a)
	}
	a.typed("draft")
	d := a.doc()
	before := d.root
	open()
	press(a, "Return", 0)
	if a.dialog != "switch" || a.gitJob != nil {
		t.Fatal("checkout skipped draft confirmation")
	}
	press(a, "Escape", 0)
	if !a.hasDrafts() || d.root != before || a.checkout != nil {
		t.Fatal("cancel lost draft")
	}
	open()
	git("branch", "-f", "gh-pages", "HEAD")
	press(a, "Return", 0)
	press(a, "Return", 0)
	a.finishSave(true)
	waitGitAction(t, a)
	if a.notice != errCheckoutMoved.Error() {
		t.Fatal("expected stale branch to be rejected", a.notice)
	}
}

func TestBranchPickerDefersRefresh(t *testing.T) {
	root, git := syncFixture(t)
	git("branch", "gh-pages")
	git("commit", "--allow-empty", "-qm", "advance main")
	a := historyApp(t, root)
	a.focused = true
	a.toggleHistory()
	waitHistory(t, a)
	a.syncUI.snap = snapshotFor(t, root)
	a.pickBranch()
	a.typed("gh-pages")
	waitBranchPicker(t, a)
	a.syncUI.next = time.Now().Add(-time.Second)
	a.pollSync(time.Now())
	picker := a.picker
	for _, dialog := range []string{"switch", "keepBranch"} {
		a.dialog, a.picker = dialog, nil
		a.pollSync(time.Now())
	}
	a.dialog, a.picker = "", picker
	press(a, "Return", 0)
	if a.gitJob == nil {
		t.Fatal("background refresh blocked the checkout", a.notice)
	}
	waitGitAction(t, a)
	if a.pollSync(time.Now()); a.syncUI.busy == nil {
		t.Fatal("refresh did not resume")
	}
	<-a.syncUI.busy
}

func TestRequestedFileClosesCheckoutQuestion(t *testing.T) {
	root, _ := syncFixture(t)
	other := filepath.Join(root, "b")
	must(t, os.WriteFile(other, []byte("b"), 0644))
	a := historyApp(t, root)
	a.open("a")
	a.typed("draft")
	for _, dialog := range []string{"switch", "keepBranch"} {
		a.requestCheckout(checkoutRequest{head: a.git.head, branch: a.git.branch, ref: historyRef{name: "topic"}})
		if dialog == "keepBranch" {
			a.finishCheckout(errDetachedWork)
		}
		a.openRequestedFile("missing")
		if a.dialog != dialog || a.checkout == nil {
			t.Fatal("a file that does not open should leave the question", a.dialog)
		}
		a.openRequestedFile("b")
		if a.dialog != "" || a.activeName() != "b" {
			t.Fatal("did not open the file", a.dialog, a.activeName())
		}
		must(t, os.WriteFile(other, []byte("changed for "+dialog), 0644))
		must(t, os.WriteFile(filepath.Join(root, "new "+dialog), nil, 0644))
		a.focused = false
		a.gainFocus()
		if got := contents(a.doc().root); got != "changed for "+dialog {
			t.Fatalf("focus did not reload the file after %s: %q", dialog, got)
		}
		if !slices.ContainsFunc(a.entries, func(e entry) bool { return e.name == "new "+dialog }) {
			t.Fatal("focus did not refresh the tree after", dialog)
		}
	}
	a.checkout, a.gitJob = &checkoutRequest{}, make(chan gitResult)
	a.openRequestedFile("a")
	if a.checkout == nil {
		t.Fatal("opening a file dropped a running checkout")
	}
}

func TestBranchPickerEscapeStopsRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 30\n"), 0755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	a.pickBranch()
	press(a, "Escape", 0)
	for deadline := time.Now().Add(5 * time.Second); a.syncUI.busy != nil && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		a.pollSync(time.Now())
	}
	if a.syncUI.busy != nil || a.picker != nil || a.notice != "" {
		t.Fatal("dismissed picker kept reading branches", a.notice)
	}
}

func TestBranchPickerCommitDates(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", "2020-01-01T00:00:00Z")
	root, git := syncFixture(t)
	t.Setenv("GIT_COMMITTER_DATE", "2022-01-01T00:00:00Z")
	git("tag", "-a", "a-old", "-m", "later annotation")
	git("update-ref", "refs/remotes/origin/a-old", "HEAD")
	t.Setenv("GIT_COMMITTER_DATE", "2021-01-01T00:00:00Z")
	git("switch", "-c", "z-new")
	git("commit", "--allow-empty", "-qm", "newer")
	git("tag", "z-new-tag")
	git("update-ref", "refs/remotes/origin/z-topic", "HEAD")
	git("switch", "test/main")
	a := historyApp(t, root)
	a.pickBranch()
	waitBranchPicker(t, a)
	now := time.Now().Unix()
	old := historyAge(now - 1577836800)
	newer := historyAge(now - 1609459200)
	want := []string{"", "z-new · " + newer, "test/main · Current", "", "origin/z-topic · Track remote", "origin/a-old · Track remote", "", "z-new-tag · " + newer, "a-old · " + old}
	if got := menuNames(a); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestWorkspaceBranchPicker(t *testing.T) {
	dir, git := syncFixture(t)
	other, _ := syncFixture(t)
	git("branch", "local-topic")
	git("tag", "-a", "version-one", "-m", "annotated")
	git("update-ref", "refs/remotes/origin/new/topic", "HEAD")
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: other}, {Path: dir}}}))
	a.GitFolder = a.workspace.folders[1].key
	a.git.requested = true
	waitRepoPanel(t, a)
	a.pickStatusBranch()
	if !a.picking(branchPicker) || !a.picker.loadingSync {
		t.Fatal("picker did not open immediately")
	}
	waitBranchPicker(t, a)
	want := []string{"", "test/main · Current", "local-topic · now", "", "origin/new/topic · Track remote", "", "version-one · now"}
	if got := menuNames(a); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	press(a, "Escape", 0)
	for _, test := range []struct{ query, branch string }{
		{"new/topic", "new/topic"},
		{"version-one", "HEAD " + snapshotFor(t, dir).Head[:7]},
		{"local-topic", "local-topic"},
	} {
		a.pickStatusBranch()
		a.typed(test.query)
		waitBranchPicker(t, a)
		press(a, "Return", 0)
		waitWorkspaceMerge(t, a)
		waitRepoPanel(t, a)
		if a.picker != nil || a.selectedRepo().status.branch != test.branch || snapshotFor(t, other).Branch != "test/main" {
			t.Fatal("checkout", test.query, a.selectedRepo().status.branch, a.notice)
		}
		if test.query == "new/topic" {
			upstream, err := gitRun(t.Context(), dir, "", "rev-parse", "--abbrev-ref", "@{upstream}")
			must(t, err)
			if upstream != "origin/new/topic" {
				t.Fatal(upstream)
			}
		}
	}
}
