package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func answer(t *testing.T, a *app, text string) {
	t.Helper()
	if a.picker == nil || a.picker.submit == nil {
		t.Fatal("nothing to answer:", a.notice)
	}
	a.picker.field.set(text)
	press(a, "Return", 0)
	waitSync(t, a)
}

func labels(actions []menuAction) (names []string) {
	for _, v := range actions {
		names = append(names, v.label)
	}
	return names
}

func runAction(t *testing.T, a *app, actions []menuAction, label string) {
	t.Helper()
	i := slices.IndexFunc(actions, func(v menuAction) bool { return strings.HasPrefix(v.label, label) })
	if i < 0 {
		t.Fatalf("no %q in %q", label, labels(actions))
	}
	actions[i].run()
	waitSync(t, a)
}

func TestSyncTags(t *testing.T) {
	a, run, git := rebaseApp(t)
	id := git("rev-parse", "HEAD~1")
	click := func(refs ...historyRef) []menuAction {
		return a.tagActions(snapshotFor(t, a.root), historyCommit{id: id, refs: refs}, historyHit{ref: -1})
	}
	runAction(t, a, click(), "Create Tag")
	answer(t, a, "v1")
	pickMenu(t, a, "Create tag")
	runAction(t, a, click(), "Create Tag")
	answer(t, a, "v2")
	pickMenu(t, a, "Create tag with")
	answer(t, a, "#2 is out")
	if git("cat-file", "-t", "v1") != "commit" || git("for-each-ref", "--format=%(contents)", "refs/tags/v2") != "#2 is out" {
		t.Fatal(a.notice)
	}
	for name, want := range map[string]string{"v1": "Tag v1 already", "bad name": "Invalid tag name", "-d": "Invalid tag name"} {
		runAction(t, a, click(), "Create Tag")
		if answer(t, a, name); a.picker != nil {
			pickMenu(t, a, "Create tag")
		}
		if !strings.HasPrefix(a.notice, want) {
			t.Fatal(name, a.notice)
		}
	}
	// Both stand for the commit, including the one with an object of its own.
	s := snapshotFor(t, a.root)
	if s.Refs["refs/tags/v1"] != id || s.Refs["refs/tags/v2"] != id {
		t.Fatal(s.Refs)
	}
	refs, err := historyRefs(context.Background(), a.root)
	must(t, err)
	if got := refs[id]; !slices.Equal(got, []historyRef{{name: "v1", tag: true}, {name: "v2", tag: true}}) {
		t.Fatal(got)
	}
	if got := labels(click(refs[id]...)); !slices.Equal(got, []string{"Create Tag Here", "Manage Tags"}) {
		t.Fatal(got)
	}

	push := func(want string) {
		t.Helper()
		runAction(t, a, click(historyRef{name: "v2", tag: true}), "Push tag")
		pickMenu(t, a, "Push tag v2 to origin")
		if !strings.HasPrefix(a.notice, want) {
			t.Fatal(a.notice)
		}
	}
	server := func() string { return git("ls-remote", "--tags", "origin") }
	push("Push tag v2 to origin complete")
	before := server()
	if !strings.Contains(before, git("rev-parse", "refs/tags/v2")) || strings.Contains(before, "v1") {
		t.Fatal(before)
	}
	run("tag", "-f", "v2", "HEAD")
	id = git("rev-parse", "HEAD")
	push("origin · another tag with this name")
	if server() != before {
		t.Fatal("replaced the tag on the server")
	}
	// It moved since the menu opened.
	stale := click(historyRef{name: "v2", tag: true})
	run("tag", "-f", "v2", "HEAD~2")
	runAction(t, a, stale, "Delete tag")
	if pickMenu(t, a, "Delete tag"); !strings.HasPrefix(a.notice, "Tag v2 changed") {
		t.Fatal(a.notice)
	}
	id = git("rev-parse", "HEAD~2")
	runAction(t, a, click(historyRef{name: "v2", tag: true}), "Delete tag")
	if pickMenu(t, a, "Delete tag"); git("tag", "--list") != "v1" || a.notice != "Deleted tag v2 · was "+id[:7] {
		t.Fatal(a.notice)
	}
}

