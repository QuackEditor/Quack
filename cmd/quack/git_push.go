package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type pushReview struct {
	progress             chan string
	files                commitDetails
	snapshot             syncSnapshot
	target               syncTarget
	url                  string
	outgoing, removed    []string
	delete, force, track bool
}

func (p *pushReview) prepare(ctx context.Context) error {
	s, t := p.snapshot, p.target
	if !slices.Contains(s.Remotes, t.Remote) || s.Head == "" || s.Branch == "" || t.Branch == "" || strings.HasPrefix(t.Branch, "-") {
		return errors.New("Select a local branch and a remote destination")
	}
	if _, err := gitRun(ctx, s.Root, "", "check-ref-format", "refs/heads/"+t.Branch); err != nil {
		return errors.New("Invalid destination branch")
	}
	addr, e := gitRun(ctx, s.Root, "", "remote", "get-url", "--push", "--all", "--", t.Remote)
	if e != nil {
		return errors.New("Check the remote URL")
	}
	if e = checkRemoteURL(addr); e != nil {
		return e
	}
	p.url = addr
	if p.delete && t.ID == "" {
		return errors.New("Fetch the remote before deleting")
	}
	list := func(id, base string) ([]string, error) {
		args := []string{"log", "--no-show-signature", "--format=%H %s", id}
		if base != "" {
			args = append(args, "^"+base)
		} else {
			args = append(args, "--not", "--remotes="+t.Remote)
		}
		out, e := gitRun(ctx, s.Root, "", append(args, "--")...)
		if out == "" {
			return nil, e
		}
		return strings.Split(out, "\n"), e
	}
	if !p.delete {
		from := t.ID
		if from == "" {
			from, e = gitRun(ctx, s.Root, "", "hash-object", "-t", "tree", "--stdin")
			if e != nil {
				return e
			}
		}
		p.files = commitDetails{id: s.Head, left: t.name(), right: s.Branch, byline: "Push preview", message: t.name() + " → " + s.Branch}
		if e = p.files.loadChanges(ctx, s.Root, []string{from, s.Head}); e != nil {
			return e
		}
		p.outgoing, e = list(s.Head, t.ID)
		if e != nil {
			return e
		}
	}
	if t.ID != "" {
		p.removed, e = list(t.ID, s.Head)
	}
	return e
}
func (p pushReview) send(ctx context.Context, prompts chan authPrompt) error {
	s, t := p.snapshot, p.target
	current, e := syncRead(ctx, s.Root, s)
	if e != nil {
		return e
	}
	if current.Head != s.Head || current.Branch != s.Branch || current.Refs[t.ref()] != t.ID || (!p.delete && t.ID != "" && current.Push != s.Push) {
		return errCheckoutMoved
	}
	addr, e := gitRun(ctx, s.Root, "", "remote", "get-url", "--push", "--all", "--", t.Remote)
	if e != nil || addr != p.url {
		return errors.New("Remote address changed · review again")
	}
	if !p.force && !p.delete && t.ID != "" {
		if _, e = gitRun(ctx, s.Root, "", "merge-base", "--is-ancestor", t.ID, s.Head); e != nil {
			return errors.New("Remote has other commits · fetch and compare first")
		}
	}
	ref := "refs/heads/" + t.Branch
	src := s.Head
	if p.delete {
		src = ""
	}
	// Always bind a reviewed update to its expected server ID. A normal push
	// additionally requires the ancestry check above. Empty ID means create.
	receipt := p.receipt()
	if e := receipt.record(s); e != nil {
		return e
	}
	_, e = transferProgress(ctx, s, t.Remote, prompts, p.progress, "push", "--progress", "--no-follow-tags", "--recurse-submodules=no", "--force-with-lease="+ref+":"+t.ID, "--", t.Remote, src+":"+ref)
	if e != nil {
		return e
	}
	if e = receipt.clear(s); e != nil {
		return e
	}
	if p.track && !p.delete {
		_, e = gitRun(ctx, s.Root, "", "branch", "--set-upstream-to="+t.ref(), "--", s.Branch)
		if e != nil {
			return errors.New("Branch published · set upstream manually")
		}
	}
	return nil
}
func (a *app) reviewPush(p pushReview) {
	a.syncTask("Reading outgoing changes", func(ctx context.Context) (func(), error) {
		if r, e := readReceipt(p.snapshot); e != nil {
			return nil, e
		} else if r != nil {
			return func() {
				a.syncMenu("Check previous Push first", revisionAction{"Cancel", nil}, a.verifyAction(p.snapshot, *r))
			}, nil
		}
		e := p.prepare(ctx)
		return func() { a.showPush(p) }, e
	})
}
func (a *app) showPush(p pushReview) {
	s, t := p.snapshot, p.target
	word := "commits"
	if len(p.outgoing) == 1 {
		word = "commit"
	}
	label := fmt.Sprintf("Push %d %s to %s", len(p.outgoing), word, t.name())
	if p.delete {
		label = "Delete " + t.name()
	} else if p.force {
		label = "Force Push with Lease · " + t.name()
	} else if t.ID == "" {
		label = "Publish " + s.Branch + " → " + t.name()
	}
	actions := []revisionAction{{"Cancel", nil}}
	compare := revisionAction{"Compare tips · " + t.name() + " → " + s.Branch, func() {
		a.syncHistory(s)
		a.compareHistory(historyRange{base: historyTarget{id: t.ID, branch: t.name()}, target: historyTarget{id: s.Head, branch: s.Branch}, tips: true}, "")
	}}
	if !p.delete {
		actions = append(actions, revisionAction{fmt.Sprintf("Changed files · %d", len(p.files.paths)), func() {
			a.syncHistory(s)
			a.beginInspection("", 0, func(context.Context, string) (commitDetails, error) { return p.files, nil })
		}})
	} else if t.ID != "" {
		actions = append(actions, compare)
	}
	for i, group := range [][]string{p.removed, p.outgoing} {
		for _, line := range group {
			id, msg, _ := strings.Cut(line, " ")
			if len(id) < 7 {
				continue
			}
			actions = append(actions, revisionAction{[]string{"Remote only · ", "Outgoing · "}[i] + id[:7] + " " + msg, func() { a.syncHistory(s); a.inspectCommit(id, 0, "", 0) }})
		}
	}
	run := func() {
		prompts := make(chan authPrompt, 1)
		a.syncUI.prompts = prompts
		p.progress = make(chan string, 1)
		a.syncUI.progress = p.progress
		a.syncChange(s, label, false, func(ctx context.Context) error { return p.send(ctx, prompts) }, func(err error) {
			if err != nil {
				items := []revisionAction{{"Close", nil}}
				if r, e := readReceipt(s); e == nil && r != nil {
					items = append(items, a.verifyAction(s, *r))
				}
				items = append(items, revisionAction{"Fetch " + t.Remote, func() { a.fetchSync(s, []string{t.Remote}, false, nil) }})
				if t.ID != "" {
					items = append(items, compare)
				}
				a.syncMenu(t.name()+" · "+err.Error(), items...)
				return
			}
			a.notify(iconCheck, label+" complete")
		})
	}
	if len(p.removed) > 0 && !p.force && !p.delete {
		actions = append(actions, revisionAction{"Remote has other commits · Fetch " + t.Remote, func() { a.fetchSync(s, []string{t.Remote}, false, nil) }})
	} else if p.delete || p.force {
		actions = append(actions, revisionAction{label + "…", func() { a.confirmName(label, t.Branch, run) }})
	} else if t.ID != s.Head {
		actions = append(actions, revisionAction{label, func() { a.syncConfirm(label, run) }})
	}
	a.syncMenu(s.Branch+" → "+t.name()+" · review", actions...)
}
func (a *app) publishBranch(s syncSnapshot) {
	a.chooseRemote(s, "Publish "+s.Branch, func(remote string) {
		a.syncInput("Destination branch", s.Branch, func(branch string) {
			t := s.target(remote, branch)
			if t.ID != "" {
				a.message("Branch already exists · choose Set Push Destination")
				return
			}
			a.syncMenu("Tracking", revisionAction{"Publish and set upstream", func() { a.reviewPush(pushReview{snapshot: s, target: t, track: true}) }}, revisionAction{"Publish and keep current upstream", func() { a.reviewPush(pushReview{snapshot: s, target: t}) }})
		})
	})
}
func (a *app) pushCurrent(s syncSnapshot) {
	if s.Push.ID == "" {
		a.publishBranch(s)
		return
	}
	a.reviewPush(pushReview{snapshot: s, target: s.Push})
}
func (a *app) verifyAction(s syncSnapshot, r pushReceipt) revisionAction {
	return revisionAction{"Check Push to " + r.Remote + "/" + r.Branch, func() { a.checkPush(s, r) }}
}
func (a *app) pushActions(s syncSnapshot) []revisionAction {
	result := []revisionAction{{"Publish Branch…", func() { a.publishBranch(s) }}}
	if r, e := readReceipt(s); e == nil && r != nil {
		result = append(result, a.verifyAction(s, *r))
	}
	if s.Push.ID != "" {
		result = append(result, revisionAction{"Force Push with Lease…", func() { a.reviewPush(pushReview{snapshot: s, target: s.Push, force: true}) }})
	}
	result = append(result, revisionAction{"Delete Remote Branch…", func() {
		a.chooseRemote(s, "Delete on remote", func(remote string) {
			prefix := "refs/remotes/" + remote + "/"
			var names []string
			for k := range s.Refs {
				if strings.HasPrefix(k, prefix) {
					names = append(names, strings.TrimPrefix(k, prefix))
				}
			}
			slices.Sort(names)
			a.choices("Delete on "+remote, names, func(i int) { a.reviewPush(pushReview{snapshot: s, target: s.target(remote, names[i]), delete: true}) })
		})
	}})
	return result
}
