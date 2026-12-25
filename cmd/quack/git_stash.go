package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (a *app) stashMenu(p pullPlan) {
	save := false
	var show func()
	show = func() {
		menu := []revisionAction{{"Cancel", nil}}
		var affected []string
		for path, t := range p.drafts {
			if p.draftAffected(a, t) {
				affected = append(affected, path)
			}
		}
		slices.Sort(affected)
		if len(affected) > 0 {
			label := "[x] Keep drafts unsaved · switch to Save first"
			if save {
				label = "[x] Save before stashing · switch to Keep unsaved"
			}
			menu = append(menu, revisionAction{label, func() { save = !save; show() }})
		}
		label := "Stash & " + p.goal.label() + " · "
		if p.goal.Kind == "pull" {
			label += p.strategy + " "
		}
		menu = append(menu, revisionAction{label + p.goal.Name, func() {
			for _, name := range p.untracked {
				if !p.selected[name] && slices.Contains(p.blocked, name) {
					a.message("Select conflicting file · " + name)
					return
				}
			}
			if !maps.Equal(a.currentDrafts(p.s), p.drafts) {
				a.message("Drafts changed · review " + p.goal.label() + " again")
				return
			}
			if save && len(affected) > 0 {
				if a.saveForGit(nil, func(t *tab) bool { return p.draftAffected(a, t) }) {
					a.saving.then = func() {
						if slices.ContainsFunc(a.Tabs, func(t *tab) bool { return t.dirty() && p.draftAffected(a, t) }) {
							a.message("New edits arrived · " + p.goal.label() + " canceled")
							return
						}
						a.prepareStash(p)
					}
				}
				return
			}
			a.prepareStash(p)
		}})
		for _, path := range affected {
			menu = append(menu, revisionAction{"Draft · " + path, show})
		}
		for _, path := range p.untracked {
			path := path
			checked := "[ ] "
			if p.selected[path] {
				checked = "[x] "
			}
			label := checked + path
			if slices.Contains(p.blocked, path) {
				label += " · incoming conflict"
			}
			menu = append(menu, revisionAction{label, func() { p.selected[path] = !p.selected[path]; show() }})
		}
		title := "Stash local changes before " + p.goal.label()
		if len(p.untracked) > 0 {
			title = "Local work · select untracked files"
		}
		a.syncMenu(title, menu...)
	}
	show()
}
func (p pullPlan) draftAffected(a *app, t *tab) bool {
	path, e := filepath.Rel(p.s.Root, filepath.Join(a.root, t.Name))
	if e != nil {
		return false
	}
	if slices.Contains(p.untracked, path) {
		return p.selected[path]
	}
	return slices.Contains(p.tracked, path) || slices.Contains(p.blocked, path)
}
func (a *app) prepareStash(p pullPlan) {
	r := &syncRecord{Root: p.s.Root, Project: a.root, Head: p.s.Head, Target: p.goal.ID, Goal: p.goal, Branch: p.s.Branch, Strategy: p.strategy, Phase: "preparing"}
	for path, t := range a.currentDrafts(p.s) {
		if !p.draftAffected(a, t) {
			continue
		}
		if err := a.loadTab(t); err != nil || len(t.doc.conflict) > 0 {
			a.message("Review draft before stashing · " + path)
			return
		}
		d := t.doc
		if d.disk == nil || d.saved.len() > 64<<20 || d.root.len() > 64<<20 {
			a.message("Save large draft before stashing · " + path)
			return
		}
		item := restoreItem{Path: path, HasDraft: true}
		item.Draft.Data = fileBytes(d.root, d.bom)
		item.Disk.Data = fileBytes(d.saved, d.savedBOM)
		if err := d.src.err(); err != nil {
			a.message(err.Error())
			return
		}
		r.Items = append(r.Items, item)
	}
	r.Selected = maps.Clone(p.selected)
	if !a.store() {
		return
	}
	a.startPull(p, r)
}
func treeVersion(ctx context.Context, root, ref, path string) (syncFile, error) {
	raw, e := gitCommand(ctx, root, "--literal-pathspecs", "ls-tree", "-z", ref, "--", path).Output()
	if e != nil {
		return syncFile{}, e
	}
	if len(raw) == 0 {
		return syncFile{}, nil
	}
	metadata, _, _ := strings.Cut(string(raw), "\t")
	f := strings.Fields(metadata)
	if len(f) != 3 || f[1] != "blob" {
		return syncFile{}, fmt.Errorf("Check directory or submodule · %s", path)
	}
	return (gitVersion{f[0], f[2]}).read(ctx, root)
}
func indexVersion(ctx context.Context, root, path string) (syncFile, error) {
	entries, e := indexEntries(ctx, root, false, path)
	if e != nil {
		return syncFile{}, e
	}
	return entries[path][0].read(ctx, root)
}

