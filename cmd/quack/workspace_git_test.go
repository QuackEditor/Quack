package main

import (
	"github.com/QuackEditor/Quack/internal/remotehost"
	"os"
	"path/filepath"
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
	run("commit", "-qm", "staged only")
	check("CommitPatch", snapshotFor(t, dir).Head, 1, 1)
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
