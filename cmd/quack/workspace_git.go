package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

type folderRepo struct {
	owner, mergeHead, mergeMessage string
	server                         *remoteServer
	revision                       string
	key, root, display             string
	snapshot                       syncSnapshot
	fetched                        map[string]time.Time
	status                         gitStatus
}
type repositoryAction struct {
	merge       *mergeJob
	diverged    string
	repo        folderRepo
	op, message string
	override    bool
	branch      remotehost.GitRequest
	complete    func(error)
	stage       *entry
	err         error
	uncertain   bool
}

func (a *app) workspaceChanges() { a.workspaceRepos(a.showWorkspaceChanges) }

func (a *app) workspaceRepos(show func([]folderRepo)) {
	if a.repoJob != nil {
		a.message("Wait for the current Git operation")
		return
	}
	if a.restricted() {
		a.message(restrictedNotice)
		return
	}
	folders := a.repoSources()
	a.asyncScan(func(ctx context.Context) func() {
		scanRepos(ctx, folders, func(i int, r folderRepo) { folders[i] = r })
		repos := distinctRepos(folders)
		return func() { show(repos) }
	})
}

// Capture helper and folder identities on the UI thread, before starting Git.
func (a *app) repoSources() []folderRepo {
	var folders []folderRepo
	if a.restricted() {
		return nil
	}
	if a.workspace == nil {
		if repo, ok := a.repoFor(nil); ok && repo.server != nil {
			folders = append(folders, repo)
		}
	} else {
		for _, f := range a.workspace.folders {
			if repo, ok := a.repoFor(f); ok {
				folders = append(folders, repo)
			}
		}
	}
	return folders
}

// Limit concurrent Git processes and SSH connections. The panel can show
// local repositories while another machine is still answering.
func scanRepos(ctx context.Context, folders []folderRepo, publish func(int, folderRepo)) {
	var wg sync.WaitGroup
	pool := make(chan struct{}, 3)
	for i, repo := range folders {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case pool <- struct{}{}:
		}
		wg.Go(func() {
			defer func() { <-pool }()
			repo.readStatus(ctx)
			publish(i, repo)
		})
	}
	wg.Wait()
}

func (f *folderRepo) readStatus(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if f.server != nil {
		if f.readRemote(ctx) != nil {
			f.status = gitStatus{}
		}
		return
	}
	if folderRestricted(f.root) {
		return
	}
	s, e := syncRead(ctx, f.root, syncSnapshot{})
	if e != nil {
		return
	}
	f.snapshot = s
	f.fetched = readFetchTimes(s)
	f.status = readGitStatus(ctx, f.root, gitStatus{})
}

func (f *folderRepo) repoID() string {
	if f.server != nil {
		return f.root
	}
	return f.snapshot.Root
}

func distinctRepos(folders []folderRepo) []folderRepo {
	seen := map[string]bool{}
	var repos []folderRepo
	for _, f := range folders {
		id := f.repoID()
		if f.status.branch == "" || seen[id] {
			continue
		}
		seen[id] = true
		repos = append(repos, f)
	}
	return repos
}

