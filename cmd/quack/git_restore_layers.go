package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

func writeIndexVersion(ctx context.Context, root, name string, value syncFile) error {
	args := []string{"update-index"}
	if value.Mode == "" {
		args = append(args, "--force-remove", "--", name)
	} else {
		cmd := gitCommand(ctx, root, "hash-object", "-w", "--stdin")
		cmd.Stdin = strings.NewReader(string(value.Data))
		id, e := cmd.Output()
		if e != nil {
			return e
		}
		args = append(args, "--add", "--cacheinfo", value.Mode, strings.TrimSpace(string(id)), filepath.ToSlash(name))
	}
	_, err := gitRun(ctx, root, "", args...)
	return err
}
func (r *syncRecord) pendingWrite(ctx context.Context, item *restoreItem) error {
	intent := r.Pending
	var actual syncFile
	var err error
	if intent.Layer == "staged" {
		actual, err = indexVersion(ctx, r.Root, intent.Path)
	} else {
		actual, err = diskVersion(r.Root, intent.Path)
	}
	if err != nil {
		return err
	}
	done, err := intent.check(actual)
	if err != nil {
		return err
	}
	if !done {
		if intent.Layer == "staged" {
			err = writeIndexVersion(ctx, r.Root, intent.Path, intent.After)
		} else {
			err = putVersion(r.Root, intent.Path, actual, intent.After)
		}
		if err != nil {
			return err
		}
		if intent.Layer == "staged" {
			actual, err = indexVersion(ctx, r.Root, intent.Path)
		} else {
			actual, err = diskVersion(r.Root, intent.Path)
		}
		if err != nil || !actual.same(intent.After) {
			return fmt.Errorf("Restore not verified · %s", intent.Path)
		}
	}
	if intent.Layer == "staged" {
		item.Staged = actual
		item.Step = 1
	} else {
		item.Saved = actual
		item.Step = 2
		if intent.Layer == "draft" {
			item.Step = 4
		}
	}
	r.Pending = nil
	r.Conflict = nil
	return r.save()
}
func (r *syncRecord) restoreLayer(ctx context.Context, item *restoreItem, resolution *conflictDraft) error {
	if r.Pending != nil {
		return r.pendingWrite(ctx, item)
	}
	name := item.Path
	if item.Destination != "" {
		name = item.Destination
	}
	var before, base, left, right syncFile
	var err error
	layer := "staged"
	switch item.Step {
	case 0:
		if item.Untracked {
			item.Step = 1
			return r.save()
		}
		before, err = indexVersion(ctx, r.Root, name)
		base, left, right = item.Base, before, item.Index
	case 1:
		layer = "saved"
		before, err = diskVersion(r.Root, name)
		right = item.Disk
		if err == nil {
			base, err = item.Index.checkedOut(ctx, r.Root, name)
		}
		if err == nil {
			left, err = item.Staged.checkedOut(ctx, r.Root, name)
		}
		if err == nil && bytes.Equal(item.Disk.Data, item.Index.Data) {
			// The file has no edit of its own, but may lack the line endings of
			// a checkout. Do not take that for a change of every line.
			right.Data = base.Data
		}
		if item.Untracked {
			left = before
			layer = "untracked"
			if err != nil && resolution == nil {
				r.Conflict = &conflictDraft{Name: name, Stage: layer, Right: right}
				return r.save()
			}
		}
	case 2:
		if !item.HasDraft {
			item.Step = 4
			return r.save()
		}
		layer = "draft"
		before, err = diskVersion(r.Root, name)
		if err == nil && !before.same(item.Saved) {
			return fmt.Errorf("Working file changed · %s", name)
		}
		base, left, right = item.Disk, item.Saved, item.Draft
	default:
		return errors.New("Unexpected restore step")
	}
	if err != nil {
		return err
	}
	var value syncFile
	if resolution != nil {
		if resolution.Name != name || resolution.Stage != layer || !resolution.Before.same(before) {
			return errors.New("Local file changed during review · backup retained")
		}
		value = resolution.Result
	} else {
		var conflict bool
		value, conflict, err = mergedVersion(ctx, r.Root, base, left, right)
		if err != nil {
			return err
		}
		if layer == "saved" {
			// Advancing the index does not touch the working file. Detect any
			// intervening save before materializing the staged version there.
			incoming, e := treeVersion(ctx, r.Root, r.Updated, name)
			if e == nil {
				incoming, e = incoming.checkedOut(ctx, r.Root, name)
			}
			if e != nil {
				return e
			}
			if !before.same(incoming) && !before.same(value) {
				if item.Index.same(item.Base) {
					value, conflict, err = mergedVersion(ctx, r.Root, base, before, right)
					if err != nil {
						return err
					}
					left = before
				} else {
					conflict = true
					left, right = before, value
				}
			}
		}
		if layer == "untracked" && before.Mode != "" {
			conflict = true
		}
		if conflict {
			r.Conflict = &conflictDraft{Name: name, Stage: layer, Before: before, Left: left, Right: right, Result: value}
			return r.save()
		}
	}
	if layer == "draft" {
		r.Conflict = nil
		if value.Mode == "" {
			item.Step = 4
			return r.save()
		}
		// An unsaved edit needs a file on disk, and the hex view cannot change
		// its length. Write the chosen version to disk if a tab cannot hold it.
		if value.same(left) || left.Mode != "" && (len(left.Data) == len(value.Data) || !left.hex() && !value.hex()) {
			item.NewDraft = value
			item.Step = 3
			return r.save()
		}
	}
	r.Pending = &syncIntent{Layer: layer, Path: name, Before: before, After: value}
	if e := r.save(); e != nil {
		return e
	}
	return r.pendingWrite(ctx, item)
}

