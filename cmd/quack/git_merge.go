package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Merge or rebase with a branch the user picked. Pull does the same with
// the upstream, so both end up in applyPlan.

func branchGoal(kind string, s syncSnapshot, ref string) gitGoal {
	g := gitGoal{Kind: kind, ID: s.Refs[ref], Ref: ref}
	what := "branch"
	if name, ok := strings.CutPrefix(ref, "refs/remotes/"); ok {
		g.Name, what = name, "remote-tracking branch"
	} else if name, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
		g.Name, what = name, "tag"
	} else {
		g.Name = strings.TrimPrefix(ref, "refs/heads/")
	}
	g.Message = fmt.Sprintf("Merge %s '%s' into %s", what, g.Name, s.Branch)
	return g
}

func commitGoal(kind, id string) gitGoal { return gitGoal{Kind: kind, ID: id, Name: id[:7]} }

// Read the repository again, then find out what the operation involves.
func (a *app) planGoal(s syncSnapshot, g gitGoal, next func(pullPlan, rewrite)) {
	if a.syncUI.recovery || s.Operation != "" {
		a.recoverMenu(s)
		return
	}
	drafts := a.currentDrafts(s)
	a.syncTask("Checking local work", func(ctx context.Context) (func(), error) {
		now, err := syncRead(ctx, s.Root, s)
		if err != nil {
			return nil, err
		}
		if now.Head != s.Head || now.Branch != s.Branch || g.moved(s, now) {
			return nil, errCheckoutMoved
		}
		p, err := planWork(ctx, now, g, drafts)
		if err != nil {
			return nil, err
		}
		var r rewrite
		if g.Kind == "rebase" && p.strategy == "choose" || g.Kind == "reset" {
			r, err = readRewrite(ctx, now, g.ID)
		}
		return func() { a.syncUI.snap = now; next(p, r) }, err
	})
}

// The commits of the current branch that an operation replaces with new ones.
type rewrite struct{ commits, merges, published int }

func readRewrite(ctx context.Context, s syncSnapshot, base string) (r rewrite, err error) {
	count := func(args ...string) (n int) {
		if err != nil {
			return 0
		}
		var out string
		if out, err = gitRun(ctx, s.Root, "", append([]string{"rev-list", "--count"}, args...)...); err == nil {
			n, err = strconv.Atoi(out)
		}
		return n
	}
	span := []string{s.Head}
	if base != "" {
		span = append(span, "^"+base)
	}
	r.commits = count(span...)
	r.merges = count(append([]string{"--merges"}, span...)...)
	r.published = r.commits - count(append(span, "--not", "--remotes")...)
	return r, err
}

// What to know before replacing the commits.
func (r rewrite) warning() string {
	text := ""
	if r.merges > 0 {
		text += " · flattens " + plural(r.merges, "merge")
	}
	if r.published > 0 {
		text += " · " + strconv.Itoa(r.published) + " already pushed"
	}
	return text
}

func (a *app) mergeBranch(s syncSnapshot, g gitGoal) {
	a.planGoal(s, g, func(p pullPlan, _ rewrite) {
		s := p.s
		title := "Merge " + g.Name + " into " + s.Branch
		inspect := revisionAction{"Inspect incoming commits", func() { a.previewCommits(s, s.Branch, s.Head, g.Name, g.ID) }}
		switch p.strategy {
		case "":
			a.message(g.Name + " is already part of " + s.Branch)
		case "ff":
			a.syncMenu(title, revisionAction{"Cancel", nil},
				revisionAction{"Fast-forward " + s.Branch + " to " + g.Name, func() { a.applyPlan(p, "ff") }},
				revisionAction{"Create a merge commit", func() {
					// This writes a commit, so staged work is in its way.
					g.NoFF = true
					a.planGoal(s, g, func(p pullPlan, _ rewrite) { a.applyPlan(p, "merge") })
				}}, inspect)
		default:
			review := false
			var choose func()
			choose = func() {
				check, strategy := "[ ] ", "merge"
				if review {
					check, strategy = "[x] ", "review"
				}
				a.syncMenu(title, revisionAction{"Cancel", nil},
					revisionAction{check + "Review before committing merge", func() { review = !review; choose() }},
					revisionAction{"Merge " + g.Name, func() { a.applyPlan(p, strategy) }}, inspect)
			}
			choose()
		}
	})
}

func (a *app) rebaseBranch(s syncSnapshot, g gitGoal) {
	a.planGoal(s, g, func(p pullPlan, r rewrite) {
		s := p.s
		switch p.strategy {
		case "":
			if s.Head == g.ID {
				a.message(s.Branch + " already starts from " + g.Name)
				return
			}
			a.syncMenu(s.Branch+" already starts from "+g.Name, revisionAction{"Cancel", nil},
				revisionAction{"Edit the commits since " + g.Name, func() { a.rebaseSince(s, g) }})
		case "ff":
			// The branch has no commits of its own to replay.
			a.syncConfirm("Fast-forward "+s.Branch+" to "+g.Name, func() { a.applyPlan(p, "ff") })
		default:
			a.syncMenu("Rebase "+s.Branch+" onto "+g.Name, revisionAction{"Cancel", nil},
				revisionAction{"Rebase " + plural(r.commits, "commit") + r.warning(), func() { a.applyPlan(p, "rebase") }},
				revisionAction{"Interactive rebase", func() { a.rebaseSince(s, g) }},
				revisionAction{"Inspect local commits", func() { a.previewCommits(s, g.Name, g.ID, s.Branch, s.Head) }})
		}
	})
}

