package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

type gitVersion struct{ mode, id string }
type conflictStages [4]gitVersion

func (s conflictStages) signature() string { return fmt.Sprint(s) }

func indexEntries(ctx context.Context, root string, unmerged bool, names ...string) (map[string]conflictStages, error) {
	flag := "--stage"
	if unmerged {
		flag = "--unmerged"
	}
	args := []string{"--literal-pathspecs", "ls-files", "-z", flag, "--"}
	out, e := gitCommand(ctx, root, append(args, names...)...).Output()
	if e != nil {
		return nil, e
	}
	files := map[string]conflictStages{}
	for v := range strings.SplitSeq(string(out), "\x00") {
		if v == "" {
			continue
		}
		hdr, name, ok := strings.Cut(v, "\t")
		var f [3]string
		if !ok || !splitGitFields(hdr, f[:]) || len(f[2]) != 1 || f[2][0] < '0' || f[2][0] > '3' {
			return nil, errors.New("Invalid Git index entry")
		}
		name = filepath.FromSlash(name)
		set := files[name]
		set[f[2][0]-'0'] = gitVersion{f[0], f[1]}
		files[name] = set
	}
	return files, nil
}
func (v gitVersion) read(ctx context.Context, root string) (syncFile, error) {
	if v.id == "" {
		return syncFile{}, nil
	}
	if v.mode == "160000" {
		return syncFile{}, errors.New("Resolve submodule revision with Git and refresh")
	}
	buf, e := gitCommand(ctx, root, "cat-file", "blob", v.id).Output()
	return syncFile{v.mode, buf}, e
}
func (v syncFile) text() bool {
	return v.Mode != "" && v.Mode != "120000" && utf8.Valid(v.Data) && !bytes.ContainsRune(v.Data, 0)
}
func mergedVersion(ctx context.Context, root string, base, left, right syncFile) (syncFile, bool, error) {
	switch {
	case left.same(right) || base.same(right):
		return left, false, nil
	case base.same(left):
		return right, false, nil
	}
	if !left.text() || !right.text() || base.Mode != "" && !base.text() {
		return left, true, nil
	}
	dir, e := os.MkdirTemp("", "quack-merge-")
	if e != nil {
		return left, false, e
	}
	defer os.RemoveAll(dir)
	args := []string{"merge-file", "-p", "-L", "Current", "-L", "Base", "-L", "Incoming"}
	for i, v := range []syncFile{left, base, right} {
		path := filepath.Join(dir, fmt.Sprint(i))
		if err := os.WriteFile(path, v.Data, 0600); err != nil {
			return left, false, err
		}
		args = append(args, path)
	}
	out, e := gitCommand(ctx, root, args...).Output()
	if e != nil {
		exit, ok := e.(*exec.ExitError)
		if !ok || exit.ExitCode() < 1 || exit.ExitCode() > 127 {
			return left, false, errors.New("Unable to merge these versions")
		}
	}
	mode := left.Mode
	if base.Mode == mode {
		mode = right.Mode
	}
	return syncFile{mode, out}, e != nil, nil
}