// Return a version from Git as a checkout would write it, with the line
// endings and filters of its path, so that it compares with the file on disk.
func (v syncFile) checkedOut(ctx context.Context, root, path string) (syncFile, error) {
	if v.Mode == "" || v.Mode == "120000" {
		return v, nil
	}
	id, e := gitRun(ctx, root, string(v.Data), "hash-object", "-w", "--stdin")
	if e != nil {
		return syncFile{}, e
	}
	data, e := gitCommand(ctx, root, "cat-file", "--filters", "--path="+filepath.ToSlash(path), id).Output()
	if x, ok := e.(*exec.ExitError); ok && len(x.Stderr) > 0 {
		e = errors.New(strings.Join(strings.Fields(string(x.Stderr)), " "))
	}
	return syncFile{v.Mode, data}, e
}

func checkStashFiles(ctx context.Context, r *syncRecord) error {
	for _, v := range r.Items {
		current, err := diskVersion(r.Root, v.Path)
		if err != nil || !current.same(v.Disk) {
			return fmt.Errorf("File changed before stash · %s", v.Path)
		}
		current, err = indexVersion(ctx, r.Root, v.Path)
		if err != nil || !current.same(v.Index) {
			return fmt.Errorf("Index changed before stash · %s", v.Path)
		}
	}
	return nil
}

func stashTip(ctx context.Context, root string) (string, error) {
	// No output means there has never been a stash. A read error is distinct.
	return gitRun(ctx, root, "", "for-each-ref", "--format=%(objectname)", "refs/stash")
}

func stashBeforePull(ctx context.Context, s syncSnapshot, r *syncRecord, p pullPlan) error {
	items := map[string]restoreItem{}
	for _, v := range r.Items {
		items[v.Path] = v
	}
	paths := slices.Clone(p.tracked)
	for path, on := range r.Selected {
		if on && !slices.Contains(p.untracked, path) {
			return fmt.Errorf("Untracked file changed · %s", path)
		}
	}
	for _, name := range p.untracked {
		if r.Selected[name] {
			paths = append(paths, name)
		} else if p.selected[name] {
			return fmt.Errorf("Untracked file blocks %s · %s", p.goal.label(), name)
		}
	}
	for _, path := range paths {
		v := items[path]
		v.Path = path
		items[path] = v
	}
	r.Items = nil
	var all []string
	for path := range items {
		all = append(all, path)
	}
	slices.Sort(all)
	for _, path := range all {
		item := items[path]
		item.Untracked = slices.Contains(p.untracked, path)
		original, e := diskVersion(s.Root, path)
		if e != nil {
			return e
		}
		if item.HasDraft {
			if !slices.Equal(item.Disk.Data, original.Data) {
				return fmt.Errorf("File changed before stashing · %s", path)
			}
			item.Draft.Mode = original.Mode
		}
		item.Disk = original
		if !item.Untracked {
			item.Base, e = treeVersion(ctx, s.Root, s.Head, path)
			if e != nil {
				return e
			}
			item.Index, e = indexVersion(ctx, s.Root, path)
			if e != nil {
				return e
			}
		}
		r.Items = append(r.Items, item)
	}
	if len(paths) > 0 {
		var input strings.Builder
		args := []string{"stash", "push"}
		// A pathspec naming a staged deletion cannot match the working tree.
		// Push all tracked changes without a pathspec when no new file was selected.
		selected := len(paths) > len(p.tracked)
		if selected {
			args = append(args, "--include-untracked", "--pathspec-from-file=-", "--pathspec-file-nul")
			input.WriteString(".\x00")
			for _, path := range p.untracked {
				if r.Selected[path] {
					continue
				}
				if !filepath.IsLocal(path) || filepath.Clean(path) != path {
					return errors.New("Unsafe stash path")
				}
				input.WriteString(":(exclude,literal)" + filepath.ToSlash(path))
				input.WriteByte(0)
			}
		}
		old, e := stashTip(ctx, s.Root)
		if e != nil {
			return e
		}
		latest, e := planWork(ctx, s, p.goal, p.drafts)
		if e != nil {
			return e
		}
		if !slices.Equal(latest.tracked, p.tracked) || !slices.Equal(latest.untracked, p.untracked) {
			return errors.New("Paths changed before stashing · review again")
		}
		r.Phase = "stashing"
		r.Note = fmt.Sprintf("Quack %s %d", p.goal.label(), time.Now().UnixNano())
		if e := r.save(); e != nil {
			return e
		}
		if e := checkStashFiles(ctx, r); e != nil {
			return errors.Join(e, r.clear())
		}
		_, e = gitRun(ctx, s.Root, input.String(), append(args, "--message", r.Note)...)
		id, readErr := stashTip(ctx, s.Root)
		if e != nil || readErr != nil || id == "" || id == old {
			if e == nil {
				e = errors.New("Could not verify stash · inspect local changes")
			}
			// Git can fail after creating a stash or changing files. Only
			// drop the backup when all original versions are still in place.
			if readErr == nil && id == old && checkStashFiles(ctx, r) == nil {
				return errors.Join(e, r.clear())
			}
			return e
		}
		msg, e := gitRun(ctx, s.Root, "", "show", "-s", "--format=%s", id)
		if e != nil || !strings.HasSuffix(msg, r.Note) {
			return errors.New("Stash changed · review local recovery")
		}
		r.Stash = id
		if err := r.save(); err != nil {
			return err
		}
		for _, v := range r.Items {
			if !v.Untracked {
				continue
			}
			got, e := treeVersion(ctx, s.Root, id+"^3", v.Path)
			if e != nil || !v.Disk.same(got) {
				return fmt.Errorf("Stashed file changed · check backup of %s", v.Path)
			}
		}
	}
	r.Phase = "stashed"
	return r.save()
}

