package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

func waitWorkspaceMerge(t *testing.T, a *app) {
	t.Helper()
	until := time.Now().Add(12 * time.Second)
	for a.repoJob != nil || a.scanning != nil {
		if time.Now().After(until) {
			t.Fatalf("merge timeout: %s", a.notice)
		}
		if a.repoJob != nil {
			a.pollRepoJob()
		}
		if a.scanning != nil {
			a.pollScan()
		}
		time.Sleep(time.Millisecond)
	}
}

func selectMergeRow(t *testing.T, a *app, label string) {
	t.Helper()
	if a.picker == nil {
		t.Fatal("no menu for", label, a.notice)
	}
	p := a.picker
	for i, c := range p.matches {
		item := p.action(c)
		if item != nil && item.label == label {
			p.selected = i
			a.finishCommands(true)
			waitWorkspaceMerge(t, a)
			return
		}
	}
	t.Fatalf("missing %q in %s: %v", label, p.title.label, p.matches)
}

func TestWorkspaceMergeWorkflow(t *testing.T) {
	for _, ssh := range []bool{false, true} {
		name := "local"
		if ssh {
			name = "ssh"
		}
		t.Run(name, func(t *testing.T) {
			if ssh {
				if runtime.GOOS != "linux" || os.Getenv("QUACK_TEST_SERVER") == "" {
					t.Skip("requires Linux SSH shim and helper")
				}
				sshFixture(t)
				t.Setenv("HOME", t.TempDir())
			}
			dir, run := syncFixture(t)
			other, _ := syncFixture(t)
			root := dir
			if ssh {
				root = "ssh://test.invalid" + dir
			}
			change := func(text string) {
				must(t, os.WriteFile(filepath.Join(dir, "a"), []byte(text+"\n"), 0600))
				run("commit", "-qam", text)
			}
			run("switch", "-qc", "topic")
			change("incoming")
			run("switch", "-q", "test/main")
			change("current")
			a := historyApp(t, t.TempDir())
			a.focused = true
			a.h = 700
			prepareStatusPainter(a)
			a.strong = a.small
			must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: other, Name: "Other"}, {Path: root, Name: "Target"}}}))
			f := a.workspace.folders[1]
			if ssh {
				a.WorkspaceSSH = map[string]bool{f.Path: true}
				platform, e := f.ssh.platform(t.Context())
				must(t, e)
				data, e := os.ReadFile(os.Getenv("QUACK_TEST_SERVER"))
				must(t, e)
				f.ssh.server, e = f.ssh.installRemote(t.Context(), platform, data)
				must(t, e)
			}
			a.open(filepath.Join(a.workspace.folders[0].key, "a"))
			a.typed("unrelated ")
			otherTab := a.current()
			a.openCommands()
			if !slices.ContainsFunc(a.picker.all, func(c command) bool { return c.id == mergeOther }) {
				t.Fatal("no merge command")
			}
			a.finishCommands(false)
			a.runCommand(command{id: mergeOther})
			waitWorkspaceMerge(t, a)
			selectMergeRow(t, a, "Target"+func() string {
				if ssh {
					return " · test.invalid"
				}
				return ""
			}()+" · test/main")
			selectMergeRow(t, a, "topic")
			selectMergeRow(t, a, "Merge")
			w, c := a.syncUI.workspaceMerge, a.merging()
			if w == nil || w.repo.root != f.Path || c == nil || !c.unresolved() || !a.conflictsShown() || !a.mergeTabOpen() {
				t.Fatal("missing merge editor", a.notice, a.syncUI.snap)
			}
			if !strings.HasPrefix(c.record.Conflict.Name, f.key+string(filepath.Separator)) {
				t.Fatal("unscoped path")
			}
			a.finishMergeEdit(c, 5)
			if c.problem == "" || a.repoJob != nil {
				t.Fatal("accepted conflict markers")
			}
			c.accept(int(useBoth))
			if c.unresolved() {
				t.Fatal("still conflicted")
			}
			if !a.leaveMerge() {
				t.Fatal(c.problem)
			}
			a.detachMerge(false)
			a.resumeWorkspaceMerge(w.repo, "")
			waitWorkspaceMerge(t, a)
			c = a.merging()
			if c == nil || c.field.text != "current\nincoming\n" {
				t.Fatal("draft not resumed", a.notice, c)
			}
			// Failed saves leave the result editable without replacing another writer's work.
			path := filepath.Join(dir, "a")
			original, e := os.ReadFile(path)
			must(t, e)
			must(t, os.WriteFile(path, []byte("external edit\n"), 0600))
			a.finishMergeEdit(c, 4)
			waitWorkspaceMerge(t, a)
			if a.merging() != c || c.problem == "" || c.field.text != "current\nincoming\n" {
				t.Fatal("lost the edited result after a failed save", a.notice)
			}
			must(t, os.WriteFile(path, original, 0600))
			a.finishMergeEdit(c, 4)
			waitWorkspaceMerge(t, a)
			c = a.merging()
			if c == nil || a.syncUI.conflicts.left() != 1 {
				t.Fatal("save incorrectly resolved", a.notice)
			}
			b, e := os.ReadFile(filepath.Join(dir, "a"))
			must(t, e)
			if string(b) != "current\nincoming\n" {
				t.Fatal("wrong content", string(b))
			}
			a.finishMergeEdit(c, 5)
			waitWorkspaceMerge(t, a)
			selectMergeRow(t, a, "Continue Merge…")
			if a.picker == nil || a.picker.submit == nil {
				t.Fatal("missing merge message")
			}
			a.picker.field.set("reviewed merge")
			a.finishCommands(true)
			waitWorkspaceMerge(t, a)
			subject, e := gitRun(t.Context(), dir, "", "log", "-1", "--format=%s")
			must(t, e)
			if subject != "reviewed merge" || a.syncUI.workspaceMerge != nil || a.hasMergeTabs() {
				t.Fatal("did not finish", subject, a.notice)
			}
			if !otherTab.dirty() || contents(otherTab.doc.root) != "unrelated base\n" || snapshotFor(t, other).Branch != "test/main" {
				t.Fatal("touched another repository")
			}
		})
	}
}