func (a *app) showWorkspaceChanges(repos []folderRepo) {
	if len(repos) == 0 {
		a.message("No available Git repositories")
		return
	}
	var items []menuAction
	for _, op := range []string{"Commit", "Fetch", "Pull", "Push"} {
		items = append(items, choice(iconBranch, op+"…", func() {
			var actions []repositoryAction
			for _, repo := range repos {
				if repo.snapshot.Operation != "" {
					continue
				}
				if op == "Commit" && len(repo.status.staged) == 0 {
					continue
				}
				actions = append(actions, repositoryAction{repo: repo, op: op})
			}
			if len(actions) == 0 {
				if op == "Commit" {
					a.message("Stage changes before committing")
				} else {
					a.message("Finish pending operations first")
				}
				return
			}
			if op == "Commit" {
				a.askText("Shared commit message", "", func(message string) {
					if strings.TrimSpace(message) == "" {
						a.message("Enter a commit message")
						return
					}
					for i := range actions {
						actions[i].message = message
					}
					a.reviewRepositories(actions, nil)
				})
			} else {
				a.reviewRepositories(actions, nil)
			}
		}).more())
	}
	for _, repo := range repos {
		label := repo.label() + " · " + repo.status.branch
		rows := []menuAction{choice(iconBranch, "View Git Graph", func() {
			a.showRepoGraph(workspaceGraph{repo: repo, repos: repos})
		})}
		for _, name := range sortedPaths(repo.status.paths) {
			m := repo.status.paths[name]
			if m.kind <= gitIgnored {
				continue
			}
			rows = append(rows, choice(iconFile, name, func() { a.workspaceGitFile(repo, name, m) }).noted(m.label()))
		}
		if repo.snapshot.Operation == "" {
			rows = append(rows, a.workspaceBranchMenu(repo))
		}
		if repo.snapshot.Operation == "" || repo.snapshot.Operation == "Merge" {
			rows = append(rows, a.mergeRepoAction(repo))
		}
		if len(rows) == 3 && repo.snapshot.Operation == "" {
			rows = append(rows, choice(iconCheck, "Clean", nil))
		}
		items = append(items, section(label, rows...)...)
	}
	a.syncMenu(choice(iconBranch, "Workspace Git Changes", nil), items...)
}
func (a *app) workspaceGitFile(repo folderRepo, name string, m gitMark) {
	path := filepath.Join(repo.key, name)
	if m.kind == gitConflict && repo.snapshot.Operation == "Merge" {
		a.resumeWorkspaceMerge(repo, path)
		return
	}
	a.syncMenu(choice(iconFile, path, nil), a.workspaceFileActions(repo, name, m)...)
}

func (a *app) workspaceFileActions(repo folderRepo, name string, m gitMark) []menuAction {
	path := filepath.Join(repo.key, name)
	if m.kind == gitConflict && repo.snapshot.Operation == "Merge" {
		return []menuAction{choice(iconMerge, "Resume Merge…", func() { a.resumeWorkspaceMerge(repo, path) })}
	}
	var choices []menuAction
	if repo.status.workingFile(entry{name: name}) != "" {
		choices = append(choices, choice(iconFile, "Open File", func() { a.open(path) }))
	}
	if m.unstaged && m.kind != gitConflict && repo.snapshot.Operation == "" {
		if m.work != gitUntracked {
			choices = append(choices, choice(iconFile, "View Unstaged Changes", func() { a.showWorkspacePatch(repo, "WorkingPatch", repo.status.prefix+name) }))
		}
		choices = append(choices, choice(iconBranch, "Stage Saved File", func() { a.runRepositories([]repositoryAction{{repo: repo, op: "Stage", stage: &entry{name: name}}}) }))
	}
	if m.staged {
		choices = append(choices, choice(iconFile, "View Staged Changes", func() { a.showWorkspacePatch(repo, "StagedPatch", repo.status.prefix+name) }))
		if repo.snapshot.Operation == "" {
			choices = append(choices, choice(iconBranch, "Unstage File", func() {
				a.runRepositories([]repositoryAction{{repo: repo, op: "Unstage", stage: &entry{name: repo.status.prefix + name, staged: true}}})
			}))
		}
	}
	return choices
}
func (a *app) reviewRepositories(actions []repositoryAction, skip map[int]bool) {
	if skip == nil {
		skip = map[int]bool{}
	}
	op := actions[0].op
	var rows []menuAction
	var selected []repositoryAction
	if op == "Commit" {
		shared := ""
		for _, v := range actions {
			if !v.override {
				shared = v.message
				break
			}
		}
		rows = append(rows, choice(iconRename, "Edit shared message", func() {
			a.askText("Shared commit message", shared, func(msg string) {
				if strings.TrimSpace(msg) != "" {
					for i := range actions {
						if !actions[i].override {
							actions[i].message = msg
						}
					}
				}
				a.reviewRepositories(actions, skip)
			})
		}))
	}
	for i, v := range actions {
		if !skip[i] {
			selected = append(selected, v)
		}
		s := v.repo.snapshot
		label := v.repo.label() + " · " + s.Branch
		note := s.Pull.name()
		switch op {
		case "Push":
			note = s.Push.name()
		case "Fetch":
			note = strings.Join(s.Remotes, ", ")
		case "Commit":
			note = fmt.Sprintf("%d staged · %s", len(v.repo.status.staged), v.message)
		}
		rows = append(rows, checkChoice(!skip[i], label, func() { skip[i] = !skip[i]; a.reviewRepositories(actions, skip) }).noted(note))
		if op == "Commit" && !skip[i] {
			rows = append(rows, choice(iconRename, "Edit message · "+v.repo.label(), func() {
				a.askText("Commit in "+v.repo.label(), v.message, func(msg string) {
					if strings.TrimSpace(msg) != "" {
						actions[i].message = msg
						actions[i].override = true
					}
					a.reviewRepositories(actions, skip)
				})
			}))
			for _, path := range sortedPaths(v.repo.status.staged) {
				rows = append(rows, choice(iconFile, path, nil))
			}
		}
	}
	if len(selected) > 0 {
		rows = append(rows, choice(iconCheck, op+" selected repositories", func() { a.runRepositories(selected) }))
	}
	a.syncMenu(choice(iconBranch, "Review "+op, nil), rows...)
}