// The recovery record owns the original unsaved bytes while Git is changing
// files. Do not let the normal tab delta recovery apply them a second time.
func (a *app) parkDrafts(r *syncRecord) error {
	for _, v := range r.Items {
		if !v.HasDraft {
			continue
		}
		for _, t := range a.Tabs {
			if filepath.Join(a.root, t.Name) != filepath.Join(r.Root, v.Path) || !t.dirty() {
				continue
			}
			if t.doc == nil || !slices.Equal(fileBytes(t.doc.root, t.doc.bom), v.Draft.Data) {
				return errors.New("Draft changed · kept separate for recovery")
			}
			t.doc.close()
			t.doc = nil
			t.Edits = nil
			t.NewBOM = nil
			t.Conflicts = nil
			t.logged = nil
			_ = a.loadTab(t)
		}
	}
	return a.persist()
}
func (a *app) restoreDraft(r *syncRecord, item *restoreItem) error {
	name := item.Path
	if item.Destination != "" {
		name = item.Destination
	}
	rel, e := filepath.Rel(a.root, filepath.Join(r.Root, name))
	if e != nil || !filepath.IsLocal(rel) {
		return errors.New("Reopen the original project to restore drafts")
	}
	var t *tab
	for _, other := range a.Tabs {
		if other.Name == rel {
			t = other
			break
		}
	}
	if t == nil {
		t = &tab{Name: rel}
		a.insertTabs(t)
	}
	if t.doc != nil {
		a.checkTab(t, true, a.stat)
	}
	if err := a.loadTab(t); err != nil {
		return err
	}
	d := t.doc
	if !slices.Equal(fileBytes(d.root, d.bom), item.NewDraft.Data) {
		if d.dirty() {
			return fmt.Errorf("Keep both drafts · save current edits before resuming %s", name)
		}
		if !slices.Equal(fileBytes(d.root, d.bom), item.Saved.Data) {
			return fmt.Errorf("Saved file changed · review %s", name)
		}
		data := item.NewDraft.Data
		if d.binary() && d.root.len() != len(data) {
			// The tab kept its hex view from an earlier version of the file.
			d.close()
			t.doc, t.Binary = nil, false
			if err := a.loadTab(t); err != nil {
				return err
			}
			d = t.doc
		}
		if !d.binary() {
			skip := bomSize(data)
			d.bom = skip != 0
			data = data[skip:]
		}
		d.apply([]change{{0, d.root.len(), string(data)}}, false)
		if !slices.Equal(d.root.read(0, d.root.len()), data) {
			return fmt.Errorf("Could not restore draft · backup kept for %s", name)
		}
	}
	if e := a.persist(); e != nil {
		return e
	}
	item.Step = 4
	return r.save()
}
func dropOwnStash(ctx context.Context, r *syncRecord) error {
	if r.Stash != "" {
		id, _ := gitRun(ctx, r.Root, "", "rev-parse", "--verify", "refs/stash")
		if id == r.Stash {
			if _, e := gitRun(ctx, r.Root, "", "stash", "drop", "stash@{0}"); e != nil {
				return e
			}
		}
	}
	return r.clear()
}