// The side that deleted a file the other one changed, or -1. The merge view
// shows what was deleted in its place.
func (d *conflictDraft) gone() int {
	if d.Stage != "merge" || d.Rename != nil || !d.Base.text() {
		return -1
	}
	switch {
	case d.Left.Mode == "" && d.Right.text():
		return 0
	case d.Right.Mode == "" && d.Left.text():
		return 1
	}
	return -1
}
func readConflict(ctx context.Context, s syncSnapshot, name string, stages conflictStages) (*conflictDraft, error) {
	d := &conflictDraft{Name: name, Stage: "merge", Signature: stages.signature()}
	var e error
	// The original only adds highlighting. Not every conflict has one.
	if base, err := stages[1].read(ctx, s.Root); err == nil && base.text() {
		d.Base = base
	}
	if d.Left, e = stages[2].read(ctx, s.Root); e != nil {
		return nil, e
	}
	if d.Right, e = stages[3].read(ctx, s.Root); e != nil {
		return nil, e
	}
	if d.Before, e = diskVersion(s.Root, name); e != nil {
		return nil, e
	}
	d.Result = d.Before
	if d.Result.Mode == "" {
		d.Result = d.Left
		if d.Result.Mode == "" {
			d.Result = d.Right
		}
	}
	return d, nil
}
func stagedConflict(ctx context.Context, root string, d *conflictDraft, stage bool) error {
	if d.Rename != nil {
		return d.Rename.resolve(ctx, root, d, stage)
	}
	entries, err := indexEntries(ctx, root, true, d.Name)
	if err != nil {
		return err
	}
	if entries[d.Name].signature() != d.Signature {
		return errors.New("Conflict changed · review again")
	}
	disk, err := diskVersion(root, d.Name)
	if err != nil {
		return err
	}
	if !disk.same(d.Result) {
		if err = putVersion(root, d.Name, d.Before, d.Result); err != nil {
			return err
		}
	}
	d.Before = d.Result
	if !stage {
		return nil
	}
	_, err = gitRun(ctx, root, "", "--literal-pathspecs", "add", "-A", "--", d.Name)
	return err
}
func (a *app) conflictList(s syncSnapshot) {
	a.syncTask("Reading conflicts", func(ctx context.Context) (func(), error) {
		m, e := indexEntries(ctx, s.Root, true)
		groups := renameGroups(ctx, s, m)
		return func() {
			names := make([]string, 0, len(m))
			for k := range m {
				names = append(names, k)
			}
			slices.Sort(names)
			if len(names) == 0 {
				a.message("No unresolved files")
				return
			}
			list := make([]menuAction, len(names))
			for i, name := range names {
				name := name
				list[i] = choice(iconFile, name, func() {
					if g := groups[name]; g != nil {
						a.chooseRename(s, g, m)
						return
					}
					a.syncTask("Reading versions", func(ctx context.Context) (func(), error) {
						d, e := readConflict(ctx, s, name, m[name])
						return func() { a.openConflict(s, d) }, e
					})
				})
				var notes []string
				if !strings.HasPrefix(name, a.git.prefix) {
					notes = append(notes, "Outside project")
				}
				if g := groups[name]; g != nil {
					list[i].icon = iconRename
					notes = append(notes, "renamed from "+g.Original)
				} else if m[name][2].id == "" || m[name][3].id == "" {
					list[i].icon = iconTrash
					notes = append(notes, "added or deleted")
				}
				list[i].note = strings.Join(notes, " · ")
			}
			a.syncMenu(choice(iconMerge, "Conflicts · "+s.Operation, nil), list...)
		}, e
	})
}
func (a *app) openConflict(s syncSnapshot, d *conflictDraft) {
	// Another conflict can still be open. Store it before reading the record.
	if !a.leaveMerge() {
		return
	}
	r, e := loadSyncRecord(s.Root)
	if e != nil {
		a.message(e.Error())
		return
	}
	if r != nil && r.Project != a.root {
		a.message("Resume the Git operation in " + r.Project)
		return
	}
	if r == nil {
		r = &syncRecord{Root: s.Root, Project: a.root, Head: s.Head, Branch: s.Branch, Phase: "conflicts"}
	}
	if r.Conflict != nil && r.Conflict.Name != d.Name {
		if r.Unfinished == nil {
			r.Unfinished = map[string]*conflictDraft{}
		}
		r.Unfinished[unfinishedKey(r.Conflict.Name)] = r.Conflict
		r.Conflict = nil
	}
	saved := r.Conflict
	if saved == nil {
		saved = r.Unfinished[unfinishedKey(d.Name)]
		delete(r.Unfinished, unfinishedKey(d.Name))
	}
	replaced := false
	if saved != nil {
		if saved.Stage != "merge" || saved.matches(d) {
			saved.Base = d.Base
			d = saved
		} else if saved.Result.Mode != "" && !saved.Result.same(d.Result) {
			r.Replaced = append(r.Replaced, saved)
			replaced = true
		}
	}
	r.Conflict = d
	if e = r.save(); e != nil {
		a.message(e.Error())
		return
	}
	if replaced {
		a.message("Reloaded " + d.Name + " · earlier result kept under Save a copy")
	}
	a.resumeConflict(s, r)
}

