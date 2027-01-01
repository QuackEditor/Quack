package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

// A review belongs to one folder. Neither the active editor nor the
// graph's automatic repository selection may retarget a later click.
type workspaceMerge struct {
	repo     folderRepo
	incoming string
}

type mergeJob struct {
	editor   *mergeEditor
	request  remotehost.GitRequest
	next     folderRepo
	incoming string
	name     string
}

func (a *app) workspaceGitEnabled() bool {
	return a.session != nil && (a.workspace != nil || a.remote != nil && a.remote.server != nil)
}

func (a *app) pickWorkspaceMerge(resume bool) {
	if w := a.syncUI.workspaceMerge; resume && w != nil {
		a.resumeWorkspaceMerge(w.repo, "")
		return
	}
	a.workspaceRepos(func(repos []folderRepo) {
		var rows []menuAction
		for _, r := range repos {
			if resume && r.snapshot.Operation != "Merge" {
				continue
			}
			item := a.mergeRepoAction(r)
			item.label = r.label() + " · " + r.status.branch
			if r.snapshot.Operation == "Merge" {
				item = item.noted("Resume Merge")
			}
			rows = append(rows, item)
		}
		switch len(rows) {
		case 0:
			a.message("No available repositories for this operation")
		case 1:
			rows[0].run()
		default:
			a.syncMenu(choice(iconMerge, "Choose Repository", nil), rows...)
		}
	})
}
func (a *app) mergeRepoAction(r folderRepo) menuAction {
	if r.snapshot.Operation == "Merge" {
		return choice(iconMerge, "Resume Merge…", func() { a.resumeWorkspaceMerge(r, "") })
	}
	return choice(iconMerge, "Merge Branch…", func() { a.pickMergeSource(r) })
}

// Read status again when opening a review. All mutations require the exact
// reviewed revision, including the branch, index and MERGE_HEAD.
func (a *app) mergeRead(repo folderRepo, q remotehost.GitRequest, refresh bool, show func(folderRepo, remotehost.GitReply)) {
	if !a.repoAvailable(repo) || a.repoJob != nil {
		a.message("Repository is busy or unavailable")
		return
	}
	a.asyncScan(func(ctx context.Context) func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var out remotehost.GitReply
		var err error
		if refresh {
			err = repo.branchSnapshot(ctx)
		}
		if err == nil && q.Operation != "" {
			q.Expected = repo.revision
			out, err = repo.gitRequest(ctx, q)
		}
		return func() {
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
			if !a.repoAvailable(repo) || a.repoJob != nil {
				return
			}
			show(repo, out)
		}
	})
}

func (a *app) pickMergeSource(repo folderRepo) {
	a.mergeRead(repo, remotehost.GitRequest{Operation: "MergeRefs"}, true, func(r folderRepo, out remotehost.GitReply) {
		if r.mergeHead != "" {
			a.presentMerge(r, "", "")
			return
		}
		var rows []menuAction
		for line := range strings.SplitSeq(string(out.Data), "\n") {
			f := strings.Split(line, "\x00")
			if len(f) != 4 || f[2] != "" || f[1] == "refs/heads/"+r.status.branch {
				continue
			}
			tip, ref := f[0], f[1]
			if f[3] != "" {
				tip = f[3]
			}
			if !validMergeID(tip) {
				continue
			}
			name, kind := "", ""
			for _, k := range []string{"heads", "remotes", "tags"} {
				if v, ok := strings.CutPrefix(ref, "refs/"+k+"/"); ok {
					name = v
					kind = map[string]string{"heads": "Local", "remotes": "Remote", "tags": "Tag"}[k]
					break
				}
			}
			if name == "" {
				continue
			}
			rows = append(rows, choice(iconBranch, name, func() { a.planWorkspaceMerge(r, ref, tip, name, false) }).noted(kind+" · "+tip[:7]))
		}
		if len(rows) == 0 {
			a.message("No other branches or tags to merge")
			return
		}
		a.syncMenu(choice(iconMerge, r.label()+" · Merge into "+r.status.branch, nil), rows...)
	})
}

