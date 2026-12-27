package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Open the menu of a commit, or of one of its branches and tags. Return the
// labels with a line between the groups.
func openGraphMenu(t *testing.T, a *app, subject, ref string) []string {
	t.Helper()
	a.syncUI.snap = snapshotFor(t, a.root)
	i := historyIndex(t, a, subject)
	hit := historyHit{ref: -1}
	if ref != "" {
		if hit.ref = slices.IndexFunc(a.commits().rows[i].refs, func(r historyRef) bool { return r.full() == ref }); hit.ref < 0 {
			t.Fatal(ref, a.commits().rows[i].refs)
		}
	}
	a.historyMenu(event{x: 20, y: 60}, i, hit)
	return groupedMenu(t, a)
}

func groupedMenu(t *testing.T, a *app) (names []string) {
	t.Helper()
	if a.treeMenu == nil {
		t.Fatal("no menu:", a.notice)
	}
	for i, v := range a.treeMenu.actions {
		if a.treeMenu.divider(i) {
			names = append(names, "-")
		}
		names = append(names, v.label)
	}
	return names
}

func chooseGraph(t *testing.T, a *app, label string) {
	t.Helper()
	i := slices.IndexFunc(a.treeMenu.actions, func(v menuAction) bool { return strings.HasPrefix(v.label, label) })
	if i < 0 {
		t.Fatalf("no %q in %q", label, labels(a.treeMenu.actions))
	}
	a.chooseTreeAction(i)
	waitSync(t, a)
}

func openGraph(t *testing.T, a *app) {
	t.Helper()
	a.readStatus()
	a.toggleHistory()
	t.Cleanup(a.closeHistory)
	waitGraph(t, a)
}

func TestGraphMenuByTarget(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("push", "-q", "origin", "topic")
	run("branch", "-q", "--set-upstream-to=origin/topic", "topic")
	run("push", "-q", "origin", "topic~1:refs/heads/server")
	run("tag", "v1", "topic")
	openGraph(t, a)
	id := func(ref string) string { return git("rev-parse", ref)[:7] }
	topic, main := id("topic"), id("HEAD")
	compare := []string{"-", "Compare with test/main", "Show Commits Not in test/main", "Select for Comparison"}
	join := func(parts ...[]string) (list []string) {
		for _, part := range parts {
			list = append(list, part...)
		}
		return list
	}
	for _, test := range []struct {
		subject, ref string
		want         []string
	}{
		{"change topic on topic", "", join(
			[]string{"Checkout " + topic, "Create Branch Here", "Create Tag Here", "-", "topic", "v1",
				"-", "Cherry-pick " + topic, "Merge topic into test/main", "Rebase test/main onto topic", "Reset test/main to Here"},
			compare, []string{"-", "Copy Commit ID", "Copy Message", "Copy as Patch"})},
		{"change topic on topic", "refs/heads/topic", join(
			[]string{"Checkout topic", "-", "Pull origin", "-", "Merge topic into test/main", "Rebase test/main onto topic", "Reset test/main to topic",
				"-", "Create Branch Here", "Rename topic"},
			compare, []string{"-", "Copy Branch Name", "-", "Commit " + topic, "-", "Delete local topic"})},
		{"change topic on topic", "refs/tags/v1", join(
			[]string{"Checkout v1", "-", "Push tag v1", "-", "Merge v1 into test/main", "Rebase test/main onto v1", "Reset test/main to v1",
				"-", "Create Branch Here"},
			compare, []string{"-", "Copy Tag Name", "-", "Commit " + topic, "-", "Delete tag v1"})},
		// Nothing to check out, merge or delete here.
		{"change local on main", "refs/heads/test/main", []string{"Pull origin", "Push to origin/test/main", "Set Pull Upstream",
			"-", "Create Branch Here", "Rename test/main", "-", "Select for Comparison", "-", "Copy Branch Name", "-", "Commit " + main}},
	} {
		if got := openGraphMenu(t, a, test.subject, test.ref); !slices.Equal(got, test.want) {
			t.Errorf("%s %s\n got %q\nwant %q", test.subject, test.ref, got, test.want)
		}
	}
	remote := openGraphMenu(t, a, "root", "refs/remotes/origin/server")
	for _, want := range []string{"Checkout origin/server as server", "Fetch origin", "Set as Upstream of test/main", "Delete origin/server on the Server", "Show Commits Since"} {
		if !slices.Contains(remote, want) {
			t.Errorf("no %q in %q", want, remote)
		}
	}
	if slices.Contains(remote, "Merge origin/server into test/main") {
		t.Error("offers to merge what is already there", remote)
	}

	// The menus lead to each other.
	openGraphMenu(t, a, "change topic on topic", "refs/heads/topic")
	chooseGraph(t, a, "Commit ")
	chooseGraph(t, a, "v1")
	if got := groupedMenu(t, a)[0]; got != "Checkout v1" {
		t.Fatal(got)
	}
	// The older side comes first.
	openGraphMenu(t, a, "root", "")
	chooseGraph(t, a, "Compare with")
	waitHistory(t, a)
	if v := a.inspection(); v == nil || v.comparison == nil || v.comparison.target.id != git("rev-parse", "HEAD") {
		t.Fatal("wrong comparison", v)
	}
}

