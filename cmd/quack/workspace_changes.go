package main

import (
	"context"
	"path/filepath"
	"strings"
)

// Keep repository-relative rows separate from the workspace tree and from
// the single-project tracker. The workspace root itself is a manifest.
func (a *app) changesRepo() *folderRepo {
	if a.gitView != nil {
		return a.gitView.repo
	}
	return nil
}

func (a *app) changesStatus() *gitStatus {
	if r := a.changesRepo(); r != nil {
		return &r.status
	}
	return &a.git.gitStatus
}

func (a *app) ensureFolderChanges(r folderRepo) {
	a.closeHistory()
	a.closeExtensionView()
	a.clearSearch()
	a.LeftSidebarHidden = false
	if old := a.changesRepo(); old == nil || old.key != r.key {
		a.closeGitView()
		a.gitView = &gitView{normal: a.entries, selected: a.treeSelect, collapsed: make(map[entry]bool), repo: &r}
	}
}

func (a *app) refreshFolderChanges() {
	old := a.changesRepo()
	if old == nil {
		return
	}
	r := a.selectedRepo()
	if r == nil || r.key != old.key || r.root != old.root || r.server != old.server || !a.repoAvailable(*r) {
		a.closeGitView()
		return
	}
	var selected entry
	if i := a.treeSelect; i >= 0 && i < len(a.entries) {
		selected = a.entries[i]
	}
	*old = *r
	a.gitView.rows = nil
	a.listGit(selected)
	a.refreshReview()
}

func (a *app) openFolderChange(r folderRepo, e entry, menu *event) {
	if !a.repoAvailable(r) {
		a.message("Repository unavailable")
		return
	}
	name := e.name
	if e.staged {
		var ok bool
		name, ok = strings.CutPrefix(name, r.status.prefix)
		if !ok {
			a.message("File outside workspace folder")
			return
		}
	}
	m := r.status.paths[name]
	if menu != nil {
		a.showRevisionMenu(*menu, a.workspaceFileActions(r, name, m)...)
		return
	}
	if m.kind == gitConflict {
		a.workspaceGitFile(r, name, m)
		return
	}
	if e.staged {
		a.showWorkspacePatch(r, "StagedPatch", e.name)
		return
	}
	if m.work == gitDeleted {
		a.showWorkspacePatch(r, "WorkingPatch", r.status.prefix+name)
		return
	}
	a.open(filepath.Join(r.key, name))
}

func (r folderRepo) changesOverview(ctx context.Context, staged bool) ([]overviewFile, error) {
	if r.server == nil {
		return r.status.changesOverview(ctx, r.root, staged)
	}
	op := "WorkingPatch"
	if staged {
		op = "StagedPatch"
	}
	page, err := r.patch(ctx, op, "")
	if err != nil {
		return nil, err
	}
	if !staged {
		for _, name := range sortedPaths(r.status.paths) {
			if r.status.paths[name].work == gitUntracked {
				page.files = append(page.files, overviewFile{name: name, stagedFile: stagedFile{kind: gitUntracked}, info: "Untracked file"})
			}
		}
	}
	return page.files, nil
}