func validMergeID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	return strings.Trim(id, "0123456789abcdef") == ""
}

func (a *app) planWorkspaceMerge(repo folderRepo, ref, tip, label string, refresh bool) {
	if !validMergeID(tip) {
		a.message("Invalid merge source")
		return
	}
	q := remotehost.GitRequest{Operation: "MergePlan", Tip: tip, Ref: ref}
	a.mergeRead(repo, q, refresh, func(r folderRepo, result remotehost.GitReply) {
		if refresh && (repo.status.head != r.status.head || repo.status.branch != r.status.branch) {
			a.message("Branch changed · review again")
			return
		}
		if !validMergeID(r.status.head) {
			a.message("Missing branch tip")
			return
		}
		if result.Plan == nil {
			a.message("The helper cannot review merges")
			return
		}
		if result.Plan.AlreadyMerged {
			a.message(label + " is already merged into " + r.status.branch)
			return
		}
		q.Message = "Merge " + label + " into " + r.status.branch
		a.reviewWorkspaceMerge(r, label, q, *result.Plan)
	})
}

func (a *app) reviewWorkspaceMerge(repo folderRepo, label string, q remotehost.GitRequest, plan remotehost.MergePlan) {
	title := choice(iconMerge, repo.label()+" · Merge into "+repo.status.branch, nil)
	run := func() {
		q.Operation = "Merge"
		a.submitMerge(repo, mergeJob{request: q, incoming: label})
	}
	action := "Merge"
	if plan.FastForward && q.Mode == "" {
		action = "Fast-forward"
	}
	if q.Mode == "review" {
		action = "Merge and review before committing"
	}
	if q.Mode == "commit" {
		action = "Create merge commit"
	}
	rows := []menuAction{cancelChoice(), choice(iconMerge, action, run),
		choice(iconFile, "Preview Incoming Changes", func() {
			// A kept preview can outlive its branch, helper or workspace. Recheck
			// the original plan before restoring the user's choices.
			a.showReviewPatch(repo, "MergePatch", q.Tip, func(a *app) {
				a.mergeRead(repo, q, false, func(r folderRepo, result remotehost.GitReply) {
					if result.Plan == nil || *result.Plan != plan {
						a.message("Merge changed · review again")
						return
					}
					a.reviewWorkspaceMerge(r, label, q, plan)
				})
			})
		}),
		choice(iconBranch, label+" · "+q.Tip[:7]+" → "+repo.status.branch+" · "+repo.status.head[:7], nil)}
	if counts := strings.Fields(plan.Counts); len(counts) == 2 {
		rows = append(rows, choice(iconBranch, counts[0]+" local · "+counts[1]+" incoming", nil))
	}
	mode := func(value, text string) menuAction {
		return checkChoice(q.Mode == value, text, func() {
			if q.Mode == value {
				q.Mode = ""
			} else {
				q.Mode = value
			}
			a.reviewWorkspaceMerge(repo, label, q, plan)
		})
	}
	if plan.FastForward {
		rows = append(rows, mode("commit", "Create a merge commit even when fast-forward is possible"))
	}
	rows = append(rows, mode("review", "Review before committing merge"))
	if !plan.FastForward || q.Mode != "" {
		rows = append(rows, choice(iconRename, "Edit Merge Message…", func() {
			a.syncInput(title, "Merge message", q.Message, func(s string) {
				if strings.TrimSpace(s) != "" {
					q.Message = s
				}
				a.reviewWorkspaceMerge(repo, label, q, plan)
			})
		}).noted(q.Message))
	}
	a.syncMenu(title, rows...)
}

func (a *app) submitMerge(repo folderRepo, job mergeJob) {
	if a.gitBusy() || !a.repoAvailable(repo) {
		a.message("Wait for the current operation to finish")
		return
	}
	job.request.Expected = repo.revision
	a.runRepositories([]repositoryAction{{repo: repo, op: job.request.Operation, merge: &job}})
	if a.repoJob != nil {
		a.syncUI.mergeWriting = repo.root
	}
}