// Apply a commit to the current branch, or undo what it did there.
func (a *app) pickCommit(s syncSnapshot, kind, id string) {
	g := commitGoal(kind, id)
	run := func() { a.planGoal(s, g, func(p pullPlan, _ rewrite) { a.applyPlan(p, p.strategy) }) }
	a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
		out, err := gitRun(ctx, s.Root, "", "log", "--no-walk", "--no-show-signature", "--format=%H %s", id+"^@", "--")
		parents := strings.Split(out, "\n")
		if err != nil || len(parents) < 2 {
			return run, err
		}
		// A merge has changes only in comparison with one of its sides.
		return func() {
			names := make([]string, len(parents))
			for i, line := range parents {
				hash, subject, _ := strings.Cut(line, " ")
				names[i] = fmt.Sprintf("Changes since parent %d · %.7s %s", i+1, hash, subject)
			}
			a.choices(g.label()+" merge "+g.Name, names, func(i int) {
				g.Parent = i + 1
				run()
			})
		}, nil
	})
}

// Commands can run before the Git controls have read the repository.
func (a *app) withSnapshot(next func(syncSnapshot)) {
	if a.remote != nil || a.git.branch == "" {
		a.message("Git status unavailable")
		return
	}
	root, old := a.root, a.syncUI.snap
	a.whenSynced(func() {
		a.syncTask("Reading branches", func(ctx context.Context) (func(), error) {
			s, err := syncRead(ctx, root, old)
			return func() { a.syncUI.snap = s; next(s) }, err
		})
	})
}

// Pick one of the other branches, local ones first.
func (a *app) chooseBranch(s syncSnapshot, hint string, pick func(ref string)) {
	var refs, names []string
	for _, prefix := range []string{"refs/heads/", "refs/remotes/"} {
		first := len(refs)
		for ref := range s.Refs {
			if strings.HasPrefix(ref, prefix) && ref != "refs/heads/"+s.Branch {
				refs = append(refs, ref)
			}
		}
		slices.Sort(refs[first:])
		for _, ref := range refs[first:] {
			names = append(names, strings.TrimPrefix(ref, prefix))
		}
	}
	if len(refs) == 0 {
		a.message("No other branches")
		return
	}
	a.choices(hint, names, func(i int) { pick(refs[i]) })
}

func (a *app) pickMerge(s syncSnapshot) {
	a.chooseBranch(s, "Merge into "+s.Branch, func(ref string) { a.mergeBranch(s, branchGoal("merge", s, ref)) })
}

func (a *app) pickRebase(s syncSnapshot) {
	a.chooseBranch(s, "Rebase "+s.Branch+" onto", func(ref string) { a.rebaseBranch(s, branchGoal("rebase", s, ref)) })
}

// The branch a click in the graph stands for. The message of a commit
// stands for the first branch at it, other than the current one. A tag only
// counts when it was clicked itself.
func (s syncSnapshot) clickedRef(c historyCommit, hit historyHit) string {
	refs := c.refs
	if hit.ref >= 0 && hit.ref < len(refs) {
		refs = refs[hit.ref : hit.ref+1]
	}
	for _, r := range refs {
		if r.tag && hit.ref < 0 {
			continue
		}
		if ref := r.full(); ref != "refs/heads/"+s.Branch && s.Refs[ref] == c.id {
			return ref
		}
	}
	return ""
}

// What the graph's menu can do with a commit and the current branch.
func (a *app) integrateActions(s syncSnapshot, c historyCommit, hit historyHit) (list []menuAction) {
	if s.Head == "" {
		return nil
	}
	add := func(icon symbol, label string, run func(), refs ...string) {
		list = append(list, a.refAction(s, icon, label, run, refs...))
	}
	if c.place != onHead {
		add(iconCherry, "Cherry-pick "+c.id[:7], func() { a.pickCommit(s, "cherry-pick", c.id) })
	}
	if c.place != offHead {
		add(iconUndo, "Revert "+c.id[:7], func() { a.pickCommit(s, "revert", c.id) })
	}
	if s.Branch == "" {
		return list
	}
	current := "refs/heads/" + s.Branch
	if c.place == onHead {
		add(iconRebase, "Interactive Rebase from Here", func() { a.rebaseFrom(s, c.id) })
	} else {
		ref := s.clickedRef(c, hit)
		g := commitGoal("rebase", c.id)
		if ref != "" {
			m := branchGoal("merge", s, ref)
			add(iconMerge, "Merge %s into %s", func() { a.mergeBranch(s, m) }, ref, current)
			g = branchGoal("rebase", s, ref)
		}
		if ref != "" {
			add(iconRebase, "Rebase %s onto %s", func() { a.rebaseBranch(s, g) }, current, ref)
		} else {
			add(iconRebase, "Rebase %s onto "+g.Name, func() { a.rebaseBranch(s, g) }, current)
		}
	}
	if c.id == s.Head {
		add(iconReset, "Undo Last Commit", func() { a.undoCommit(s) })
	} else {
		add(iconReset, "Reset %s to Here", func() { a.resetTo(s, c.id) }, current)
	}
	return list
}
