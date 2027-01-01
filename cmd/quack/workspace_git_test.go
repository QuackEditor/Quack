package main

import (
	"fmt"
	"github.com/QuackEditor/Quack/internal/remotehost"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceBulkGit(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var jobs []repositoryAction
	for i, msg := range []string{"shared", "override", "stale"} {
		dir, run := syncFixture(t)
		must(t, os.WriteFile(filepath.Join(dir, "a"), []byte("new\n"), 0600))
		run("add", "a")
		repo := folderRepo{root: dir, key: msg, snapshot: snapshotFor(t, dir), status: readGitStatus(t.Context(), dir, gitStatus{})}
		jobs = append(jobs, repositoryAction{op: "Commit", repo: repo, message: msg})
		if i == 2 {
			run("reset", "--quiet", "HEAD", "--", "a")
		}
	}
	runRepoJobs(t.Context(), jobs)
	for i, job := range jobs {
		if i == 2 {
			if job.err == nil {
				t.Fatal("stale index committed")
			}
			continue
		}
		must(t, job.err)
		actual, err := gitRun(t.Context(), job.repo.root, "", "log", "-1", "--format=%s")
		must(t, err)
		if actual != job.message {
			t.Fatal("wrong message", actual)
		}
		job.repo.snapshot = snapshotFor(t, job.repo.root)
		job.op = "Push"
		must(t, job.run(t.Context()))
		job.op = "Fetch"
		must(t, job.run(t.Context()))
	}
}

func TestWorkspaceTimelineAndGraph(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir, git := syncFixture(t)
	other, _ := syncFixture(t)
	must(t, os.Mkdir(filepath.Join(dir, "pkg"), 0755))
	git("mv", "a", "pkg/a")
	git("commit", "-qm", "move file")
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: filepath.Join(dir, "pkg")}, {Path: other}}}))
	name := filepath.Join(a.workspace.folders[0].key, "a")
	a.loadHistory(name)
	waitHistory(t, a)
	if len(a.history.rows) != 2 || a.history.rows[0].subject != "move file" {
		t.Fatalf("missing folder history: %+v", a.history.rows)
	}
	repo := folderRepo{key: a.workspace.folders[0].key, root: dir, status: readGitStatus(t.Context(), dir, gitStatus{})}
	a.showRepoGraph(workspaceGraph{repo: repo})
	waitHistory(t, a)
	if a.history.total != 2 || a.history.rows[0].subject != "move file" {
		t.Fatal("missing graph rows", a.history.total)
	}
	a.history.query.set("author:Quack move")
	a.updateHistoryQuery()
	waitHistory(t, a)
	if a.history.total != 1 || a.history.rows[0].subject != "move file" {
		t.Fatal("graph search", a.history.rows)
	}
	a.history.query.set("")
	a.updateHistoryQuery()
	if a.history.total != 2 {
		t.Fatal("clearing search lost graph")
	}
}

func TestWorkspaceBranches(t *testing.T) {
	dir, run := syncFixture(t)
	testRepoSwitch(t, folderRepo{root: dir, key: "repo"}, dir, run)
}

