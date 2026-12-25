package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A stash the user made, or one that Pull left behind. Its position in the
// list changes with every new stash, so only the ID says which one it is.
type stashEntry struct {
	id, label, branch string
	untracked         string // commit with the untracked files, if any
	when              int64
}

func readStashes(ctx context.Context, root string) ([]stashEntry, error) {
	out, err := gitRun(ctx, root, "", "stash", "list", "-z", "--no-show-signature", "--format=%H%x09%P%x09%ct%x09%gs")
	if err != nil || out == "" {
		return nil, err
	}
	var list []stashEntry
	for _, line := range strings.Split(strings.Trim(out, "\x00"), "\x00") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			return nil, errors.New("Invalid Git stash list")
		}
		e := stashEntry{id: f[0], label: f[3]}
		e.when, _ = strconv.ParseInt(f[2], 10, 64)
		if parents := strings.Fields(f[1]); len(parents) > 2 {
			e.untracked = parents[2]
		}
		// "On main: message", or "WIP on main: 1234567 subject".
		if where, text, ok := strings.Cut(e.label, ": "); ok {
			if branch, ok := strings.CutPrefix(where, "On "); ok {
				e.branch, e.label = branch, text
			} else if branch, ok := strings.CutPrefix(where, "WIP on "); ok {
				_, subject, _ := strings.Cut(text, " ")
				e.branch, e.label = branch, "After "+subject
			}
		}
		list = append(list, e)
	}
	return list, nil
}

// Find a stash again before removing it. The list belongs to all working
// trees, and any of them can have a paused restore that needs the stash.
func stashRef(ctx context.Context, s syncSnapshot, id string) (string, error) {
	out, err := gitRun(ctx, s.Root, "", "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		root, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		if r, err := loadSyncRecord(filepath.Clean(root)); err != nil {
			return "", err
		} else if r != nil && r.Stash == id {
			return "", errors.New("A paused Git operation needs this stash · resume it first")
		}
	}
	list, err := readStashes(ctx, s.Root)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(list, func(e stashEntry) bool { return e.id == id })
	if i < 0 {
		return "", errors.New("This stash is gone")
	}
	return "stash@{" + strconv.Itoa(i) + "}", nil
}

func dropStash(ctx context.Context, s syncSnapshot, id string) error {
	ref, err := stashRef(ctx, s, id)
	if err != nil {
		return err
	}
	_, err = gitRun(ctx, s.Root, "", "stash", "drop", "-q", ref)
	return err
}

var errStashConflicts = errors.New("Resolve the conflicts · the stash is kept")

// Git stops before touching any file when it can't stage what was staged.
// The files still go back then, all of them unstaged.
func applyStash(ctx context.Context, s syncSnapshot, id string) error {
	conflicts := func() bool {
		m, err := indexEntries(ctx, s.Root, true)
		return err == nil && len(m) > 0
	}
	if conflicts() {
		return errors.New("Resolve the conflicts in your files first")
	}
	_, err := gitRun(ctx, s.Root, "", "stash", "apply", "-q", "--index", id)
	if err != nil && !conflicts() {
		_, err = gitRun(ctx, s.Root, "", "stash", "apply", "-q", id)
	}
	if err != nil && conflicts() {
		return errStashConflicts
	}
	return err
}

// Local work can't move while an operation or a restore is unfinished.
func (a *app) readyToStash(s syncSnapshot) bool {
	if a.syncUI.recovery || s.Operation != "" {
		a.recoverMenu(s)
		return false
	}
	if s.Head == "" {
		a.message("Make a first commit before this")
		return false
	}
	return true
}

func (a *app) stashChanges(s syncSnapshot) {
	if !a.readyToStash(s) {
		return
	}
	a.syncTask("Checking local work", func(ctx context.Context) (func(), error) {
		tracked, err := gitRun(ctx, s.Root, "", "status", "--porcelain", "--untracked-files=no")
		if err != nil {
			return nil, err
		}
		untracked, err := syncPaths(ctx, s.Root, "ls-files", "-z", "--others", "--exclude-standard")
		return func() { a.stashOptions(s, tracked != "", len(untracked)) }, err
	})
}

func (a *app) stashOptions(s syncSnapshot, tracked bool, untracked int) {
	drafts := len(a.currentDrafts(s))
	if !tracked && untracked+drafts == 0 {
		a.message("No local changes to stash")
		return
	}
	all := !tracked && drafts == 0 // nothing else to stash
	var show func()
	show = func() {
		menu := []revisionAction{{"Cancel", nil}}
		if untracked > 0 {
			check := "[ ] "
			if all {
				check = "[x] "
			}
			menu = append(menu, revisionAction{check + "Include " + plural(untracked, "untracked file"), func() { all = !all; show() }})
		}
		verb := "Stash"
		if drafts > 0 {
			verb = "Save " + plural(drafts, "file") + " and stash"
		}
		menu = append(menu, revisionAction{verb, func() { a.saveAndStash(s, "", all) }},
			revisionAction{verb + " with a message", func() {
				a.syncInput("Stash message", "", func(text string) { a.saveAndStash(s, text, all) })
			}})
		a.syncMenu("Stash local changes", menu...)
	}
	show()
}