// Match the check that opens a file in the hex view.
func (v syncFile) hex() bool {
	n := min(len(v.Data), 8192)
	return binarySample(v.Data[:n], n < len(v.Data))
}
func (r *syncRecord) nextItem() *restoreItem {
	// Finish the index for all paths before writing any working files.
	var next *restoreItem
	for i := range r.Items {
		v := &r.Items[i]
		if v.Step < 4 && (next == nil || v.Step < next.Step) {
			next = v
		}
	}
	return next
}

// A completed layer can change while the user is resolving a later one
// or while the project is closed. Never reuse that result unchecked.
func (r *syncRecord) checkLayers(ctx context.Context) error {
	for i := range r.Items {
		v := &r.Items[i]
		name := v.Path
		if v.Destination != "" {
			name = v.Destination
		}
		if v.Step >= 1 && !v.Untracked {
			actual, e := indexVersion(ctx, r.Root, name)
			if e != nil {
				return e
			}
			if !actual.same(v.Staged) {
				return fmt.Errorf("Staged version changed · backup retained for %s", name)
			}
		}
		if v.Step >= 2 {
			actual, e := diskVersion(r.Root, name)
			if e != nil {
				return e
			}
			// The last write may have finished just before an interruption.
			if p := r.Pending; p != nil && p.Layer == "draft" && p.Path == name && actual.same(p.After) {
				continue
			}
			if !actual.same(v.Saved) {
				return fmt.Errorf("Saved version changed · backup retained for %s", name)
			}
		}
	}
	return nil
}
func (r *syncRecord) restoreFiles(ctx context.Context, resolve bool) error {
	if err := r.checkLayers(ctx); err != nil {
		return err
	}
	if r.Conflict != nil && !resolve {
		return nil
	}
	for {
		item := r.nextItem()
		if item == nil || item.Step == 3 {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := r.restoreLayer(ctx, item, r.Conflict); err != nil {
			return err
		}
		if r.Conflict != nil {
			return nil
		}
	}
}
func (a *app) restoreSync(r *syncRecord) {
	if r.Project != a.root {
		a.message("Resume in " + r.Project)
		return
	}
	a.syncTask("Checking recovery", func(ctx context.Context) (func(), error) {
		s, e := syncRead(ctx, r.Root, syncSnapshot{})
		return func() { a.syncUI.snap = s; a.runRestore(s, r, false) }, e
	})
}
func (a *app) runRestore(s syncSnapshot, r *syncRecord, resolve bool) {
	if s.Operation != "" || r.Updated != s.Head || s.Branch != r.Branch {
		a.message("Branch changed · recovery paused and backup kept")
		return
	}
	a.closeMerge()
	a.syncChange(s, "Restoring local work", true, func(ctx context.Context) error { return r.restoreFiles(ctx, resolve) }, func(e error) {
		if e != nil {
			a.message(e.Error())
			return
		}
		if r.Conflict != nil {
			a.showRestoreConflict(s, r)
			return
		}
		for item := r.nextItem(); item != nil; item = r.nextItem() {
			if item.Step != 3 {
				a.message("Resume local work")
				return
			}
			if e := a.restoreDraft(r, item); e != nil {
				a.message(e.Error())
				return
			}
		}
		a.syncChange(s, "Restore", true, func(ctx context.Context) error {
			if err := r.checkLayers(ctx); err != nil {
				return err
			}
			return dropOwnStash(ctx, r)
		}, func(e error) {
			if e != nil {
				a.message(e.Error())
				return
			}
			a.syncUI.recovery = false
			a.syncUI.next = time.Time{}
			a.notify(iconCheck, "Local work restored")
		})
	})
}
func (a *app) showRestoreConflict(s syncSnapshot, r *syncRecord) {
	d := r.Conflict
	if d.Stage != "untracked" {
		a.resumeConflict(s, r)
		return
	}
	title := choice(iconWarning, "Incoming file occupies "+d.Name, nil)
	actions := []menuAction{choice(iconNewFile, "Restore beside "+d.Name, func() {
		a.syncInput(title, "New repository path", d.Name+".local", func(name string) {
			v, e := diskVersion(s.Root, name)
			if e != nil || v.Mode != "" {
				a.message("Choose an unused path")
				return
			}
			item := r.nextItem()
			item.Destination = name
			d.Name = name
			d.Result = item.Disk
			d.Before = syncFile{}
			a.runRestore(s, r, true)
		})
	}).more()}
	if d.Left.text() && d.Right.text() {
		actions = append(actions, choice(iconMerge, "Compare and merge as unstaged edit", func() { a.resumeConflict(s, r) }))
	}
	a.syncMenu(title, actions...)
}
