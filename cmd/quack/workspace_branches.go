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
		repo := repo
		if !a.repoAvailable(repo) {
			a.message("Folder unavailable")
			return
		}
		a.showBranchPicker(repo.status, repo.label(), func(ctx context.Context) ([]gitRef, error) {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			head, branch := repo.status.head, repo.status.branch
			if err := repo.branchSnapshot(ctx); err != nil {
				return nil, err
			}
			if repo.status.head != head || repo.status.branch != branch {
				return nil, errCheckoutMoved
			}
			out, err := repo.gitRequest(ctx, remotehost.GitRequest{Operation: "CheckoutRefs"})
			return parseCheckoutRefs(string(out.Data)), err
		}, func(r checkoutRequest) {
			a.switchWorkspaceRef(repo, r.ref, r.id)
		})
	})
}

func (a *app) switchWorkspaceRef(repo folderRepo, ref historyRef, tip string) {
	if !a.repoAvailable(repo) {
		a.message("Folder unavailable")
		return
	}
	q := remotehost.GitRequest{Tip: tip}
	if ref.branch() {
		if ref.name == repo.status.branch {
			return
		}
		q.Name = ref.name
	} else {
		q.Ref = ref.full()
		if ref.track != "" {
			q.Mode = "track"
		}
	}
	a.runRepositories([]repositoryAction{{op: "Switch", repo: repo, branch: q}})
}