func (j *mergeJob) run(ctx context.Context, r folderRepo) error {
	perform := func() error {
		_, e := r.gitRequest(ctx, j.request)
		return e
	}
	if r.server == nil {
		s, err := syncRead(ctx, r.root, syncSnapshot{})
		if err != nil {
			return err
		}
		if s.Root != r.root {
			return errors.New("Open the top-level Git folder")
		}
		if err = withRepo(ctx, s, r.owner, func() error {
			if rec, e := loadSyncRecord(r.root); e != nil {
				return e
			} else if rec != nil {
				return errors.New("Finish the saved operation in its original project")
			}
			return perform()
		}); err != nil {
			return err
		}
	} else if err := perform(); err != nil {
		return err
	}
	j.next = r
	if err := j.next.branchSnapshot(ctx); err != nil {
		return fmt.Errorf("Git completed · refresh the repository before continuing: %w", err)
	}
	return nil
}

func (a *app) finishWorkspaceMerge(v repositoryAction) {
	a.syncUI.mergeWriting = ""
	j := v.merge
	active := a.current().merges() && a.current().diff.path == j.name && a.syncUI.editor == nil
	if v.err != nil {
		if c := j.editor; active && c != nil && c.workspace == a.syncUI.workspaceMerge {
			// A rejected deletion must not turn a later edit into a deletion.
			if d := c.record.Conflict; d.Result.Mode == "" {
				d.Result = d.Before
				d.Result.Data = []byte(c.field.text)
			}
			c.problem = v.err.Error()
			a.openMerge(c)
		}
		a.notify(iconWarning, v.repo.label()+" · "+v.err.Error())
		return
	}
	r := j.next
	if !a.repoAvailable(r) {
		return
	}
	if r.mergeHead == "" {
		if w := a.syncUI.workspaceMerge; w != nil && w.repo.root == r.root {
			a.detachMerge(true)
		}
		if j.request.Operation == "AbortMerge" {
			a.message("Merge aborted · " + r.label())
		} else {
			a.message("Merged into " + r.status.branch + " · " + r.label())
		}
		if h := a.history; h != nil && h.workspaceGraph != nil && h.workspaceGraph.repo.root == r.root {
			g := *h.workspaceGraph
			g.repo = r
			for i := range g.repos {
				if g.repos[i].root == r.root {
					g.repos[i] = r
				}
			}
			a.showRepoGraph(g)
		}
		return
	}
	if j.request.Operation == "ResolveConflict" || j.request.Operation == "SaveConflict" {
		if w := a.syncUI.workspaceMerge; w != nil && w.repo.root == r.root && w.repo.mergeHead == r.mergeHead {
			w.repo = r
			a.syncUI.snap = r.snapshot
			if j.request.Operation == "ResolveConflict" {
				w.clearDraft(a, j.name)
				a.nextConflictFile(j.name)
				if a.syncUI.conflicts.left() == 0 {
					a.mergeProgress(w)
				}
			} else {
				w.clearDraft(a, j.name)
				if active {
					a.openConflictFile(j.name)
				}
			}
			return
		}
	}
	a.presentMerge(r, j.incoming, "")
}

