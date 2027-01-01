package main

import (
	"context"
	"errors"
	"path/filepath"
)

// IDs are captured at selection time, so moving a branch in another
// process cannot change the comparison partway through a review.
type historyTarget struct {
	id, branch string
	file       *fileVersion
}

func (t historyTarget) label() string {
	if t.branch != "" {
		return t.branch
	}
	return t.id[:7]
}

type historyRange struct {
	base, target historyTarget
	tips         bool
}

func (r historyRange) branches() bool { return r.base.branch != "" && r.target.branch != "" }
func (r historyRange) mode() string {
	if r.tips {
		return "Compare tips"
	}
	return "Changes since split"
}

func (a *app) compareActions(h *gitHistory, t historyTarget) []menuAction {
	sel := h.base
	actions := []menuAction{{icon: iconCheck, label: "Select for Comparison", run: func() {
		if a.commits() != h || h.stale() {
			return
		}
		h.base = &t
		a.message("Selected " + t.label() + " for comparison")
	}}}
	if sel != nil {
		actions = append(actions, menuAction{icon: iconCompare, label: "Compare with Selected", run: func() {
			if a.commits() == h && !h.stale() {
				if (h.server != nil || a.workspace != nil) && sel.file != nil && t.file != nil {
					f := *t.file
					f.before, f.beforeCommit, f.from = sel.file.blob, sel.id, sel.file.path
					a.openRevision(historyCommit{id: t.id, file: &f}, false, true)
					return
				}
				a.compareGraph(h, historyRange{base: *sel, target: t})
			}
		}}, menuAction{icon: iconClose, label: "Clear Comparison Selection", run: func() { h.base = nil }})
	}
	return actions
}

func (a *app) compareGraph(h *gitHistory, r historyRange) {
	if g := h.workspaceGraph; g != nil {
		a.showWorkspacePatch(g.repo, "RangePatch", r.base.id+".."+r.target.id)
		return
	}
	a.compareHistory(r, "")
}

func (a *app) compareHistory(r historyRange, path string) {
	a.replaceInspection(path, 0, rangeRef(r))
}

func (r historyRange) load(ctx context.Context, root string) (commitDetails, error) {
	b, t := r.base, r.target
	title := b.label() + " → " + t.label()
	c := commitDetails{id: t.id, message: title, left: b.label(), right: t.label(), byline: "Compare revisions", comparison: &r}
	if b.file != nil && t.file != nil {
		name := filepath.FromSlash(t.file.path)
		f := stagedFile{before: b.file.blob, after: t.file.blob, kind: gitModified}
		if b.file.path != t.file.path {
			f.from = filepath.FromSlash(b.file.path)
			f.kind = gitRenamed
		}
		if f.before == "" && f.after == "" {
			return c, errors.New("No file at either revision")
		}
		if f.before == "" {
			f.kind = gitAdded
		}
		if f.after == "" {
			f.kind = gitDeleted
		}
		c.files = map[string]stagedFile{name: f}
		c.paths = []string{name}
		return c, nil
	}
	from := b.id
	if r.branches() {
		c.byline = r.mode()
		if !r.tips {
			base, err := gitRun(ctx, root, "", "merge-base", b.id, t.id)
			if err != nil || len(base) < 7 {
				return c, errors.New("No common ancestor available · choose Compare tips")
			}
			from, c.left = base, "Base "+base[:7]
		}
	}
	err := c.loadChanges(ctx, root, []string{from, t.id})
	return c, err
}

func (a *app) comparisonPicker(v *commitInspector) {
	r := *v.comparison
	pick := func(i int) {
		if a.inspection() != v || (i == 1) == r.tips {
			return
		}
		r.tips = i == 1
		path := ""
		if v.selected >= 0 {
			path = v.paths[v.selected]
		}
		a.compareHistory(r, path)
	}
	a.syncMenu(choice(iconCompare, "Branch comparison", nil),
		choice(iconBranch, "Changes since split", func() { pick(0) }),
		choice(iconCompare, "Compare tips", func() { pick(1) }))
}