func TestGraphTags(t *testing.T) {
	a, run, git := rebaseApp(t)
	run("tag", "v1", "HEAD")
	run("tag", "-a", "-m", "old", "v0", "HEAD~1")
	run("tag", "tree", "HEAD^{tree}")
	// This one is on no branch.
	run("switch", "-q", "--detach", "HEAD~2")
	write(t, a, "lost", "lost\n")
	run("add", "lost")
	run("commit", "-qm", "lost")
	run("tag", "lost")
	run("switch", "-q", "test/main")
	a.readStatus()
	a.toggleHistory()
	waitGraph(t, a)
	h := a.history
	if slices.ContainsFunc(h.rows, func(c historyCommit) bool { return c.subject == "lost" }) || h.columns != 1 {
		t.Fatal("a tag widened the graph", h.columns)
	}
	head, old := h.rows[0], h.rows[1]
	if len(head.refs) != 2 || !head.refs[1].tag || head.refs[1].name != "v1" || len(old.refs) != 1 || old.refs[0].name != "v0" {
		t.Fatal(head.refs, old.refs)
	}
	// Merging takes a click on the tag itself.
	s := snapshotFor(t, a.root)
	if ref := s.clickedRef(old, historyHit{ref: -1}); ref != "" {
		t.Fatal(ref)
	}
	if ref := s.clickedRef(old, historyHit{ref: 0}); ref != "refs/tags/v0" {
		t.Fatal(ref)
	}
	if g := branchGoal("merge", s, "refs/tags/v0"); g.Message != "Merge tag 'v0' into test/main" || g.ID != old.id {
		t.Fatal(g)
	}
	r := checkoutRequest{head: a.git.head, branch: a.git.branch, id: old.id, ref: old.refs[0]}
	must(t, r.run(context.Background(), a.root))
	if git("rev-parse", "HEAD") != old.id || git("branch", "--show-current") != "" {
		t.Fatal("expected a detached HEAD")
	}
	if _, err := os.Stat(filepath.Join(a.root, "four")); !os.IsNotExist(err) {
		t.Fatal("not checked out")
	}
}

func TestGraphMenuColors(t *testing.T) {
	a, run, _ := rebaseApp(t)
	run("branch", "into", "HEAD~1")
	run("tag", "v1", "HEAD~1")
	run("switch", "-q", "into")
	write(t, a, "side", "side\n")
	run("add", ".")
	run("commit", "-qm", "side")
	run("switch", "-q", "test/main")
	a.readStatus()
	a.toggleHistory()
	waitGraph(t, a)
	s := snapshotFor(t, a.root)
	lane := func(branch string) ink {
		i := slices.IndexFunc(a.history.rows, func(c historyCommit) bool { return c.id == s.Refs["refs/heads/"+branch] })
		return a.laneColor(a.history.rows[i].lane)
	}
	if lane("into") == lane("test/main") {
		t.Fatal("expected two lanes")
	}
	// The name repeats a word of the label.
	v := a.refAction(s, iconMerge, "Merge %s into %s", nil, "refs/heads/into", "refs/heads/test/main")
	if v.label != "Merge into into test/main" || !slices.Equal(v.refs, []menuRef{{6, 10, lane("into"), false, false}, {16, 25, lane("test/main"), false, true}}) {
		t.Fatal(v.label, v.refs)
	}
	if v = a.tagMenu(s, "v1")[1]; v.label != "Delete tag v1" || !slices.Equal(v.refs, []menuRef{{11, 13, a.gold, false, false}}) {
		t.Fatal(v.label, v.refs)
	}
	id := s.Refs["refs/heads/into"]
	if v = a.refAction(s, iconCherry, "Cherry-pick %s", nil, id); v.label != "Cherry-pick "+id[:7] || !slices.Equal(v.refs, []menuRef{{12, 19, lane("into"), true, false}}) {
		t.Fatal(v.label, v.refs)
	}
}