func TestGraphMenuMore(t *testing.T) {
	a, run, _ := mergeApp(t, false)
	for _, name := range strings.Fields("a b c d e f g h i j k l m") {
		run("branch", "x"+name, "topic")
	}
	openGraph(t, a)
	if got := openGraphMenu(t, a, "change topic on topic", ""); !slices.Contains(got, "Branches and Tags") || slices.Contains(got, "xa") {
		t.Fatal(got)
	}
	chooseGraph(t, a, "Branches and Tags")
	if got := groupedMenu(t, a); got[0] != "Checkout Branch" || got[2] != "Find Branch or Tag" {
		t.Fatal(got)
	}
	chooseGraph(t, a, "Find")
	pickMenu(t, a, "xc")
	if got := groupedMenu(t, a)[0]; got != "Checkout xc" {
		t.Fatal(got)
	}
}

func TestSyncGraphBranchActions(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("push", "-q", "origin", "topic")
	run("branch", "-q", "--set-upstream-to=origin/topic", "topic")
	tip := git("rev-parse", "topic")
	run("branch", "-qf", "topic", "topic~1")
	openGraph(t, a)
	openGraphMenu(t, a, "root", "refs/heads/topic")
	chooseGraph(t, a, "Fast-forward to origin/topic")
	if git("rev-parse", "topic") != tip || git("rev-parse", "--abbrev-ref", "topic@{upstream}") != "origin/topic" || !strings.HasPrefix(a.notice, "Fast-forwarded") {
		t.Fatal(a.notice)
	}
	// A branch that went its own way stays.
	own := git("commit-tree", "topic^{tree}", "-p", "topic~1", "-m", "own")
	run("branch", "-qf", "topic", own)
	s := snapshotFor(t, a.root)
	pull, _ := s.targets("topic")
	a.forwardBranch(s, "topic", own, pull)
	waitSync(t, a)
	if git("rev-parse", "topic") != own || !strings.Contains(a.notice, "nothing changed") {
		t.Fatal(a.notice)
	}

	// Push it from another branch.
	next := git("commit-tree", "topic^{tree}", "-p", tip, "-m", "next")
	run("branch", "-qf", "topic", next)
	head := git("rev-parse", "HEAD")
	s = snapshotFor(t, a.root)
	_, push := s.targets("topic")
	p := pushReview{snapshot: s, target: push, branch: "topic"}
	must(t, p.prepare(context.Background()))
	if len(p.outgoing) != 1 {
		t.Fatal(p.outgoing)
	}
	run("branch", "-qf", "topic", own)
	if err := p.send(context.Background(), nil); err != errCheckoutMoved {
		t.Fatal("pushed a branch that moved", err)
	}
	run("branch", "-qf", "topic", next)
	must(t, p.send(context.Background(), nil))
	if got := git("ls-remote", "origin", "refs/heads/topic"); !strings.HasPrefix(got, next) || git("rev-parse", "HEAD") != head {
		t.Fatal(got)
	}
	// Publishing sets the upstream of that branch, not of the current one.
	run("branch", "-q", "--no-track", "fresh", "topic")
	s = snapshotFor(t, a.root)
	p = pushReview{snapshot: s, target: s.target("origin", "fresh"), branch: "fresh", track: true}
	must(t, p.prepare(context.Background()))
	must(t, p.send(context.Background(), nil))
	if git("rev-parse", "--abbrev-ref", "fresh@{upstream}") != "origin/fresh" || git("rev-parse", "--abbrev-ref", "@{upstream}") != "origin/test/main" {
		t.Fatal("wrong upstream")
	}
}