func (v *repositoryAction) run(ctx context.Context) error {
	repo := v.repo
	if v.merge != nil {
		return v.merge.run(ctx, repo)
	}
	if v.op == "Switch" || v.op == "Checkout" {
		q := v.branch
		q.Operation, q.Expected = v.op, repo.revision
		_, err := repo.gitRequest(ctx, q)
		// Fetch may already have advanced the branch if the connection
		// failed. Any further attempt must start from a fresh review.
		v.uncertain = err != nil
		return err
	}
	if repo.server != nil {
		q := remotehost.GitRequest{Operation: v.op, Message: v.message, Expected: repo.revision}
		if v.stage != nil {
			q.Name = filepath.ToSlash(v.stage.name)
		}
		result, err := repo.server.request(ctx, remotehost.Request{Op: "git", Git: q})
		if v.op == "Pull" && result.Git.Diverged {
			v.diverged = string(result.Git.Data)
		}
		v.uncertain = result.Git.Uncertain || err != nil && result.Error == ""
		if v.uncertain && v.op == "Push" && ctx.Err() == nil {
			if e := repo.checkRemotePush(ctx); e == nil {
				v.uncertain = false
				return nil
			}
			return fmt.Errorf("Push unconfirmed · check the destination before retrying: %w", err)
		}
		return err
	}
	s := repo.snapshot
	if ctx.Err() != nil {
		return ctx.Err()
	}
	canonical, err := toolpath.Canonical(repo.root)
	if err != nil || canonical != repo.root {
		return errors.New("Folder changed")
	}
	project := ""
	if v.op == "Pull" {
		project = repo.root
	}
	return withRepo(ctx, s, project, func() error {
		now, err := syncRead(ctx, repo.root, s)
		if err != nil {
			return err
		}
		if s.Root != now.Root || now.Head != s.Head || now.Branch != s.Branch || now.URLs != s.URLs || now.Common != s.Common {
			return errCheckoutMoved
		}
		if now.Operation != "" {
			return errors.New("Finish the pending Git operation first")
		}
		switch v.op {
		case "Stage", "Unstage":
			return (stageRequest{status: repo.status, item: *v.stage}).run(ctx, repo.root)
		case "Commit":
			e := commitStaged(ctx, repo.root, repo.status, v.message, false)
			if e != nil {
				head, check := gitRun(ctx, s.Root, "", "rev-parse", "HEAD")
				if check != nil || head != s.Head {
					v.uncertain = true
				}
			}
			return e
		case "Fetch":
			if len(s.Remotes) == 0 {
				return errors.New("No remotes")
			}
			for _, r := range s.Remotes {
				if _, e := transfer(ctx, s, r, nil, "fetch", "--no-recurse-submodules", "--", r); e != nil {
					return e
				}
			}
			return nil
		case "Pull":
			if now.Pull.Remote != s.Pull.Remote || now.Pull.Branch != s.Pull.Branch || s.Pull.Remote == "" {
				return errors.New("Review the upstream branch")
			}
			if _, err = transfer(ctx, s, s.Pull.Remote, nil, "fetch", "--no-recurse-submodules", "--", s.Pull.Remote); err != nil {
				return err
			}
			current, err := syncRead(ctx, s.Root, s)
			if err != nil {
				return err
			}
			if current.Branch != s.Branch || current.Head != s.Head || current.Pull.Remote != s.Pull.Remote || current.Pull.Branch != s.Pull.Branch || current.Pull.ID == "" {
				return errCheckoutMoved
			}
			if current.Pull.ID == s.Head {
				return nil
			}
			if _, e := gitRun(ctx, s.Root, "", "merge-base", "--is-ancestor", s.Head, current.Pull.ID); e != nil {
				if _, e = gitRun(ctx, s.Root, "", "merge-base", "--is-ancestor", current.Pull.ID, s.Head); e == nil {
					return nil
				}
				v.diverged = current.Pull.ID
				return errors.New("Branches diverged · review a merge")
			}
			p, e := planPull(ctx, current, nil)
			if e != nil {
				return e
			}
			if len(p.blocked) > 0 || len(p.tracked) > 0 || p.ignored != nil {
				return errors.New("Review local changes before pulling")
			}
			_, e = gitRun(ctx, s.Root, "", "merge", "--ff-only", "--no-edit", current.Pull.ID)
			if e != nil {
				head, check := gitRun(ctx, s.Root, "", "rev-parse", "HEAD")
				v.uncertain = check != nil || head != s.Head
			}
			return e
		case "Push":
			if s.Push != now.Push || s.Push.ID == "" {
				return errors.New("Review the remote tracking branch first")
			}
			if receipt, e := readReceipt(s); e != nil || receipt != nil {
				v.uncertain = true
				return errors.New("Check the previous push first")
			}
			p := pushReview{snapshot: s, target: s.Push}
			if e := p.prepare(ctx); e != nil {
				return e
			}
			if e := p.send(ctx, nil); e != nil {
				receipt, check := readReceipt(s)
				if check != nil {
					v.uncertain = true
					return e
				}
				if receipt != nil {
					result, verify := receipt.verify(ctx, s, nil)
					if verify != nil {
						v.uncertain = true
						return fmt.Errorf("Verify the remote before retrying: %w", verify)
					}
					if strings.HasPrefix(result, "Server matches the requested update") {
						return nil
					}
					v.uncertain = !strings.HasPrefix(result, "Server still has the previous state")
				}
				return e
			}
			return nil
		}
		return errors.New("Unknown Git operation")
	})
}