func (a *app) saveAndStash(s syncSnapshot, message string, untracked bool) {
	push := func() {
		if len(a.currentDrafts(s)) > 0 {
			a.message("Save all files before stashing")
			return
		}
		a.syncChange(s, "Stash", true, func(ctx context.Context) error {
			args := []string{"stash", "push", "-q"}
			if untracked {
				args = append(args, "--include-untracked")
			}
			if message = strings.TrimSpace(message); message != "" {
				args = append(args, "-m", message)
			}
			old, err := stashTip(ctx, s.Root)
			if err != nil {
				return err
			}
			if _, err := gitRun(ctx, s.Root, "", args...); err != nil {
				return err
			}
			if id, err := stashTip(ctx, s.Root); err != nil || id == old {
				return errors.New("No local changes to stash")
			}
			return nil
		}, a.stashed("Stashed local changes"))
	}
	if len(a.currentDrafts(s)) == 0 {
		push()
	} else if a.saveForGit(nil, nil) {
		a.saving.then = push
	}
}

func (a *app) stashed(done string) func(error) {
	return func(err error) {
		a.syncUI.next = time.Time{}
		switch {
		case err == nil:
			a.notify(iconCheck, done)
		case errors.Is(err, errStashConflicts):
			a.git.conflicts = true // the list appears before the next status
			if a.gitView == nil {
				a.toggleGitView()
			}
			a.message(err.Error())
		default:
			a.notify(iconWarning, err.Error())
		}
	}
}

func (a *app) pickStash(s syncSnapshot) {
	a.syncTask("Reading stashes", func(ctx context.Context) (func(), error) {
		list, err := readStashes(ctx, s.Root)
		return func() {
			if len(list) == 0 {
				a.message("No stashes")
				return
			}
			names := make([]string, len(list))
			for i, e := range list {
				names[i] = fmt.Sprintf("%s · %s · %s", e.label, e.branch, historyAge(time.Now().Unix()-e.when))
			}
			a.choices("Stashes", names, func(i int) { a.stashActions(s, list[i]) })
		}, err
	})
}

func (a *app) stashActions(s syncSnapshot, e stashEntry) {
	show := func(id string) func() {
		return func() {
			a.syncHistory(s)
			a.inspectCommit(id, 0, "", 0)
		}
	}
	menu := []revisionAction{
		{"Apply and keep the stash", func() { a.takeStash(s, e, false) }},
		{"Pop · apply and drop the stash", func() { a.takeStash(s, e, true) }},
		{"Inspect", show(e.id)},
	}
	if e.untracked != "" {
		menu = append(menu, revisionAction{"Inspect Untracked Files", show(e.untracked)})
	}
	menu = append(menu, revisionAction{"Create Branch", func() { a.branchStash(s, e) }},
		revisionAction{"Drop", func() {
			a.syncConfirm("Drop "+e.label, func() {
				a.syncChange(s, "Drop stash", false, func(ctx context.Context) error { return dropStash(ctx, s, e.id) }, a.stashed("Dropped stash "+e.id[:7]))
			})
		}})
	a.syncMenu(e.label, menu...)
}

// Files with unsaved edits can't change under them.
func (a *app) stashBlocked(ctx context.Context, s syncSnapshot, e stashEntry, drafts map[string]*tab) error {
	if len(drafts) == 0 {
		return nil
	}
	paths, err := changedPaths(ctx, s.Root, e.id+"^1", e.id)
	if err == nil && e.untracked != "" {
		var more []string
		more, err = syncPaths(ctx, s.Root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", e.untracked)
		paths = append(paths, more...)
	}
	if err != nil {
		return err
	}
	for name := range drafts {
		if touches(paths, name) {
			return fmt.Errorf("Save or close first · %s", name)
		}
	}
	return nil
}

func (a *app) takeStash(s syncSnapshot, e stashEntry, pop bool) {
	if !a.readyToStash(s) {
		return
	}
	drafts, label, done := a.currentDrafts(s), "Apply stash", "Applied "+e.label
	if pop {
		label, done = "Pop stash", "Popped "+e.label
	}
	a.syncChange(s, label, true, func(ctx context.Context) error {
		if err := a.stashBlocked(ctx, s, e, drafts); err != nil {
			return err
		}
		if pop {
			if _, err := stashRef(ctx, s, e.id); err != nil {
				return err
			}
		}
		if err := applyStash(ctx, s, e.id); err != nil || !pop {
			return err
		}
		return dropStash(ctx, s, e.id)
	}, a.stashed(done))
}

// Git starts the branch at the commit the stash was made on, where it
// applies without conflicts, and drops the stash.
func (a *app) branchStash(s syncSnapshot, e stashEntry) {
	if !a.readyToStash(s) {
		return
	}
	a.syncInput("Create branch from stash", "", func(name string) {
		if len(a.currentDrafts(s)) > 0 {
			a.message("Save all files first")
			return
		}
		a.syncChange(s, "Create branch", true, func(ctx context.Context) error {
			if err := checkBranchName(ctx, s.Root, name); err != nil {
				return err
			}
			local, err := gitRun(ctx, s.Root, "", "status", "--porcelain", "--untracked-files=no")
			if err != nil {
				return err
			}
			if local != "" {
				return errors.New("Commit or stash your local changes first")
			}
			ref, err := stashRef(ctx, s, e.id)
			if err != nil {
				return err
			}
			_, err = gitRun(ctx, s.Root, "", "stash", "branch", name, ref)
			return err
		}, a.stashed("Created "+name+" from "+e.label))
	})
}
