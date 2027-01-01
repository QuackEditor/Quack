package main

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// Keep full object IDs through the picker, save and confirmation steps.
// The graph is only a snapshot, never authority to switch to a moved ref.
type checkoutRequest struct {
	head, branch string
	id           string
	ref          historyRef
	keep         string
	leave        bool
}

var (
	errDetachedWork  = errors.New("unreferenced detached commit")
	errCheckoutMoved = errors.New("Branch changed · Refresh history and try again")
)

func (r checkoutRequest) target() string {
	if r.ref.name == "" {
		return r.id[:7]
	}
	return r.ref.name
}

func (r checkoutRequest) run(ctx context.Context, root string) error {
	run := func(args ...string) (string, error) { return gitRun(ctx, root, "", args...) }
	out, err := run("status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind", "--untracked-files=no")
	if err != nil {
		return err
	}
	now := parseGitStatus(out, "")
	if now.head != r.head || now.branch != r.branch {
		return errCheckoutMoved
	}
	args := []string{"switch", "--no-guess", "--no-overwrite-ignore"}
	if r.ref.name != "" {
		refs, err := historyRefs(ctx, root)
		if err != nil {
			return err
		}
		if !slices.Contains(refs[r.id], r.ref) {
			return errCheckoutMoved
		}
	}
	switch {
	case r.ref.track != "":
		if r.ref.track == r.keep {
			return errors.New("Choose a different name for the branch holding your work")
		}
		args = append(args, "--track", "-c", r.ref.track, "--", "refs/remotes/"+r.ref.name)
	case r.ref.name == "" || !r.ref.branch():
		args = append(args, "--detach", "--", r.id)
	default:
		args = append(args, "--", r.ref.name)
	}

	if strings.HasPrefix(r.branch, "HEAD ") && !r.leave {
		// --all would also include HEAD, hiding exactly the work at risk.
		orphan, err := run("rev-list", "--max-count=1", r.head, "--not", r.id, "--glob=refs/*")
		if err != nil {
			return err
		}
		if orphan != "" {
			if r.keep == "" {
				return errDetachedWork
			}
			if _, err := run("check-ref-format", "refs/heads/"+r.keep); err != nil || strings.HasPrefix(r.keep, "-") {
				return errors.New("Invalid branch name")
			}
			// Do not roll this back if Git subsequently refuses the switch.
			if _, err := run("branch", "--no-track", "--", r.keep, r.head); err != nil {
				return err
			}
		}
	}
	_, err = run(args...)
	return err
}

func (a *app) chooseHistory(i, ref int, hash bool) {
	h := a.commits()
	if h == nil || i < 0 || i >= len(h.rows) || h.stale() {
		return
	}
	c := h.rows[i]
	h.selected, a.focus = i, "tree"
	if h.workspaceGraph != nil {
		a.focus = a.commitFocus()
		a.showWorkspacePatch(h.workspaceGraph.repo, "CommitPatch", c.id)
		return
	}
	if h.file != "" {
		if c.file.current {
			a.closeRevision()
			a.openRequestedFile(h.file)
			a.focus = "code"
			return
		}
		if p := a.revision; p == nil || p.commit.id != c.id || !p.historical || p.restore {
			a.openRevision(c, false, true)
			a.focus = "tree"
		}
		return
	}
	a.inspectCommit(c.id, 0, "", 0)
}

func (a *app) checkoutHistory(i, ref int, hash bool) {
	h := a.commits()
	c := h.rows[i]
	r := checkoutRequest{head: h.head, branch: h.branch, id: c.id}
	refs := c.refs
	if ref < 0 {
		// Checking out a commit with just tags is the same without them.
		refs = slices.DeleteFunc(slices.Clone(refs), func(r historyRef) bool { return r.tag })
	}
	if !hash && len(refs) > 0 {
		if ref < 0 && len(refs) > 1 {
			s := syncSnapshot{Branch: h.branch, Refs: map[string]string{}}
			names := make([]string, len(refs))
			for j, b := range refs {
				names[j] = b.full()
				s.Refs[names[j]] = c.id
			}
			a.syncMenu(choice(iconCheckout, "Switch branch", nil), a.refMenu(s, names, nil, func(index int) {
				r.ref = refs[index]
				a.requestCheckout(r)
			})...)
			a.picker.compact = true
			return
		}
		r.ref = refs[max(0, ref)]
	}
	a.requestCheckout(r)
}

func (r checkoutRequest) branchGroup() int {
	if r.ref.tag {
		return 3
	}
	if r.ref.remote {
		return 2
	}
	return 1
}

// Read the same checkout targets as the graph without waiting for any
// history pages. The picker takes focus immediately so typing during the
// read filters branches, and Escape can dismiss it before the refs arrive.
func (a *app) pickBranch() {
	if a.remote != nil || a.git.branch == "" {
		a.message("Git status unavailable")
		return
	}
	root := a.root
	a.showBranchPicker(a.git.gitStatus, "", func(ctx context.Context) ([]gitRef, error) {
		return readRefs(ctx, root)
	}, a.requestCheckout)
}

