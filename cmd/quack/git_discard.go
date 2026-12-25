package main

import (
	"context"
	"path/filepath"
	"slices"
)

// Only a change of a tracked file has a version to go back to. Untracked
// files, and those only marked to be added, have Delete instead.
func (g *gitStatus) canDiscard(item entry) bool {
	m := g.paths[item.name]
	return !item.staged && !item.dir && m.indexMode != "160000" && (m.work == gitModified || m.work == gitDeleted)
}

// Return a file to its staged version, which is the last commit's when
// nothing is staged. Unsaved edits go too, and the confirmation says so.
func (a *app) discardChanges(item entry) {
	if !a.git.canDiscard(item) {
		a.message(errChangeMoved.Error())
		return
	}
	name := filepath.Join(a.git.prefix, item.name)
	a.withSnapshot(func(s syncSnapshot) {
		a.syncTask("Reading changes", func(ctx context.Context) (func(), error) {
			// This also refuses a folder in place of the file. Git would
			// remove it with everything inside.
			disk, err := diskVersion(s.Root, name)
			if err != nil {
				return nil, err
			}
			index, err := indexVersion(ctx, s.Root, name)
			return func() { a.confirmDiscard(s, item, name, disk, index) }, err
		})
	})
}

func (a *app) confirmDiscard(s syncSnapshot, item entry, name string, disk, index syncFile) {
	var draft *tab
	var edits *tree
	label := "Discard changes in " + item.name
	if i := slices.IndexFunc(a.Tabs, func(t *tab) bool { return !t.Untitled && t.Name == item.name && t.dirty() }); i >= 0 {
		draft = a.Tabs[i]
		if err := a.loadTab(draft); err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
		edits = draft.doc.root
		label = "Discard changes and unsaved edits in " + item.name
	}
	same := func() bool { return draft == nil || draft.doc != nil && draft.doc.root == edits }
	a.syncConfirm(choice(iconUndo, label, nil).risky(), func() {
		if !same() || draft == nil && slices.ContainsFunc(a.Tabs, func(t *tab) bool { return !t.Untitled && t.Name == item.name && t.dirty() }) {
			a.notify(iconWarning, errChangeMoved.Error())
			return
		}
		a.syncChange(s, "Discard changes", true, func(ctx context.Context) error {
			now, err := diskVersion(s.Root, name)
			if err != nil {
				return err
			}
			staged, err := indexVersion(ctx, s.Root, name)
			if err != nil {
				return err
			}
			if !now.same(disk) || !staged.same(index) {
				return errChangeMoved
			}
			_, err = gitRun(ctx, s.Root, "", "--literal-pathspecs", "restore", "--worktree", "--", filepath.ToSlash(name))
			return err
		}, func(err error) {
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
			if draft != nil && slices.Contains(a.Tabs, draft) && same() {
				a.dropDraft(draft)
				_ = a.persist()
			}
			a.notify(iconCheck, "Discarded changes in "+item.name)
		})
	})
}

// Show the file on disk again, without the unsaved edits of its tab.
func (a *app) dropDraft(t *tab) {
	if p := a.revision; p != nil && t.doc != nil && p.draft == t.doc {
		a.closeRevision()
	}
	t.doc.close()
	t.doc = nil
	t.Edits = nil
	t.NewBOM = nil
	t.Conflicts = nil
	t.logged = nil
	_ = a.loadTab(t)
}
