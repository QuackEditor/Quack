package main

import (
	"context"
	"errors"
	"slices"
	"strings"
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
	case r.ref.name == "" || r.ref.remote:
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
	h := a.history
	if h == nil || i < 0 || i >= len(h.rows) || h.refresh {
		return
	}
	c := h.rows[i]
	h.selected, a.focus = i, "tree"
	if h.file != "" {
		if p := a.revision; p == nil || p.commit.id != c.id || p.right || p.restore {
			a.previewRevision(c, false)
			a.focus = "tree"
		}
		return
	}
	a.inspectCommit(c.id, 0, "", 0)
}

func (a *app) checkoutHistory(i, ref int, hash bool) {
	h := a.history
	c := h.rows[i]
	r := checkoutRequest{head: h.head, branch: h.branch, id: c.id}
	if !hash && len(c.refs) > 0 {
		if ref < 0 && len(c.refs) > 1 {
			names := make([]string, len(c.refs))
			for j, b := range c.refs {
				names[j] = b.name
			}
			a.choices("Switch branch", names, func(index int) {
				r.ref = c.refs[index]
				a.requestCheckout(r)
			})
			a.picker.compact = true
			return
		}
		r.ref = c.refs[max(0, ref)]
	}
	a.requestCheckout(r)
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
	if a.history == nil || r.head != a.git.head || r.branch != a.git.branch {
		a.notify(iconWarning, errCheckoutMoved.Error())
		return
	}
	a.focus = "tree"
	if r.head == r.id && (r.branch == r.ref.name && !r.ref.remote || r.ref.name == "" && strings.HasPrefix(r.branch, "HEAD ")) {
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
		if id == closeSave && a.saveTab(nil) {
			a.saving.checkout = r
		}
		return
	}
	switch id {
	case closeDiscard:
		r.leave = true
		a.requestCheckout(*r)
	case closeSave:
		a.showPicker(&commandPalette{focus: "tree", hint: "New branch name", submit: func(name string) {
			r.keep = strings.TrimSpace(name)
			if r.keep != "" {
				a.requestCheckout(*r)
			}
		}})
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
