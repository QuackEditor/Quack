package main

import (
	"context"
	"errors"
	"path/filepath"
)

// SSH repositories use the remote helper. Pending operations keep their
// workspace recovery controls.
func (r folderRepo) localControls() bool {
	return r.server == nil && r.snapshot.Root != "" && r.snapshot.Operation == ""
}

// A selection can follow the active file while a menu or transfer is open.
// Resolve its captured worktree, never the workspace manifest or a new selection.
func (a *app) syncRepo(s syncSnapshot) (folderRepo, bool) {
	for _, r := range a.git.panel.repos {
		if r.localControls() && r.snapshot.Root == s.Root && a.repoAvailable(r) {
			return r, true
		}
	}
	a.message("Repository unavailable")
	return folderRepo{}, false
}

func (a *app) workspaceSyncPatch(s syncSnapshot, op, name string) bool {
	if a.workspace == nil {
		return false
	}
	if r, ok := a.syncRepo(s); ok {
		a.showWorkspacePatch(r, op, name)
	}
	return true
}

func (a *app) workspaceDrafts(s syncSnapshot) map[string]*tab {
	drafts := map[string]*tab{}
	for _, t := range a.Tabs {
		if t.Untitled || !t.dirty() {
			continue
		}
		root, name, ssh, err := a.fileTarget(t.Name)
		if err != nil || ssh != nil {
			continue
		}
		if path, err := filepath.Rel(s.Root, filepath.Join(root, name)); err == nil && filepath.IsLocal(path) {
			drafts[path] = t
		}
	}
	return drafts
}

func (a *app) applyWorkspacePull(p pullPlan) {
	s := p.s
	r, ok := a.syncRepo(s)
	if !ok {
		return
	}
	switch p.strategy {
	case "":
		a.message("Already up to date")
	case "ff":
		drafts := a.workspaceDrafts(s)
		a.syncChange(s, "Pull", true, func(ctx context.Context) error {
			checked, e := p.recheck(ctx, drafts)
			if e != nil {
				return e
			}
			if checked.strategy != "ff" || len(checked.blocked) > 0 {
				return errors.New("Review local changes before pulling")
			}
			_, e = gitRun(ctx, s.Root, "", "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", "--no-edit", p.goal.ID)
			return e
		}, nil)
	default:
		a.planWorkspaceMerge(r, s.Pull.ref(), s.Pull.ID, s.Pull.name(), true)
	}
}