func (a *app) resumeWorkspaceMerge(repo folderRepo, name string) {
	if !a.leaveMerge() {
		return
	}
	a.mergeRead(repo, remotehost.GitRequest{}, true, func(r folderRepo, _ remotehost.GitReply) {
		if r.mergeHead == "" {
			if w := a.syncUI.workspaceMerge; w != nil && w.repo.root == r.root {
				a.detachMerge(true)
			}
			a.message("No merge in progress · " + r.label())
			return
		}
		a.presentMerge(r, "", name)
	})
}
func (a *app) detachMerge(clear bool) {
	u := &a.syncUI
	if clear && u.workspaceMerge != nil {
		u.workspaceMerge.clearDrafts(a)
	}
	a.closeMerge()
	u.workspaceMerge = nil
	u.conflicts = conflictSection{}
	u.snap = syncSnapshot{}
	u.fields = nil
	u.keep, u.resolved = "", nil
	a.pruneMergeTabs()
	a.paint = true
}
func (a *app) presentMerge(r folderRepo, incoming, name string) {
	if !a.leaveMerge() {
		return
	}
	u := &a.syncUI
	if w := u.workspaceMerge; w != nil {
		if w.repo.root != r.root || w.repo.mergeHead != r.mergeHead || w.repo.status.head != r.status.head {
			a.detachMerge(false)
		} else if incoming == "" {
			incoming = w.incoming
		}
	}
	if incoming == "" {
		incoming = r.mergeHead[:7]
	}
	w := &workspaceMerge{repo: r, incoming: incoming}
	u.workspaceMerge = w
	u.snap = r.snapshot
	var files []conflictFile
	// conflictSection.update merges lists in bytewise path order.
	for _, path := range slices.Sorted(maps.Keys(r.status.paths)) {
		if r.status.paths[path].kind == gitConflict {
			files = append(files, conflictFile{name: filepath.Join(r.key, path)})
		}
	}
	u.conflicts.update(r.snapshot, files)
	a.pruneMergeTabs()
	a.clearSearch()
	a.closeHistory()
	a.LeftSidebarHidden = false
	a.paint = true
	if len(files) == 0 {
		a.mergeProgress(w)
		return
	}
	if name == "" {
		name = files[0].name
	}
	a.openConflictFile(name)
}

func (a *app) mergeProgress(w *workspaceMerge) {
	r := w.repo
	title := choice(iconMerge, r.label()+" · Merge into "+r.status.branch, nil)
	var rows []menuAction
	if a.syncUI.conflicts.left() == 0 {
		rows = append(rows, choice(iconCheck, "Continue Merge…", func() { a.reviewMergeEnd(w, false) }))
	}
	rows = append(rows, choice(iconBranch, "Refresh Merge", func() { a.resumeWorkspaceMerge(r, "") }))
	for _, f := range a.syncUI.conflicts.files {
		if !f.resolved {
			rows = append(rows, choice(iconFile, f.name, func() { a.openConflictFile(f.name) }))
		}
	}
	for _, path := range sortedPaths(r.status.staged) {
		rows = append(rows, choice(iconFile, path, func() { a.showWorkspacePatch(r, "StagedPatch", path) }).noted("Staged"))
	}
	rows = append(rows, choice(iconClose, "Abort Merge…", func() { a.reviewMergeEnd(w, true) }).risky())
	a.syncMenu(title, rows...)
}

func (a *app) reviewMergeEnd(w *workspaceMerge, abort bool) {
	if w != a.syncUI.workspaceMerge || !a.leaveMerge() {
		return
	}
	r := w.repo
	q := remotehost.GitRequest{Tip: r.mergeHead}
	if abort {
		q.Operation = "ReviewAbort"
		a.mergeRead(r, q, false, func(r folderRepo, g remotehost.GitReply) {
			q.Operation, q.ConflictRevision = "AbortMerge", g.AbortRevision
			a.askMenu(choice(iconWarning, "Abort merge in "+r.label()+"?", nil), cancelChoice(), choice(iconClose, "Discard merge results and abort", func() {
				a.submitMerge(r, mergeJob{request: q})
			}).risky())
		})
		return
	}
	if a.syncUI.conflicts.left() > 0 {
		a.message("Resolve every conflict before continuing")
		return
	}
	msg := firstText(r.mergeMessage, "Merge "+w.incoming+" into "+r.status.branch)
	q.Operation = "ContinueMerge"
	a.syncInput(choice(iconMerge, r.label()+" · Commit merge into "+r.status.branch, nil), "Merge message", msg, func(s string) {
		if strings.TrimSpace(s) == "" {
			a.message("Enter a merge message")
			return
		}
		q.Message = s
		a.submitMerge(r, mergeJob{request: q})
	})
}