func runRepoJobs(ctx context.Context, actions []repositoryAction) {
	var wg sync.WaitGroup
	pool := make(chan struct{}, 3)
	for i := range actions {
		if actions[i].err != nil {
			continue
		}
		pool <- struct{}{}
		wg.Go(func() { defer func() { <-pool }(); actions[i].err = actions[i].run(ctx) })
	}
	wg.Wait()
}
func (a *app) runRepositories(actions []repositoryAction) {
	if a.repoJob != nil || a.syncUI.busy != nil || a.saving != nil || a.gitJob != nil || a.blockRestricted() {
		return
	}
	for i, v := range actions {
		if !a.repoAvailable(v.repo) {
			actions[i].err = errors.New("Folder unavailable or restricted")
			continue
		}
		if v.merge != nil || v.op == "Pull" || v.op == "Switch" || v.op == "Checkout" {
			for _, t := range a.Tabs {
				if !t.Untitled && t.dirty() && (v.repo.key == "" || withinEntry(t.Name, v.repo.key)) {
					actions[i].err = errors.New("Save drafts in this folder first")
					break
				}
			}
		}
	}
	done := make(chan []repositoryAction, 1)
	a.repoJob = done
	ctx, cancel := context.WithCancel(context.Background())
	a.repoCancel = cancel
	a.message(actions[0].op + " in progress…")
	go func() { defer cancel(); runRepoJobs(ctx, actions); done <- actions; postWake() }()
}
func (a *app) pollRepoJob() {
	select {
	case list := <-a.repoJob:
		a.repoJob = nil
		a.repoCancel = nil
		a.git.requested = true
		if a.remote != nil {
			a.refreshRemote()
		} else {
			a.checkDisk()
			a.rebuild()
		}
		if len(list) == 1 && list[0].op == "Switch" {
			v := list[0]
			if v.err != nil {
				a.notify(iconWarning, v.err.Error())
			} else {
				a.notify(iconCheck, "Switched to "+firstText(v.branch.Name, shortRef(v.branch.Ref)))
			}
			return
		}
		if len(list) == 1 && list[0].merge != nil {
			a.finishWorkspaceMerge(list[0])
			return
		}
		var rows []menuAction
		var retry []repositoryAction
		for _, v := range list {
			if v.complete != nil {
				v.complete(v.err)
			}
			label := v.repo.label() + " · " + v.op
			if v.err == nil {
				rows = append(rows, choice(iconCheck, label, nil).noted("Done"))
				continue
			}
			rows = append(rows, choice(iconWarning, label, nil).noted(v.err.Error()))
			if validMergeID(v.diverged) {
				rows = append(rows, choice(iconMerge, "Review Merge · "+v.repo.label(), func() { a.planWorkspaceMerge(v.repo, "", v.diverged, v.repo.snapshot.Pull.name(), true) }))
			} else if !v.uncertain && v.complete == nil {
				v.err = nil
				retry = append(retry, v)
			}
		}
		if len(retry) > 0 {
			rows = append(rows, choice(iconBranch, "Retry Failed", func() { a.runRepositories(retry) }))
		}
		a.syncMenu(choice(iconBranch, "Workspace Git Results", nil), rows...)
	default:
	}
}