func (a *app) showBranchPicker(status gitStatus, folder string, read func(context.Context) ([]gitRef, error), pick func(checkoutRequest)) {
	head, branch := status.head, status.branch
	p := a.newMenu(choice(iconCheckout, branchPicker, nil))
	if folder != "" {
		p.title.label = folder + " · " + branchPicker
	}
	p.loadingSync = true
	started := a.syncTask("Reading branches", func(ctx context.Context) (func(), error) {
		list, err := read(ctx)
		dates := make(map[string]int64, len(list))
		for _, r := range list {
			dates[r.id] = r.committed
		}
		refs := groupHistoryRefs(list)
		var targets []checkoutRequest
		for id, names := range refs {
			for _, ref := range names {
				targets = append(targets, checkoutRequest{head: head, branch: branch, id: id, ref: ref})
			}
		}
		sort.Slice(targets, func(i, j int) bool {
			a, b := &targets[i], &targets[j]
			if x, y := a.branchGroup(), b.branchGroup(); x != y {
				return x < y
			}
			if x, y := dates[a.id], dates[b.id]; x != y {
				return x > y
			}
			if a.ref.branch() && a.ref.name != b.ref.name {
				if a.ref.name == branch {
					return true
				}
				if b.ref.name == branch {
					return false
				}
			}
			return a.ref.name < b.ref.name
		})
		return func() {
			if a.picker != p {
				return
			}
			if err != nil {
				a.finishCommands(false)
				a.notify(iconWarning, err.Error())
				return
			}
			p.loadingSync = false
			p.empty = "No matching branches"
			if len(targets) == 0 {
				p.empty = "No branches available"
			}
			s := syncSnapshot{Branch: branch, Refs: map[string]string{}}
			names := make([]string, len(targets))
			for i, t := range targets {
				names[i] = t.ref.full()
				s.Refs[names[i]] = t.id
			}
			now := time.Now().Unix()
			note := func(i int) string {
				switch ref := targets[i].ref; {
				case ref.track != "":
					return "Track remote"
				case ref.branch() && ref.name == branch:
					return "Current"
				}
				return historyAge(now - dates[targets[i].id])
			}
			p.setMenu(a.refMenu(s, names, note, func(i int) { pick(targets[i]) }))
			p.choose = func(i int) { p.menu[i].run() }
			a.filterCommands()
		}, nil
	})
	if started {
		p.cancel = a.syncUI.cancel
		a.showPicker(p)
	}
}

func (a *app) requestCheckout(r checkoutRequest) {
	if a.syncUI.busy != nil || a.syncUI.recovery || a.syncUI.snap.Operation != "" {
		a.message("Finish Git sync or recovery before switching")
		return
	}
	if a.gitJob != nil || a.saving != nil || a.moving != nil || a.trash != nil || a.copying != nil || a.pendingStage != nil || a.macros.replay != nil {
		a.message("Wait for the current operation to finish")
		return
	}
	if a.remote != nil || a.git.branch == "" || r.head != a.git.head || r.branch != a.git.branch {
		a.notify(iconWarning, errCheckoutMoved.Error())
		return
	}
	a.focus = "tree"
	if r.head == r.id && (r.branch == r.ref.name && r.ref.branch() || r.ref.name == "" && strings.HasPrefix(r.branch, "HEAD ")) {
		return
	}
	a.checkout = &r
	if a.hasDrafts() {
		a.dialog, a.focus, a.closeFocus = "switch", "dialog", closeSave
		a.paint = true
		return
	}
	a.notice = ""
	a.runGitJob("Switched to "+r.target(), false, r.run)
}

func (a *app) confirmCheckout(id dialogPart) {
	r := a.checkout
	save := a.dialog == "switch"
	a.checkout, a.dialog, a.focus = nil, "", "tree"
	if save {
		if id == closeSave && a.saveForGit(nil, nil) {
			a.saving.checkout = r
		}
		return
	}
	switch id {
	case closeDiscard:
		r.leave = true
		a.requestCheckout(*r)
	case closeSave:
		title := a.refAction(a.syncUI.snap, iconBranch, "Create a branch at %s and switch", nil, r.head)
		a.syncInput(title, "New branch name", "", func(name string) {
			r.keep = strings.TrimSpace(name)
			if r.keep != "" {
				a.requestCheckout(*r)
			}
		})
	}
}

func (a *app) finishCheckout(err error) {
	if errors.Is(err, errDetachedWork) {
		a.dialog, a.focus, a.closeFocus = "keepBranch", "dialog", closeSave
		a.paint = true
		return
	}
	a.checkout = nil
	a.endComparison()
	a.closeHunk()
	a.checkDisk()
	a.rebuild()
	a.scheduleSearch()
}
