package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type pullPlan struct {
	s                           syncSnapshot
	strategy                    string
	tracked, untracked, blocked []string
	selected                    map[string]bool
	drafts                      map[string]*tab
}

func syncPaths(ctx context.Context, root string, args ...string) ([]string, error) {
	b, e := gitCommand(ctx, root, args...).Output()
	if e != nil {
		return nil, e
	}
	var paths []string
	for _, path := range strings.Split(string(b), "\x00") {
		if path != "" {
			paths = append(paths, filepath.FromSlash(path))
		}
	}
	return paths, nil
}
func touches(paths []string, name string) bool {
	for _, p := range paths {
		if p == name || strings.HasPrefix(p, name+string(filepath.Separator)) || strings.HasPrefix(name, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
func planPull(ctx context.Context, s syncSnapshot, drafts map[string]*tab) (pullPlan, error) {
	p := pullPlan{s: s, drafts: drafts, selected: map[string]bool{}}
	if s.Operation != "" || s.Pull.ID == "" || s.Head == "" || s.Branch == "" {
		return p, errors.New("Check upstream and finish pending operations before pulling")
	}
	base, e := gitRun(ctx, s.Root, "", "merge-base", s.Head, s.Pull.ID)
	if e != nil {
		return p, errors.New("Cannot find a common ancestor")
	}
	if base == s.Pull.ID {
		return p, nil
	}
	p.strategy = "ff"
	if base != s.Head {
		p.strategy = "choose"
	}
	incoming, e := syncPaths(ctx, s.Root, "diff", "--name-only", "--no-renames", "-z", base, s.Pull.ID, "--")
	if e != nil {
		return p, e
	}
	if p.strategy == "choose" {
		local, e := syncPaths(ctx, s.Root, "diff", "--name-only", "--no-renames", "-z", base, s.Head, "--")
		if e != nil {
			return p, e
		}
		incoming = append(incoming, local...)
	}
	for _, args := range [][]string{{"diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD", "--"}, {"diff", "--name-only", "--no-renames", "-z", "--"}} {
		list, e := syncPaths(ctx, s.Root, args...)
		if e != nil {
			return p, e
		}
		p.tracked = append(p.tracked, list...)
	}
	slices.Sort(p.tracked)
	p.tracked = slices.Compact(p.tracked)
	for _, path := range p.tracked {
		if p.strategy != "ff" || touches(incoming, path) {
			p.blocked = append(p.blocked, path)
		}
	}
	for path := range drafts {
		if touches(incoming, path) {
			p.blocked = append(p.blocked, path)
		}
	}
	p.untracked, e = syncPaths(ctx, s.Root, "ls-files", "-z", "--others", "--exclude-standard")
	if e != nil {
		return p, e
	}
	// A file kept on disk after "git rm --cached" is listed as both. Its
	// staged removal is a tracked change.
	p.untracked = slices.DeleteFunc(p.untracked, func(name string) bool { return slices.Contains(p.tracked, name) })
	for _, name := range p.untracked {
		if touches(incoming, name) {
			p.selected[name] = true
			p.blocked = append(p.blocked, name)
		}
	}
	ignored, e := syncPaths(ctx, s.Root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if e != nil {
		return p, e
	}
	for _, path := range ignored {
		if touches(incoming, strings.TrimSuffix(path, string(filepath.Separator))) {
			return p, fmt.Errorf("Move ignored file first · %s", path)
		}
	}
	slices.Sort(p.blocked)
	return p, nil
}
func (a *app) currentDrafts(s syncSnapshot) map[string]*tab {
	result := map[string]*tab{}
	prefix, _ := filepath.Rel(s.Root, a.root)
	for _, t := range a.Tabs {
		if !t.Untitled && t.dirty() {
			result[filepath.Join(prefix, t.Name)] = t
		}
	}
	return result
}
func (a *app) pullCurrent(s syncSnapshot) {
	if s.Operation != "" || a.syncUI.recovery {
		a.recoverMenu(s)
		return
	}
	if s.Pull.Remote == "" {
		a.setSyncTarget(s, false)
		return
	}
	a.fetchSync(s, []string{s.Pull.Remote}, false, func() {
		drafts := a.currentDrafts(s)
		a.syncTask("Checking local work", func(ctx context.Context) (func(), error) {
			next, e := syncRead(ctx, s.Root, s)
			if e != nil {
				return nil, e
			}
			if s.Head != next.Head || s.Branch != next.Branch || s.Pull.name() != next.Pull.name() {
				return nil, errCheckoutMoved
			}
			p, e := planPull(ctx, next, drafts)
			return func() { a.syncUI.snap = next; a.choosePull(p) }, e
		})
	})
}
func (a *app) choosePull(p pullPlan) {
	apply := func(strategy string) {
		p.strategy = strategy
		if len(p.blocked) > 0 {
			a.stashMenu(p)
			return
		}
		a.startPull(p, nil)
	}
	switch p.strategy {
	case "":
		a.message("Already up to date")
	case "ff":
		apply("ff")
	default:
		review := false
		var choose func()
		choose = func() {
			check := "[ ] "
			if review {
				check = "[x] "
			}
			a.syncMenu(fmt.Sprintf("%s and %s diverged", p.s.Branch, p.s.Pull.name()),
				revisionAction{"Cancel", nil},
				revisionAction{check + "Review before committing merge", func() { review = !review; choose() }},
				revisionAction{"Merge " + p.s.Pull.name(), func() {
					if review {
						apply("review")
					} else {
						apply("merge")
					}
				}},
				revisionAction{"Rebase local commits onto " + p.s.Pull.name(), func() { apply("rebase") }},
				revisionAction{"Inspect incoming commits", func() { a.previewSync(p.s, p.s.Pull, true) }},
				revisionAction{"Inspect local commits", func() { a.previewSync(p.s, p.s.Pull, false) }})
		}
		choose()
	}
}
func integrate(ctx context.Context, s syncSnapshot, r *syncRecord) error {
	args := []string{"merge", "--no-autostash", "--no-overwrite-ignore", "--no-edit"}
	switch r.Strategy {
	case "ff":
		args = append(args, "--ff-only")
	case "merge":
		args = append(args, "--no-ff", "-m", "Merge "+s.Pull.name()+" into "+s.Branch)
	case "review":
		args = append(args, "--no-ff", "--no-commit", "-m", "Merge "+s.Pull.name()+" into "+s.Branch)
	case "rebase":
		args = []string{"-c", "rebase.updateRefs=false", "rebase", "--no-autostash"}
	default:
		return errors.New("Unknown pull strategy")
	}
	r.Phase = "integrating"
	if e := r.save(); e != nil {
		return e
	}
	_, err := gitRun(ctx, s.Root, "", append(args, r.Target)...)
	err = recordOutcome(ctx, s, r, err)
	if err != nil && r.Phase == "integrating" && len(r.Items) == 0 {
		// Nothing to resume. The record would only block the next Pull.
		return errors.Join(err, r.clear())
	}
	return err
}
func recordOutcome(ctx context.Context, s syncSnapshot, r *syncRecord, err error) error {
	next, e := syncRead(ctx, s.Root, s)
	if e != nil {
		return e
	}
	if next.Operation != "" {
		r.Phase = "conflicts"
		if e = r.save(); e != nil {
			return e
		}
		if err != nil {
			entries, e := indexEntries(ctx, s.Root, true)
			if e == nil && len(entries) > 0 {
				return nil
			}
		}
		return err
	}
	if err != nil {
		return err
	}
	r.Updated = next.Head
	if len(r.Items) == 0 {
		r.Phase = "" // nothing is left to resolve or restore
		return r.clear()
	}
	r.Phase = "restore"
	return r.save()
}
func (a *app) startPull(p pullPlan, r *syncRecord) {
	s := p.s
	drafts := a.currentDrafts(s)
	project := a.root
	if r == nil {
		r = &syncRecord{Root: s.Root, Project: project, Head: s.Head, Branch: s.Branch, Target: s.Pull.ID, Strategy: p.strategy}
	}
	a.syncChange(s, "Pull", true, func(ctx context.Context) error {
		if old, e := loadSyncRecord(s.Root); e != nil || old != nil {
			return errors.New("Resume pending operation first")
		}
		next, e := syncRead(ctx, s.Root, s)
		if e != nil {
			return e
		}
		if next.Pull != s.Pull {
			return errCheckoutMoved
		}
		recheck, e := planPull(ctx, next, drafts)
		if e != nil {
			return e
		}
		if r.Phase == "preparing" {
			if e := stashBeforePull(ctx, next, r, recheck); e != nil {
				return e
			}
		} else if len(recheck.blocked) > 0 {
			return errors.New("Local work changed · review Pull again")
		}

		return integrate(ctx, s, r)
	}, func(err error) {
		if len(r.Items) > 0 && (r.Stash != "" || r.Phase == "restore" || r.Phase == "conflicts") {
			if e := a.parkDrafts(r); e != nil {
				a.message(e.Error())
				return
			}
		}
		a.afterIntegration(s, r, err)
	})
}
func (a *app) afterIntegration(s syncSnapshot, r *syncRecord, err error) {
	a.syncUI.next = time.Time{}
	if err != nil {
		a.notify(iconWarning, err.Error())
		return
	}

	if r.Phase == "restore" {
		a.restoreSync(r)
		return
	}
	if r.Phase == "conflicts" {
		if a.gitView == nil {
			a.toggleGitView()
		}
		if r.Strategy == "review" {
			raw, _ := os.ReadFile(filepath.Join(s.Dir, "MERGE_MSG"))
			msg, _, _ := strings.Cut(string(raw), "\n#")
			a.commit.set(strings.TrimSpace(msg))
			a.commit.multiline = true
			a.focus = "commit"
		}
		a.message("Review Git changes · resolve conflicts or continue")
		return
	}
	a.notify(iconCheck, "Git operation complete")
}
func (a *app) finishIntegration(s syncSnapshot, r *syncRecord, abort bool) {
	// An open conflict would store its result again after the record is cleared.
	if !a.leaveMerge() {
		return
	}
	a.syncUI.fields = nil
	if r == nil {
		r = &syncRecord{Root: s.Root, Project: a.root, Head: s.Head, Branch: s.Branch}
	}
	a.holdMergeTabs()
	msg, reviewed := a.commit.text, a.git.gitStatus
	a.syncChange(s, s.Operation, true, func(ctx context.Context) error {
		return advanceIntegration(ctx, s, r, abort, msg, reviewed)
	}, func(err error) {
		if err == nil && (r.Strategy == "review" || s.Operation == "Merge" && !abort) && a.commit.text == msg {
			a.commit = commitField{}
		}
		a.afterIntegration(s, r, err)
	})
}

func advanceIntegration(ctx context.Context, s syncSnapshot, r *syncRecord, abort bool, msg string, reviewed gitStatus) error {
	if !abort {
		m, e := indexEntries(ctx, s.Root, true)
		if e != nil {
			return e
		}
		if len(m) > 0 {
			return errors.New("Resolve every conflict before continuing")
		}
	}
	args := []string{"-c", "core.editor=true", strings.ToLower(s.Operation), "--continue"}
	if abort {
		args = []string{strings.ToLower(s.Operation), "--abort"}
	} else if s.Operation == "Merge" {
		if r.Strategy == "review" {
			if err := checkStaged(ctx, s.Root, reviewed); err != nil {
				return err
			}
		}
		if strings.TrimSpace(msg) != "" {
			args = []string{"commit", "-F", "-"}
		}
	}
	_, err := gitRun(ctx, s.Root, msg, args...)
	if err == nil {
		r.Conflict = nil
		r.Unfinished = nil
		r.Replaced = nil
	}
	return recordOutcome(ctx, s, r, err)
}