func TestSyncGraphEditCommit(t *testing.T) {
	a, _, git := rebaseApp(t)
	openGraph(t, a)
	edit := func(subject, action string) {
		t.Helper()
		openGraphMenu(t, a, subject, "")
		chooseGraph(t, a, "Edit Commit")
		chooseGraph(t, a, action)
	}
	edit("three", "Squash")
	wantRebase(t, a, 1, "pick two", "squash three", "pick four")
	a.closeRebase()
	waitGraph(t, a)
	edit("three", "Reword")
	wantRebase(t, a, 0, "reword three", "pick four")
	if a.focus != rebaseMessage {
		t.Fatal(a.focus)
	}
	a.closeRebase()
	waitGraph(t, a)
	head := git("rev-parse", "HEAD")
	edit("three", "Drop")
	wantRebase(t, a, 0, "drop three", "pick four")
	if git("rev-parse", "HEAD") != head {
		t.Fatal("rewrote the branch before Start")
	}
	a.closeRebase()
	waitGraph(t, a)
	// Dropping the last commit has to leave one in the list.
	edit("four", "Drop")
	wantRebase(t, a, 1, "pick three", "drop four")
	a.closeRebase()
	waitGraph(t, a)
	openGraphMenu(t, a, "root", "")
	chooseGraph(t, a, "Edit Commit")
	if got := labels(a.treeMenu.actions); len(got) != 3 {
		t.Fatal("the first commit has no parent to squash into", got)
	}
}

func TestSyncGraphDropLast(t *testing.T) {
	a, run, git := mergeApp(t, false)
	drop := func(want string) {
		t.Helper()
		run("commit", "-q", "--allow-empty", "-m", "last")
		a.rebaseCommit(snapshotFor(t, a.root), git("rev-parse", "HEAD"), "drop")
		waitSync(t, a)
		if a.rebase != nil || !strings.HasPrefix(a.notice, want) {
			t.Fatal(a.notice)
		}
	}
	run("merge", "-q", "--no-ff", "-m", "merge", "topic")
	drop("Reset to merge " + git("rev-parse", "HEAD")[:7])
	run("switch", "-q", "--orphan", "alone")
	drop("Keep at least one commit")
}