func testRepoSwitch(t *testing.T, repo folderRepo, dir string, run func(...string)) {
	t.Helper()
	run("branch", "topic/a")
	ctx := t.Context()
	must(t, repo.branchSnapshot(ctx))
	list, e := repo.gitRequest(ctx, remotehost.GitRequest{Operation: "Branches"})
	must(t, e)
	tip := repo.status.head
	if !strings.Contains(string(list.Data), tip+"\x00topic/a\n") {
		t.Fatal(string(list.Data))
	}
	op := repositoryAction{op: "Switch", repo: repo, branch: remotehost.GitRequest{Name: "topic/a", Tip: "stale"}}
	if op.run(ctx) == nil {
		t.Fatal("accepted stale branch")
	}
	op.branch.Tip = tip
	must(t, os.WriteFile(filepath.Join(dir, "untracked"), []byte("edits"), 0600))
	if op.run(ctx) == nil {
		t.Fatal("accepted changed checkout")
	}
	must(t, repo.branchSnapshot(ctx))
	op.repo = repo
	if op.run(ctx) == nil {
		t.Fatal("switched with untracked files")
	}
	must(t, os.Remove(filepath.Join(dir, "untracked")))
	must(t, repo.branchSnapshot(ctx))
	op.repo = repo
	must(t, op.run(ctx))
	must(t, repo.branchSnapshot(ctx))
	if repo.status.branch != "topic/a" {
		t.Fatal(repo.status.branch)
	}
	op = repositoryAction{op: "Checkout", repo: repo, branch: remotehost.GitRequest{Remote: "origin", Ref: "refs/heads/*", Name: "unsafe"}}
	if op.run(ctx) == nil {
		t.Fatal("accepted wildcard ref")
	}
}

func TestWorkspacePatches(t *testing.T) {
	dir, run := syncFixture(t)
	repo := folderRepo{root: dir, key: "repo"}
	ctx := t.Context()
	s := snapshotFor(t, dir)
	check := func(op, name string, added, removed int) {
		t.Helper()
		o, e := repo.patch(ctx, op, name)
		must(t, e)
		if !o.external || o.count != 1 || o.files[0].name != "a" || o.added != added || o.removed != removed {
			t.Fatalf("bad %s overview: %+v", op, o)
		}
	}
	check("CommitPatch", s.Head, 1, 0)
	path := filepath.Join(dir, "a")
	must(t, os.WriteFile(path, []byte("stage\n"), 0600))
	run("add", "a")
	must(t, os.WriteFile(path, []byte("stage\nmore\n"), 0600))
	check("StagedPatch", "a", 1, 1)
	check("WorkingPatch", "a", 1, 0)
	check("WorkingPatch", "", 1, 0)
	check("StagedPatch", "", 1, 1)
	run("commit", "-qm", "staged only")
	check("CommitPatch", snapshotFor(t, dir).Head, 1, 1)
	tip := snapshotFor(t, dir).Head
	check("RangePatch", s.Head+".."+tip, 1, 1)
	for op, want := range map[string]string{"CommitMessage": "staged only", "FormatPatch": "diff --git a/a b/a"} {
		out, err := repo.gitRequest(ctx, remotehost.GitRequest{Operation: op, Name: tip})
		must(t, err)
		if !strings.Contains(string(out.Data), want) {
			t.Fatalf("%s: %q", op, out.Data)
		}
	}
	if _, e := repo.patch(ctx, "CommitPatch", strings.Repeat("-", 40)); e == nil {
		t.Fatal("accepted invalid object")
	}
	if _, e := repo.patch(ctx, "WorkingPatch", "../a"); e == nil {
		t.Fatal("accepted non-project path")
	}
	if _, e := repo.patch(ctx, "Stage", "a"); e == nil {
		t.Fatal("preview accepted mutation")
	}
}

func TestWorkspaceGraphPaging(t *testing.T) {
	dir, _ := gitFixture(t)
	testWorkspaceGraphPaging(t, dir, nil)
}