// The file or the index may have changed since the draft was saved.
func (a *app) reopenConflict(s syncSnapshot, r *syncRecord) {
	d := r.Conflict
	if d.Stage != "merge" || d.Rename != nil {
		a.resumeConflict(s, r)
		return
	}
	a.syncTask("Reading versions", func(ctx context.Context) (func(), error) {
		m, e := indexEntries(ctx, s.Root, true, d.Name)
		if e != nil {
			return nil, e
		}
		stages, ok := m[d.Name]
		if !ok {
			return func() { a.resumeConflict(s, r) }, nil
		}
		next, e := readConflict(ctx, s, d.Name, stages)
		return func() { a.openConflict(s, next) }, e
	})
}
func (a *app) resumeConflict(s syncSnapshot, r *syncRecord) {
	d := r.Conflict
	if d.Rename != nil && d.Rename.KeepBoth {
		a.resolveFile(s, r, true)
		return
	}
	gone := d.gone()
	if gone >= 0 && d.Result.Mode == "" {
		// The deletion was chosen before but didn't go through.
		d.Result = d.Left
		if gone == 0 {
			d.Result = d.Right
		}
	}
	if gone >= 0 || d.Left.text() && d.Right.text() {
		c := &mergeEditor{snap: s, record: r, incoming: incomingName(s)}
		a.editConflict(c)
		return
	}
	var actions []menuAction
	_, sides := (&mergeEditor{snap: s, record: r}).sideNames()
	for i, name := range []string{s.Branch, incomingName(s)} {
		sides[i] = strings.TrimPrefix(sides[i], "Use ")
		if name != "" {
			sides[i] = strings.TrimSuffix(sides[i], " · "+name)
		}
	}
	// Name the branch of each side in color, if it is one.
	side := func(icon symbol, label string, i int, run func()) menuAction {
		name := []string{s.Branch, incomingName(s)}[i]
		if name == "" {
			return a.refAction(s, icon, label, run, plain(sides[i]))
		}
		return a.refAction(s, icon, strings.Replace(label, "%s", "%s · %s", 1), run, plain(sides[i]), s.named(name))
	}
	for i, v := range []syncFile{d.Left, d.Right} {
		v := v
		use := func() { d.Result = v; a.resolveFile(s, r, true) }
		if v.Mode == "" {
			actions = append(actions, choice(iconTrash, "Accept deletion", use).risky())
		} else {
			actions = append(actions, side(iconCheck, "Keep %s", i, use).noted(fmt.Sprintf("%d bytes", len(v.Data))))
		}
	}
	title := choice(iconFile, d.Name+" · "+s.Operation, nil)
	if d.Left.Mode != "" && d.Right.Mode != "" {
		actions = append(actions, side(iconUseBoth, "Keep both and save %s separately", 1, func() {
			a.syncInput(title, "New repository path", d.Name+".incoming", func(name string) {
				if err := putVersion(s.Root, name, syncFile{}, d.Right); err != nil {
					a.message(err.Error())
					return
				}
				d.Result = d.Left
				a.resolveFile(s, r, true)
			})
		}).more())
	}
	a.syncMenu(title, actions...)
}
func (a *app) resolveFile(s syncSnapshot, r *syncRecord, stage bool) {
	d := r.Conflict
	if c := a.syncUI.editor; c != nil && c.workspace != nil && c.record == r {
		a.applyWorkspaceConflict(c.workspace, d, stage, "result")
		return
	}
	if d.Stage != "merge" {
		a.runRestore(s, r, true)
		return
	}
	if err := r.save(); err != nil {
		a.message(err.Error())
		return
	}
	label := "Saving " + d.Name
	if stage {
		a.closeMerge()
		a.holdMergeTabs()
		label = "Resolving " + d.Name
	}
	a.syncChange(s, label, true, func(ctx context.Context) error {
		if err := stagedConflict(ctx, s.Root, d, stage); err != nil {
			return err
		}
		if stage {
			r.Conflict = nil
			// Without an operation to continue, the last file ends it.
			if s.Operation == "" && len(r.Items)+len(r.Unfinished)+len(r.Replaced) == 0 {
				if m, err := indexEntries(ctx, s.Root, true); err == nil && len(m) == 0 {
					return r.clear()
				}
			}
		}
		return r.save()
	}, func(err error) {
		if err != nil {
			a.message(err.Error())
			if i := a.findMergeTab(d.Name); i >= 0 {
				a.Tabs[i].diff.asked = false // show it again
			}
			return
		}
		if stage {
			a.notify(iconCheck, "Resolved "+d.Name)
			name := d.Name
			if d.Rename != nil {
				name = d.Rename.Left // stands for all its paths in the list
			}
			a.nextConflictFile(name)
		} else {
			a.notify(iconCheck, "Saved "+d.Name+" · not marked resolved yet")
		}
	})
}

