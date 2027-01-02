package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type pullPlan struct {
	s                           syncSnapshot
	goal                        gitGoal
	strategy                    string
	tracked, untracked, blocked []string
	selected                    map[string]bool
	drafts                      map[string]*tab
	ignored                     error // a file in the way of a reset, unless it leaves files alone
}

func syncPaths(ctx context.Context, root string, args ...string) ([]string, error) {
	b, e := gitCommand(ctx, root, args...).Output()
	if e != nil {
		return nil, e
	}
	var paths []string
	for path := range strings.SplitSeq(string(b), "\x00") {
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
	return planWork(ctx, s, pullGoal(s), drafts)
}

// Find the files an operation can write and the local work in its way.
func planWork(ctx context.Context, s syncSnapshot, g gitGoal, drafts map[string]*tab) (pullPlan, error) {
	p := pullPlan{s: s, goal: g, drafts: drafts, selected: map[string]bool{}}
	if e := g.check(s); e != nil {
		return p, e
	}
	incoming, strategy, e := g.changes(ctx, s)
	p.strategy = strategy
	if e != nil || strategy == "" {
		return p, e
	}
	for i, args := range [][]string{{"diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD", "--"}, {"diff", "--name-only", "--no-renames", "-z", "--"}} {
		list, e := syncPaths(ctx, s.Root, args...)
		if e != nil {
			return p, e
		}
		p.tracked = append(p.tracked, list...)
		if i == 0 && g.picks() {
			p.blocked = append(p.blocked, list...) // Git wants an empty index
		}
	}
	slices.Sort(p.tracked)
	p.tracked = slices.Compact(p.tracked)
	for _, path := range p.tracked {
		if p.strategy != "ff" && !g.picks() || touches(incoming, path) {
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
	if e := checkIgnored(ctx, s.Root, incoming); e != nil {
		if g.Kind != "reset" {
			return p, e
		}
		p.ignored = e
	}
	slices.Sort(p.blocked)
	p.blocked = slices.Compact(p.blocked)
	return p, nil
}

// Git overwrites ignored files without asking.
func checkIgnored(ctx context.Context, root string, incoming []string) error {
	ignored, err := syncPaths(ctx, root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return err
	}
	for _, path := range ignored {
		name, folder := strings.CutSuffix(path, string(filepath.Separator))
		if !touches(incoming, name) {
			continue
		}
		for _, p := range incoming {
			if folder && strings.HasPrefix(p, path) {
				// Other files in the folder are not in the way.
				if _, err := os.Lstat(filepath.Join(root, p)); errors.Is(err, os.ErrNotExist) {
					continue
				}
			} else if !touches([]string{p}, name) {
				continue
			}
			return fmt.Errorf("Move ignored file first · %s", path)
		}
	}
	return nil
}
func (a *app) currentDrafts(s syncSnapshot) map[string]*tab {
	if a.workspace != nil {
		return a.workspaceDrafts(s)
	}
	result := map[string]*tab{}
	prefix, _ := filepath.Rel(s.Root, a.root)
	for _, t := range a.Tabs {
		if !t.Untitled && t.dirty() {
			result[filepath.Join(prefix, t.Name)] = t
		}
	}
	return result
}

// Fetch the exact source even if the tracking ref is missing or stale.
// An explicit pull never changes the configured upstream.
func (a *app) pullBranch(s syncSnapshot, name, id string, target syncTarget) {
	if name == s.Branch && (s.Operation != "" || a.syncUI.recovery) {
		a.recoverMenu(s)
		return
	}
	prompts := make(chan authPrompt, 1)
	progress := make(chan string, 1)
	a.syncTransfer(s, "Pull "+name+" from "+target.name(), prompts, progress, func(ctx context.Context) error {
		if err := branchCheck(ctx, s, name, id); err != nil {
			return err
		}
		spec := "+refs/heads/" + target.Branch + ":" + target.ref()
		_, err := transferProgress(ctx, s, target.Remote, prompts, progress, "fetch", "--progress", "--no-recurse-submodules", "--no-tags", "--refmap=", "--", target.Remote, spec)
		if err != nil {
			return err
		}
		target.ID, err = gitRun(ctx, s.Root, "", "rev-parse", "--verify", target.ref())
		return err
	}, func(err error) {
		if err != nil {
			a.notify(iconWarning, err.Error())
		} else if name != s.Branch {
			a.forwardBranch(s, name, id, target)
		} else {
			a.planCurrentPull(s, target)
		}
	})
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
		a.planCurrentPull(s, syncTarget{})
	})
}

func (a *app) planCurrentPull(s syncSnapshot, target syncTarget) {
	drafts := a.currentDrafts(s)
	a.syncTask("Checking local work", func(ctx context.Context) (func(), error) {
		next, e := syncRead(ctx, s.Root, s)
		if e != nil {
			return nil, e
		}
		if s.Head != next.Head || s.Branch != next.Branch || s.Pull.name() != next.Pull.name() {
			return nil, errCheckoutMoved
		}
		goal := pullGoal(next)
		if target.Remote != "" {
			goal = gitGoal{Kind: "pull", ID: target.ID, Name: target.name(), Ref: target.ref()}
			if goal.moved(s, next) {
				return nil, errCheckoutMoved
			}
		}
		p, e := planWork(ctx, next, goal, drafts)
		return func() {
			if a.workspace != nil {
				a.applyWorkspacePull(p)
				return
			}
			a.syncUI.snap = next
			a.choosePull(p)
		}, e
	})
}
func (a *app) choosePull(p pullPlan) {
	switch p.strategy {
	case "":
		a.message("Already up to date")
	case "ff":
		a.applyPlan(p, "ff")
	default:
		review := false
		var choose func()
		choose = func() {
			s, upstream := p.s, p.goal.ref()
			target := s.target(s.splitRemote(upstream))
			a.syncMenu(a.refAction(s, iconBranch, "%s and %s diverged", nil, s.current(), upstream), cancelChoice(),
				checkChoice(review, "Review before committing merge", func() { review = !review; choose() }),
				a.refAction(s, iconMerge, "Merge %s", func() {
					if review {
						a.applyPlan(p, "review")
					} else {
						a.applyPlan(p, "merge")
					}
				}, upstream),
				a.refAction(s, iconRebase, "Rebase local commits onto %s", func() { a.applyPlan(p, "rebase") }, upstream),
				choice(iconArrowDown, "Inspect incoming commits", func() { a.previewSync(s, target, true) }).more(),
				choice(iconArrowUp, "Inspect local commits", func() { a.previewSync(s, target, false) }).more())
		}
		choose()
	}
}

// Start right away, or offer to set local work aside first.
func (a *app) applyPlan(p pullPlan, strategy string) {
	p.strategy = strategy
	if len(p.blocked) > 0 {
		a.stashMenu(p)
		return
	}
	a.startPull(p, nil)
}
func integrate(ctx context.Context, s syncSnapshot, r *syncRecord) error {
	msg := r.Goal.Message
	if msg == "" {
		source := s.Pull.name()
		if r.Goal.Kind == "pull" && r.Goal.Name != "" {
			source = r.Goal.Name
		}
		msg = "Merge " + source + " into " + s.Branch
	}
	args := []string{"merge", "--no-autostash", "--no-overwrite-ignore", "--no-edit"}
	switch r.Strategy {
	case "ff":
		args = append(args, "--ff-only")
	case "merge":
		args = append(args, "--no-ff", "-m", msg)
	case "review":
		args = append(args, "--no-ff", "--no-commit", "-m", msg)
	case "rebase":
		args = []string{"rebase", "--no-autostash", "--no-rebase-merges"}
	case "interactive":
		args = r.Goal.rebaseArgs()
	case "cherry-pick", "revert":
		args = []string{r.Strategy}
		if r.Strategy == "revert" {
			args = append(args, "--no-edit")
		}
		if n := r.Goal.Parent; n > 0 {
			args = append(args, "-m", strconv.Itoa(n))
		}
	default:
		return errors.New("Unknown Git operation")
	}
	if r.Goal.Comment == "" && (r.Strategy == "rebase" || r.Goal.picks()) {
		// Continuing after a conflict cleans up the message.
		span := []string{"--no-walk", r.Target}
		if r.Strategy == "rebase" {
			span = []string{r.Target + "..HEAD"}
		}
		text, e := gitRun(ctx, s.Root, "", append([]string{"log", "--no-show-signature", "--format=%B"}, span...)...)
		if e != nil {
			return e
		}
		if c := commentChar([]string{text}); c != "#" {
			r.Goal.Comment = c // otherwise the user's own setting is fine
		}
	}
	r.Phase = "integrating"
	if e := r.save(); e != nil {
		return e
	}
	if r.Strategy != "interactive" {
		args = append(args, r.Target)
	}
	_, err := r.Goal.run(ctx, s.Root, "", args...)
	err = recordOutcome(ctx, s, r, err)
	if err != nil && r.Phase == "integrating" && len(r.Items) == 0 {
		// Nothing to resume. The record would only block the next Pull.
		return errors.Join(err, r.clear())
	}
	return err
}

// A picked commit can turn out to be part of the branch already.
var errNoChanges = errors.New("This commit changes nothing here")

func recordOutcome(ctx context.Context, s syncSnapshot, r *syncRecord, err error) error {
	ctx = context.WithoutCancel(ctx) // closing the window can have stopped Git partway
	next, e := syncRead(ctx, s.Root, s)
	if e != nil {
		return e
	}
	if next.Operation != "" {
		r.Phase, r.editing = "conflicts", err == nil && next.Operation == "Rebase"
		if e = r.save(); e != nil {
			return e
		}
		if err != nil {
			entries, e := indexEntries(ctx, s.Root, true)
			if e == nil && len(entries) > 0 {
				return nil
			}
			if e == nil && (next.Operation == "Cherry-pick" || next.Operation == "Revert") {
				if _, e = gitRun(ctx, s.Root, "", "diff", "--cached", "--quiet", "--"); e == nil {
					return errNoChanges
				}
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

// Recheck under the writer lock, after any review or credential prompts.
func (p pullPlan) recheck(ctx context.Context, drafts map[string]*tab) (pullPlan, error) {
	s := p.s
	if old, e := loadSyncRecord(s.Root); e != nil || old != nil {
		return pullPlan{}, errors.New("Resume pending operation first")
	}
	next, e := syncRead(ctx, s.Root, s)
	if e != nil {
		return pullPlan{}, e
	}
	if next.Head != s.Head || next.Branch != s.Branch || p.goal.moved(s, next) {
		return pullPlan{}, errCheckoutMoved
	}
	return planWork(ctx, next, p.goal, drafts)
}

func (a *app) startPull(p pullPlan, r *syncRecord) {
	s := p.s
	drafts := a.currentDrafts(s)
	project := a.root
	if r == nil {
		r = &syncRecord{Root: s.Root, Project: project, Head: s.Head, Branch: s.Branch, Target: p.goal.ID, Strategy: p.strategy, Goal: p.goal}
	}
	a.syncChange(s, p.goal.label(), true, func(ctx context.Context) error {
		recheck, e := p.recheck(ctx, drafts)
		if e != nil {
			return e
		}
		if r.Phase == "preparing" {
			if e := stashBeforePull(ctx, recheck.s, r, recheck); e != nil {
				return e
			}
		} else if len(recheck.blocked) > 0 {
			return errors.New("Local work changed · review " + p.goal.label() + " again")
		}

		return integrate(ctx, s, r)
	}, func(err error) {
		if len(r.Items) > 0 && (r.Stash != "" || r.Phase == "restore" || r.Phase == "conflicts") {
			if e := a.parkDrafts(r); e != nil {
				a.message(e.Error())
				return
			}
		}
		a.afterIntegration(s, r, err, r.Goal.done(s))
	})
}
func (a *app) afterIntegration(s syncSnapshot, r *syncRecord, err error, done string) {
	if r.Strategy == "interactive" && (err == nil || errors.Is(err, errNoChanges)) {
		a.closeRebase()
	}
	a.syncUI.next = time.Time{}
	if errors.Is(err, errNoChanges) {
		a.withSnapshot(func(s syncSnapshot) {
			if s.Operation == "" {
				return
			}
			a.syncMenu(choice(iconInfo, err.Error(), nil),
				choice(iconQuickOpen, "Skip This Commit", func() { a.finishIntegration(s, r, stepSkip) }),
				choice(iconClose, "Abort "+s.Operation, func() { a.finishIntegration(s, r, stepAbort) }).risky())
		})
		return
	}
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
		if r.editing {
			a.message("Stopped to edit a commit · stage your changes, then continue")
			return
		}
		a.message("Review Git changes · resolve conflicts or continue")
		return
	}
	a.notify(iconCheck, done)
}

// What to do with an operation that stopped partway.
type gitStep int

const (
	stepContinue gitStep = iota
	stepAbort
	stepSkip // leave out the commit it stopped at
)

func (a *app) finishIntegration(s syncSnapshot, r *syncRecord, step gitStep) {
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
		return advanceIntegration(ctx, s, r, step, msg, reviewed)
	}, func(err error) {
		if err == nil && (r.Strategy == "review" || s.Operation == "Merge" && step == stepContinue) && a.commit.text == msg {
			a.commit = commitField{}
		}
		done := s.Operation + " complete"
		if step == stepAbort {
			done = s.Operation + " aborted"
		}
		a.afterIntegration(s, r, err, done)
	})
}

func advanceIntegration(ctx context.Context, s syncSnapshot, r *syncRecord, step gitStep, msg string, reviewed gitStatus) error {
	if step == stepContinue {
		m, e := indexEntries(ctx, s.Root, true)
		if e != nil {
			return e
		}
		if len(m) > 0 {
			return errors.New("Resolve every conflict before continuing")
		}
	}
	args := []string{strings.ToLower(s.Operation), "--continue"}
	if step == stepAbort {
		args = []string{strings.ToLower(s.Operation), "--abort"}
	} else if step == stepSkip {
		args = []string{strings.ToLower(s.Operation), "--skip"}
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
	_, err := r.Goal.run(ctx, s.Root, msg, args...)
	if err == nil {
		r.Conflict = nil
		r.Unfinished = nil
		r.Replaced = nil
	}
	return recordOutcome(ctx, s, r, err)
}