func TestGraphCopyPatch(t *testing.T) {
	a, run, git := mergeApp(t, false)
	ctx := context.Background()
	patch, err := commitPatch(ctx, a.root, "topic")
	must(t, err)
	file := filepath.Join(t.TempDir(), "patch")
	must(t, os.WriteFile(file, []byte(patch), 0644))
	run("am", "-q", file)
	if git("log", "-1", "--format=%s") != "change topic on topic" {
		t.Fatal(patch)
	}
	run("commit", "-q", "--allow-empty", "-m", "subject", "-m", "body")
	if text, err := commitText(ctx, a.root, "HEAD"); err != nil || text != "subject\n\nbody" {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := commitPatch(ctx, a.root, "HEAD"); err == nil {
		t.Fatal("copied an empty patch")
	}
}

func TestGraphRemoteNames(t *testing.T) {
	s := syncSnapshot{Remotes: []string{"team", "team/fork"}, URLs: "remote.team.url\nhttps://example.com/a/b\x00remote.team/fork.url\ngit@github.com:duck/quack.git\x00"}
	if r, b := s.splitRemote("refs/remotes/team/fork/feat/x"); r != "team/fork" || b != "feat/x" {
		t.Fatal(r, b)
	}
	if r, b := s.splitRemote("refs/heads/team/x"); r != "" || b != "" {
		t.Fatal(r, b)
	}
	if name, repo := s.github(""); name != "team/fork" || repo != "duck/quack" {
		t.Fatal(name, repo)
	}
	if _, repo := s.github("team"); repo != "" {
		t.Fatal(repo)
	}
	if got := escapeRef("feat/a#b?"); got != "feat/a%23b%3F" {
		t.Fatal(got)
	}
}

// Nothing in the user's settings may break the patch.
func TestGraphCopyPatchSettings(t *testing.T) {
	a, run, git := mergeApp(t, false)
	write(t, a, "blank", "one\n\n")
	run("add", "blank")
	run("commit", "-qm", "before")
	write(t, a, "blank", "two\n\n")
	run("commit", "-qam", "after")
	want := git("rev-parse", "HEAD^{tree}")
	run("config", "format.signature", "")
	run("config", "format.coverLetter", "true")
	run("config", "format.noprefix", "true")
	patch, err := commitPatch(context.Background(), a.root, "HEAD")
	must(t, err)
	file := filepath.Join(t.TempDir(), "patch")
	must(t, os.WriteFile(file, []byte(patch), 0644))
	run("reset", "-q", "--hard", "HEAD~1")
	run("am", "-q", file)
	if git("rev-parse", "HEAD^{tree}") != want || git("log", "-1", "--format=%s") != "after" {
		t.Fatal(patch)
	}
}

// A branch without an upstream can be on the server already.
func TestSyncGraphPublishAgain(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("push", "-q", "origin", "topic~1:refs/heads/topic")
	publish := func() {
		t.Helper()
		a.publishBranch(snapshotFor(t, a.root), "topic")
		pickMenu(t, a, "origin")
		press(a, "Return", 0)
	}
	publish()
	pickMenu(t, a, "Push to origin/topic")
	pickMenu(t, a, "Push 1 commit to origin/topic")
	pickMenu(t, a, "Push 1 commit to origin/topic")
	if got := git("ls-remote", "origin", "refs/heads/topic"); !strings.HasPrefix(got, git("rev-parse", "topic")) {
		t.Fatal(got, a.notice)
	}
	// Nothing is left to push.
	publish()
	if got := menuNames(a); len(got) != 2 {
		t.Fatal(got)
	}
	pickMenu(t, a, "Set as Upstream of topic")
	if git("rev-parse", "--abbrev-ref", "topic@{upstream}") != "origin/topic" || git("rev-parse", "--abbrev-ref", "@{upstream}") != "origin/test/main" {
		t.Fatal(a.notice)
	}
}

// With a fork, a commit can be on another remote than origin.
func TestSyncGraphGitHubRemote(t *testing.T) {
	a, run, git := mergeApp(t, false)
	run("remote", "set-url", "origin", "https://github.com/duck/fork")
	run("remote", "add", "upstream", "https://github.com/pond/quack")
	run("update-ref", "refs/remotes/upstream/topic", "topic")
	s := snapshotFor(t, a.root)
	for ref, want := range map[string]string{"topic": "pond/quack", "origin/test/main": "duck/fork", "HEAD": ""} {
		repo, err := s.githubWith(context.Background(), git("rev-parse", ref))
		if repo != want || (err == nil) != (want != "") {
			t.Error(ref, repo, err)
		}
	}
}

func TestSyncGraphPullRemote(t *testing.T) {
	for _, current := range []bool{false, true} {
		a, run, git := mergeApp(t, false)
		name, subject := "topic", "change topic on topic"
		if current {
			name, subject = "test/main", "change local on main"
		} else {
			run("push", "-u", "origin", name)
		}
		bare := filepath.Join(t.TempDir(), "upstream.git")
		run("init", "--bare", bare)
		run("remote", "add", "upstream", bare)
		next := git("commit-tree", name+"^{tree}", "-p", name, "-m", "next")
		run("push", bare, next+":refs/heads/"+name)
		head := git("rev-parse", "HEAD")
		write(t, a, "a", "staged\n")
		run("add", "a")
		write(t, a, "a", "dirty\n")
		before := git("diff", "HEAD")
		index := git("write-tree")
		openGraph(t, a)
		menu := openGraphMenu(t, a, subject, "refs/heads/"+name)
		if !slices.Contains(menu, "Pull origin") {
			t.Fatal(menu)
		}
		chooseGraph(t, a, "Pull upstream")
		if current {
			head = next
		}
		if git("rev-parse", name) != next || git("rev-parse", "HEAD") != head || git("branch", "--show-current") != "test/main" || git("rev-parse", "--abbrev-ref", name+"@{upstream}") != "origin/"+name || git("diff", "HEAD") != before || git("write-tree") != index {
			t.Fatal(name, a.notice)
		}
	}
}