func (a *app) saveCopy(s syncSnapshot, label, path string, v syncFile) menuAction {
	title := choice(iconSave, "Save a copy of "+label, nil)
	save := title.more()
	save.run = func() {
		a.syncInput(title, "New repository path", path, func(name string) {
			a.syncChange(s, "Save copy", true, func(context.Context) error {
				return putVersion(s.Root, name, syncFile{}, v)
			}, nil)
		})
	}
	return save
}

func abortChoice(s syncSnapshot) menuAction {
	return choice(iconClose, "Abort "+s.Operation+" and discard conflict resolutions", nil).risky()
}

// The unfinished work of this project, if there is any.
func (a *app) recoveryRecord(s syncSnapshot) (*syncRecord, bool) {
	a.storeMerge()
	r, e := loadSyncRecord(s.Root)
	if e != nil {
		a.message(e.Error())
		return nil, false
	}
	if r != nil && r.Project != "" && r.Project != a.root {
		a.message("Resume the Git operation in " + r.Project)
		return nil, false
	}
	return r, true
}

func (a *app) recoverMenu(s syncSnapshot) {
	r, ok := a.recoveryRecord(s)
	if !ok {
		return
	}
	var list []menuAction
	// Git may have completed elsewhere. Keep unfinished results available
	// independently of the index, even if its conflict entries are gone.
	var exports []menuAction
	if r != nil {
		export := func(d *conflictDraft, note string) {
			if d == nil || d.Stage != "merge" || d.Result.Mode == "" {
				return
			}
			exports = append(exports, a.saveCopy(s, d.Name+note, d.Name+".resolution", d.Result))
		}
		export(r.Conflict, "")
		for _, d := range r.Unfinished {
			export(d, "")
		}
		for _, d := range r.Replaced {
			export(d, " · earlier result")
		}
	}
	discard := func() {
		a.closeMerge()
		if err := r.clear(); err != nil {
			a.message(err.Error())
			return
		}
		a.syncUI.recovery = false
	}
	if r != nil && len(r.Items) > 0 && s.Operation == "" {
		restore := func() {
			if r.Branch != s.Branch || r.Updated != "" && r.Updated != s.Head {
				a.message("Branch changed · backup retained")
				return
			}
			if r.Updated == "" {
				r.Conflict = nil
				r.Unfinished = nil
				r.Replaced = nil
				r.Updated = s.Head
				r.Phase = "restore"
				if e := r.save(); e != nil {
					a.message(e.Error())
					return
				}
			}
			a.restoreSync(r)
		}
		label, refs := "Restore preserved work on %s", []string{s.current()}
		if s.Branch != "" && s.Head != "" {
			label, refs = label+" @ %s", append(refs, s.Head)
		}
		list = append(list, cancelChoice(), a.refAction(s, iconUndo, label, func() {
			if len(exports) > 0 && r.Updated == "" {
				a.syncConfirm(choice(iconUndo, "Discard unfinished conflict results and restore local work", nil).risky(), restore)
				return
			}
			restore()
		}, refs...))
		title := choice(iconClock, "Resume local work · "+plural(len(r.Items), "file"), nil)
		if r.Stash != "" {
			title = a.refAction(s, iconClock, "%s · stash %s", nil, plain(title.label), r.Stash)
		}
		list = append(list, exports...)
		// The restore refuses once HEAD or a restored layer has changed.
		// Offer everything it has not put back yet, and a way to end it.
		keep := func(name, kind string, v syncFile) {
			if v.Mode != "" {
				list = append(list, a.saveCopy(s, name+" · "+kind, name+"."+kind, v))
			}
		}
		if d := r.Conflict; d != nil && d.Stage != "merge" {
			keep(d.Name, "resolution", d.Result)
		}
		drafts := ""
		for _, v := range r.Items {
			if v.Step < 1 && !v.Index.same(v.Base) {
				keep(v.Path, "staged", v.Index)
			}
			if v.Step < 2 && !v.Disk.same(v.Base) {
				keep(v.Path, "saved", v.Disk)
			}
			if v.HasDraft && v.Step < 4 {
				drafts = " and unsaved drafts"
				if v.Step == 3 {
					v.Draft = v.NewDraft
				}
				keep(v.Path, "draft", v.Draft)
			}
		}
		list = append(list, choice(iconTrash, "Discard preserved work", func() {
			confirm := choice(iconTrash, "Discard preserved work"+drafts, nil)
			if r.Stash != "" {
				confirm = a.refAction(s, iconTrash, "%s · stash %s is kept", nil, plain(confirm.label), r.Stash)
			}
			a.syncConfirm(confirm.risky(), discard)
		}).risky().more())
		a.syncMenu(title, list...)
		return
	}
	if r != nil && r.Conflict != nil {
		list = append(list, choice(iconClock, "Resume "+r.Conflict.Name, func() { a.reopenConflict(s, r) }))
	}
	list = append(list, choice(iconMerge, "Resolve file", func() { a.conflictList(s) }).more())
	if s.Operation != "" {
		if !a.git.conflicts {
			list = append(list, choice(iconCheck, "Continue "+s.Operation, func() { a.finishIntegration(s, r, stepContinue) }))
		}
		if s.Operation != "Merge" && !editStop(s) {
			list = append(list, choice(iconQuickOpen, "Skip This Commit", func() {
				a.syncConfirm(choice(iconQuickOpen, "Leave out the current commit and its conflict resolutions", nil).risky(), func() { a.finishIntegration(s, r, stepSkip) })
			}).more())
		}
		list = append(list, choice(iconClose, "Abort "+s.Operation, func() {
			a.syncConfirm(abortChoice(s), func() { a.finishIntegration(s, r, stepAbort) })
		}).risky().more())
	} else if r != nil && len(r.Items) == 0 {
		list = append(list, choice(iconTrash, "Clear finished review", func() {
			a.syncConfirm(choice(iconTrash, "Discard saved conflict results", nil).risky(), discard)
		}).risky().more())
	}
	title := choice(iconClock, "Local work", nil)
	if s.Operation != "" {
		title.label = s.Operation + " · Local work"
	}
	a.syncMenu(title, append(list, exports...)...)
}

