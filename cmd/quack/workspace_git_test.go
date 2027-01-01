package main

import (
	"os"
	"path/filepath"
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
