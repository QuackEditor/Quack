package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

// Pin the folder and helper selected on the UI thread across each
// asynchronous review. An offline SSH folder never becomes a local path.
func (a *app) repoFor(f *workspaceFolder) (folderRepo, bool) {
	repo := folderRepo{root: a.root, owner: a.root}
	r := a.remote
	if f != nil {
		if f.restricted || f.ssh != nil && !a.WorkspaceSSH[f.Path] {
			return folderRepo{}, false
		}
		repo.root, repo.key, repo.display = f.Path, f.key, f.shortName()
		r = f.ssh
	}
	if r != nil {
		if r.server == nil {
			return folderRepo{}, false
		}
		repo.server = r.server
		if f != nil {
			repo.display += " · " + strings.TrimPrefix(r.authority(), "ssh://")
		}
	}
	return repo, !a.restricted()
}

func (a *app) repoAvailable(repo folderRepo) bool {
	var f *workspaceFolder
	if a.workspace != nil {
		f = a.workspace.byKey[repo.key]
		if f == nil || !a.canRunIn(f) {
			return false
		}
	}
	active, ok := a.repoFor(f)
	return ok && repo.root == active.root && repo.server == active.server && repo.key == active.key
}

func (repo folderRepo) gitRequest(ctx context.Context, q remotehost.GitRequest) (remotehost.GitReply, error) {
	if repo.server != nil {
		out, err := repo.server.request(ctx, remotehost.Request{Op: "git", Git: q})
		return out.Git, err
	}
	if root, e := toolpath.Canonical(repo.root); e != nil || root != repo.root {
		return remotehost.GitReply{}, errors.New("Folder changed")
	}
	return remotehost.GitContext(ctx, repo.root, q)
}

// The same guarded Git implementation checks the reviewed HEAD, work
// tree, branch and configuration on the machine that owns the folder.
func (repo *folderRepo) branchSnapshot(ctx context.Context) error {
	g, err := repo.gitRequest(ctx, remotehost.GitRequest{})
	if err != nil {
		return err
	}
	return repo.setGitSnapshot(g)
}

func (a *app) workspaceBranchMenu(repo folderRepo) menuAction {
	return choice(iconBranch, "Switch Branch…", func() {
		if !a.repoAvailable(repo) {
			a.message("Folder unavailable")
			return
		}
		a.asyncScan(func(ctx context.Context) func() {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			err := repo.branchSnapshot(ctx)
			var list remotehost.GitReply
			if err == nil {
				list, err = repo.gitRequest(ctx, remotehost.GitRequest{Operation: "Branches"})
			}
			return func() {
				if err != nil {
					a.notify(iconWarning, err.Error())
					return
				}
				var items []menuAction
				for line := range strings.SplitSeq(string(list.Data), "\n") {
					tip, name, ok := strings.Cut(line, "\x00")
					if !ok || name == "" || len(tip) < 7 {
						continue
					}
					if name == repo.status.branch {
						items = append(items, choice(iconCheck, name, nil).noted("Current"))
					} else {
						items = append(items, choice(iconBranch, name, func() {
							a.confirmWorkspaceSwitch(repo, name, tip)
						}).noted(tip[:7]))
					}
				}
				a.syncMenu(choice(iconBranch, repo.label()+" · Switch Branch", nil), items...)
			}
		})
	})
}

func (a *app) confirmWorkspaceSwitch(repo folderRepo, name, tip string) {
	op := repositoryAction{op: "Switch", repo: repo, branch: remotehost.GitRequest{Name: name, Tip: tip}}
	a.askMenu(choice(iconBranch, "Switch branch in "+repo.label()+"?", nil), cancelChoice(),
		choice(iconBranch, repo.status.branch+" → "+name+" · "+shortRef(tip), func() { a.runRepositories([]repositoryAction{op}) }))
}