// A rebase that stopped to edit a commit has applied it already. Skipping
// would keep that commit and lose the edits. Git leaves the same mark at a
// conflict in a squash, where skipping works.
func editStop(s syncSnapshot) bool {
	_, err := os.Stat(filepath.Join(s.Dir, "rebase-merge", "amend"))
	if s.Operation != "Rebase" || err != nil {
		return false
	}
	step := lastStep(filepath.Join(s.Dir, "rebase-merge"))
	return len(step) == 0 || !slices.Contains([]string{"squash", "s", "fixup", "f"}, step[0])
}

// Name what is being merged, from the message Git prepared for the commit.
func incomingName(s syncSnapshot) string {
	if s.Dir == "" {
		return ""
	}
	if head := map[string]string{"Cherry-pick": "CHERRY_PICK_HEAD", "Revert": "REVERT_HEAD"}[s.Operation]; head != "" {
		if id, err := os.ReadFile(filepath.Join(s.Dir, head)); err == nil && len(id) >= 7 {
			return string(id[:7])
		}
	}
	if s.Operation != "Merge" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, "MERGE_MSG"))
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(b), "\n")
	if _, rest, ok := strings.Cut(line, "'"); ok && strings.HasPrefix(line, "Merge ") {
		if name, _, ok := strings.Cut(rest, "'"); ok {
			return name
		}
	}
	id, err := os.ReadFile(filepath.Join(s.Dir, "MERGE_HEAD"))
	if err != nil || len(id) < 7 {
		return ""
	}
	return string(id[:7])
}

func (a *app) editConflict(c *mergeEditor) {
	d := c.record.Conflict
	c.field.set(string(d.Result.Data))
	c.field.multiline = true
	if f, ok := a.syncUI.fields[d.Name]; ok && f.text == c.field.text {
		c.field.undo, c.field.redo = f.undo, f.redo
	}
	c.field.at = clamp(d.Cursor, 0, len(c.field.text))
	c.field.anchor = clamp(d.Anchor, 0, len(c.field.text))
	if blocks := c.blocks(); len(blocks) > 0 && d.Cursor == 0 && d.Anchor == 0 && d.Scroll == 0 {
		c.field.at, c.field.anchor, c.start = blocks[0].from, blocks[0].from, true
	}
	a.openMerge(c)
}