func testWorkspaceGraphPaging(t *testing.T, dir string, server *remoteServer) {
	t.Helper()
	const commits = historyPage*3 + 9
	var input strings.Builder
	for i := 0; i < commits; i++ {
		msg := fmt.Sprintf("change-%04d", i)
		fmt.Fprintf(&input, "commit refs/heads/test/main\ncommitter Quack <test@example.org> %d +0000\ndata %d\n%s\n\n", 1700000000+i, len(msg), msg)
	}
	_, err := gitRun(t.Context(), dir, input.String(), "fast-import", "--quiet")
	must(t, err)
	a := historyApp(t, t.TempDir())
	a.w, a.h = 1100, 700
	loc := dir
	if server != nil {
		loc = server.project.url
	}
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: loc}}}))
	if server != nil {
		f := a.workspace.folders[0]
		f.ssh.server = server
		a.WorkspaceSSH = map[string]bool{f.Path: true}
	}
	a.prefs.GraphPanel, a.git.requested = true, true
	waitRepoPanel(t, a)
	h := a.graph
	if h == nil {
		t.Fatal("missing graph", a.notice)
	}
	if len(h.rows) != historyPage || h.total != commits || h.next == nil {
		t.Fatal("first page", len(h.rows), h.total, h.err)
	}
	// Find a commit outside the loaded page before scrolling.
	a.openHistorySearch()
	a.history.query.set("change-0000")
	a.updateHistoryQuery()
	waitRepoPanel(t, a)
	if len(a.history.rows) != 1 || a.history.rows[0].subject != "change-0000" {
		t.Fatal("search", len(a.history.rows), a.history.err)
	}
	a.clearHistorySearch()
	a.clearHistorySearch()
	waitRepoPanel(t, a)
	h = a.graph
	for h.next != nil {
		before := len(h.rows)
		h.row = position(before - 4)
		waitRepoPanel(t, a)
		if len(h.rows) <= before {
			t.Fatal("stalled", before, h.err)
		}
	}
	if len(h.rows) != commits {
		t.Fatal("loaded", len(h.rows))
	}
	for i, c := range h.rows {
		if c.subject != fmt.Sprintf("change-%04d", commits-i-1) {
			t.Fatal(i, c.subject)
		}
	}
}

func TestWorkspaceGraphContextMenus(t *testing.T) {
	dir, git := syncFixture(t)
	other, _ := syncFixture(t)
	git("branch", "topic")
	git("tag", "v1")
	git("commit", "--allow-empty", "-qm", "next")
	must(t, os.WriteFile(filepath.Join(dir, "a"), []byte("changed\n"), 0600))
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: other}, {Path: dir}}}))
	repo := folderRepo{key: a.workspace.folders[1].key, root: dir}
	repo.readStatus(t.Context())
	a.showRepoGraph(workspaceGraph{repo: repo})
	waitHistory(t, a)
	e := event{x: 55, y: 101, button: 3}
	open := func(hit historyHit) {
		t.Helper()
		a.treeMenu = nil
		a.historyMenu(e, 1, hit)
		if a.treeMenu == nil || a.treeMenu.x != e.x || a.treeMenu.y != e.y || a.picker != nil {
			t.Fatal("expected a context menu at the click", a.notice)
		}
	}
	require := func(want ...string) {
		t.Helper()
		got := groupedMenu(t, a)
		for _, label := range want {
			if !slices.Contains(got, label) {
				t.Fatalf("missing %q in %q", label, got)
			}
		}
	}
	c := a.history.rows[1]
	open(historyHit{ref: -1})
	require("View Commit Changes", "topic", "v1", "Compare with test/main", "Copy Commit ID", "Copy Subject", "Copy Message", "Copy as Patch", "Workspace Git Changes", "Switch Branch…", "Merge Branch…", "Refresh Graph")
	chooseGraph(t, a, "Select for Comparison")
	open(historyHit{more: true})
	require("topic", "v1", "Commit "+shortRef(c.id))
	chooseGraph(t, a, "topic")
	require("Checkout topic", "Copy Branch Name", "Compare with Selected", "Merge topic into test/main")
	chooseGraph(t, a, "Commit ")
	require("View Commit Changes")
	for i, r := range c.refs {
		open(historyHit{ref: i})
		if r.tag {
			require("Copy Tag Name", "Merge v1 into test/main")
		} else {
			require("Copy Branch Name")
		}
	}
	a.treeMenu = nil
	a.openFolderChange(repo, entry{name: "a"}, &e)
	require("Open File", "View Unstaged Changes", "Stage Saved File")
	if a.treeMenu.x != e.x || a.treeMenu.y != e.y || a.picker != nil {
		t.Fatal("wrong file menu")
	}
}