func (f folderRepo) label() string {
	if f.key == "" && f.server != nil {
		return f.server.project.title
	}
	return firstText(f.display, f.key)
}
func (f folderRepo) checkRemotePush(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err := f.server.request(ctx, remotehost.Request{Op: "git", Git: remotehost.GitRequest{Operation: "CheckPush", Expected: f.revision, Name: f.status.head}})
	return err
}
func (f *folderRepo) readRemote(ctx context.Context) error {
	reply, err := f.server.request(ctx, remotehost.Request{Op: "git", Git: remotehost.GitRequest{IncludeIgnored: true}})
	if err != nil {
		return err
	}
	if err := f.setGitSnapshot(reply.Git); err != nil {
		return err
	}
	for raw := range bytes.SplitSeq(reply.Git.Ignored, []byte{0}) {
		name := filepath.FromSlash(string(bytes.TrimSuffix(raw, []byte{'/'})))
		if recoveryPath(name) {
			f.status.add(name, gitMark{kind: gitIgnored})
		}
	}
	return nil
}
func (f *folderRepo) setGitSnapshot(g remotehost.GitReply) error {
	f.revision = g.Revision
	f.mergeHead, f.mergeMessage = g.MergeHead, g.MergeMessage
	if f.mergeHead != "" && !validMergeID(f.mergeHead) {
		return errors.New("Invalid merge head")
	}
	f.status = parseGitStatus(string(g.Status), "")
	for path := range f.status.paths {
		if !recoveryPath(path) {
			return errors.New("Invalid repository path")
		}
	}
	if f.status.branch == "" {
		return errors.New("No Git status")
	}
	target := syncTarget{Remote: g.Remote, Branch: g.Branch}
	f.snapshot = syncSnapshot{Root: f.root, Branch: f.status.branch, Head: f.status.head, Pull: target, Push: target}
	if g.MergeHead != "" {
		f.snapshot.Operation = "Merge"
	}
	if g.Remote != "" {
		f.snapshot.Remotes = []string{g.Remote}
	}
	return nil
}