func TestWorkspaceMergeAbort(t *testing.T) {
	dir, run := syncFixture(t)
	run("switch", "-qc", "topic")
	must(t, os.WriteFile(filepath.Join(dir, "a"), []byte("topic\n"), 0600))
	run("commit", "-qam", "topic")
	tip := snapshotFor(t, dir).Head
	run("switch", "-q", "test/main")
	before := snapshotFor(t, dir)
	a := historyApp(t, t.TempDir())
	prepareStatusPainter(a)
	a.strong = a.small
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: dir}}}))
	repo, ok := a.repoFor(a.activeFolder())
	if !ok {
		t.Fatal("repository unavailable")
	}
	must(t, repo.branchSnapshot(t.Context()))
	a.planWorkspaceMerge(repo, "refs/heads/topic", tip, "topic", false)
	waitWorkspaceMerge(t, a)
	selectMergeRow(t, a, "Review before committing merge")
	selectMergeRow(t, a, "Preview Incoming Changes")
	o := a.overview()
	if o == nil || o.reviewMerge == nil || o.added != 1 || o.removed != 1 {
		t.Fatal("no incoming preview", a.notice)
	}
	a.h = 700
	a.w = a.Width + 740
	for _, width := range []int{120, 740} {
		a.w = a.Width + width
		b := a.overviewMergeButton(o)
		if b.w <= 0 || b.x <= a.Width || b.x+b.w > a.revisionClose().x {
			t.Fatal("misplaced merge action", width, b)
		}
	}
	b := a.overviewMergeButton(o)
	a.overviewMouse(event{kind: evDown, x: b.x + b.w/2, y: b.y + b.h/2, button: 1})
	waitWorkspaceMerge(t, a)
	selectMergeRow(t, a, "Merge and review before committing")
	if a.syncUI.workspaceMerge == nil || a.syncUI.conflicts.left() != 0 {
		t.Fatal("no review", a.notice)
	}
	selectMergeRow(t, a, "Abort Merge…")
	selectMergeRow(t, a, "Discard merge results and abort")
	if s := snapshotFor(t, dir); s.Head != before.Head || s.Operation != "" {
		t.Fatal("not aborted", s.Operation, a.notice)
	}
	a.open(filepath.Join(repo.key, "a"))
	a.typed("draft")
	a.submitMerge(repo, mergeJob{request: remotehost.GitRequest{Operation: "Merge", Tip: tip, Message: "not allowed"}})
	waitWorkspaceMerge(t, a)
	if snapshotFor(t, dir).Head != before.Head || !a.current().dirty() {
		t.Fatal("overwrote a draft")
	}
}

func TestWorkspaceMergeDivergentPull(t *testing.T) {
	dir, run := syncFixture(t)
	run("switch", "-qc", "peer")
	must(t, os.WriteFile(filepath.Join(dir, "peer"), []byte("upstream\n"), 0600))
	run("add", "peer")
	run("commit", "-qm", "peer")
	tip := snapshotFor(t, dir).Head
	run("push", "-q", "origin", "HEAD:refs/heads/test/main")
	run("switch", "-q", "test/main")
	run("commit", "-qm", "local", "--allow-empty")
	before := snapshotFor(t, dir)
	status, err := remotehost.Git(dir, remotehost.GitRequest{})
	must(t, err)
	g, err := remotehost.Git(dir, remotehost.GitRequest{Operation: "Pull", Expected: status.Revision})
	if err == nil || !g.Diverged || string(g.Data) != tip || snapshotFor(t, dir).Head != before.Head {
		t.Fatal("helper failed to stop for review", err, string(g.Data))
	}

	a := historyApp(t, t.TempDir())
	prepareStatusPainter(a)
	a.strong = a.small
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: dir}}}))
	repo, ok := a.repoFor(a.activeFolder())
	if !ok {
		t.Fatal("repository unavailable")
	}
	repo.snapshot = before
	repo.status = readGitStatus(t.Context(), dir, gitStatus{})
	a.runRepositories([]repositoryAction{{repo: repo, op: "Pull"}})
	waitWorkspaceMerge(t, a)
	selectMergeRow(t, a, "Review Merge · "+repo.label())
	if s := snapshotFor(t, dir); s.Head != before.Head || s.Operation != "" {
		t.Fatal("merged before confirmation")
	}
	selectMergeRow(t, a, "Merge")
	parents, err := gitRun(t.Context(), dir, "", "log", "-1", "--format=%P")
	must(t, err)
	if parents != before.Head+" "+tip {
		t.Fatal("wrong parents", parents, a.notice)
	}
}
