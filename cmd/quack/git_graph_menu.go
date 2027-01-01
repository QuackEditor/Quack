package main

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
)

// The context menu of the commit graph. A commit, a branch and a tag each
// have their own actions. The menus lead to each other, so a click on the
// message still reaches the branches at a commit and the other way around.
type graphMenu struct {
	a *app
	e event
	h *gitHistory
	s syncSnapshot
	c historyCommit
	i int
}

// How many branches and tags a commit's menu lists by itself.
const graphMenuRefs = 4

func (a *app) historyMenu(e event, i int, hit historyHit) {
	h := a.commits()
	if h == nil || h.stale() || i < 0 || i >= len(h.rows) {
		return
	}
	if h.file != "" {
		a.revisionMenu(e, i)
		return
	}
	h.selected, a.focus = i, a.commitFocus()
	m := graphMenu{a, e, h, a.syncUI.snap, h.rows[i], i}
	if g := h.workspaceGraph; g != nil {
		m.s = g.repo.snapshot
	}
	switch {
	case hit.more:
		m.show(m.refs())
	case hit.ref >= 0 && hit.ref < len(m.c.refs):
		m.show(m.ref(hit.ref))
	default:
		m.show(m.commit())
	}
}

func (m graphMenu) show(list []menuAction) { m.a.showRevisionMenu(m.e, list...) }

// The list can load again while a menu is open.
func (m graphMenu) valid() bool {
	if m.a.commits() != m.h || m.h.stale() || m.i >= len(m.h.rows) || m.h.rows[m.i].id != m.c.id {
		m.a.message(errCheckoutMoved.Error())
		return false
	}
	return true
}

// Lead to another menu at the same place.
func (m graphMenu) menu(v menuAction, list func() []menuAction) menuAction {
	v.run = func() {
		if m.valid() {
			m.show(list())
		}
	}
	return v.more()
}

func (m graphMenu) act(icon symbol, label string, run func(), refs ...string) menuAction {
	return m.a.refAction(m.s, icon, label, run, refs...)
}

func (m graphMenu) checkout(ref int, label string, refs ...string) menuAction {
	return m.act(iconCheckout, label, func() {
		if m.valid() {
			m.a.checkoutHistory(m.i, ref, ref < 0)
		}
	}, refs...)
}

// Whether the current branch, or a detached HEAD, is at another commit.
func (m graphMenu) away() bool { return m.s.Head != "" && m.s.Head != m.c.id }

func (m graphMenu) commit() []menuAction {
	if g := m.h.workspaceGraph; g != nil {
		return m.workspaceActions(g.repo, -1)
	}
	a, s, c := m.a, m.s, m.c
	list := section("checkout", m.checkout(-1, "Checkout %s", c.id))
	if s.Root != "" {
		list = append(list, section("checkout", a.branchHere(s, c.id), a.tagHere(s, c.id))...)
	}
	list = append(list, m.commitRefs()...)
	if s.Root != "" {
		list = append(list, m.commitActions()...)
	}
	list = append(list, m.compare(historyTarget{id: c.id}, c.id)...)
	list = append(list, a.copyID(c.id))
	if s.Root != "" {
		list = append(list, choice(iconClipboard, "Copy Message", func() { a.copyCommitMessage(s, c.id) }))
		if len(c.parents) < 2 {
			list = append(list, choice(iconClipboard, "Copy as Patch", func() { a.copyPatch(s, c.id) }))
		}
		if _, repo := s.github(""); repo != "" {
			list = append(list, choice(iconExternal, "Open on GitHub", func() { a.openOnGitHub(s, c.id) }))
		}
	}
	section("copy", list[slices.IndexFunc(list, func(v menuAction) bool { return v.section == "" }):]...)
	return list
}

// What the menu of a commit can do with it and the current branch.
func (m graphMenu) commitActions() (list []menuAction) {
	a, s, c := m.a, m.s, m.c
	if s.Head == "" {
		return nil
	}
	add := func(v menuAction) { list = append(list, v) }
	if c.place != onHead {
		add(m.act(iconCherry, "Cherry-pick %s", func() { a.pickCommit(s, "cherry-pick", c.id) }, c.id))
	}
	if c.place != offHead {
		add(m.act(iconUndo, "Revert %s", func() { a.pickCommit(s, "revert", c.id) }, c.id))
	}
	if s.Branch == "" {
		return section("change", list...)
	}
	if c.place != onHead {
		list = append(list, m.combine(s.clickedRef(c, historyHit{ref: -1}))...)
	}
	if !m.away() {
		add(choice(iconCommit, "Amend Last Commit", a.startAmend))
		add(choice(iconReset, "Undo Last Commit", func() { a.undoCommit(s) }))
	}
	if c.place == onHead && len(c.parents) < 2 {
		add(m.menu(choice(iconPencil, "Edit Commit", nil), m.edit))
	}
	if c.place == onHead {
		add(choice(iconRebase, "Interactive Rebase from Here", func() { a.rebaseFrom(s, c.id) }))
	}
	if m.away() {
		add(m.act(iconReset, "Reset %s to Here", func() { a.resetTo(s, c.id) }, s.current()).more())
	}
	return section("change", list...)
}

// These open the list of an interactive rebase with the step filled in, so
// nothing is rewritten before the user has seen it.
func (m graphMenu) edit() []menuAction {
	step := func(icon symbol, label, action string) menuAction {
		return m.act(icon, label, func() { m.a.rebaseCommit(m.s, m.c.id, action) }, m.c.id)
	}
	list := section("edit", step(iconRename, "Reword %s", "reword"))
	if len(m.c.parents) == 1 {
		list = append(list, section("edit", step(iconMerge, "Squash %s into Its Parent", "squash"))...)
	}
	list = append(list, section("edit", step(iconPencil, "Stop at %s to Change Files", "edit"))...)
	return append(list, section("drop", step(iconTrash, "Drop %s", "drop").risky())...)
}

// Merge a branch or tag into the current branch, or rebase onto it. Without
// one, rebase onto the commit itself.
func (m graphMenu) combine(ref string) (list []menuAction) {
	a, s := m.a, m.s
	if s.Head == "" || s.Branch == "" {
		return nil
	}
	g, onto := commitGoal("rebase", m.c.id), m.c.id
	if ref != "" {
		merge := branchGoal("merge", s, ref)
		list = append(list, m.act(iconMerge, "Merge %s into %s", func() { a.mergeBranch(s, merge) }, ref, s.current()))
		g, onto = branchGoal("rebase", s, ref), ref
	}
	return append(list, m.act(iconRebase, "Rebase %s onto %s", func() { a.rebaseBranch(s, g) }, s.current(), onto))
}

// Compare with the current branch or with a selected commit. The older side
// comes first if one contains the other.
func (m graphMenu) compare(t historyTarget, ref string) (list []menuAction) {
	a, s, c := m.a, m.s, m.c
	if m.away() {
		current := historyTarget{id: s.Head, branch: s.Branch}
		r := historyRange{base: current, target: t}
		if c.place == onHead {
			r = historyRange{base: t, target: current}
		}
		list = append(list, m.act(iconCompare, "Compare with %s", func() {
			if m.valid() {
				a.compareGraph(m.h, r)
			}
		}, s.current()))
		if m.h.workspaceGraph == nil {
			switch c.place {
			case onHead:
				list = append(list, choice(iconClock, "Show Commits Since", func() { a.previewCommits(s, ref, c.id, s.current(), s.Head) }).more())
			case offHead:
				list = append(list, m.act(iconClock, "Show Commits Not in %s", func() { a.previewCommits(s, s.current(), s.Head, ref, c.id) }, s.current()).more())
			}
		}
	}
	return section("compare", append(list, a.compareActions(m.h, t)...)...)
}

func (m graphMenu) commitRefs() []menuAction {
	if len(m.c.refs) > graphMenuRefs {
		return section("refs", m.menu(choice(iconBranch, "Branches and Tags", nil), m.refs))
	}
	return m.refList()
}

// Every branch and tag at the commit, each with a menu of its own.
func (m graphMenu) refList() []menuAction {
	list := make([]menuAction, len(m.c.refs))
	for i, r := range m.c.refs {
		i, icon := i, iconBranch
		if r.remote {
			icon = iconRemote
		} else if r.tag {
			icon = iconTag
		}
		s := m.s
		if s.Root == "" {
			s = syncSnapshot{Branch: m.h.branch, Refs: map[string]string{r.full(): m.c.id}}
		}
		list[i] = m.menu(m.a.refAction(s, icon, "%s", nil, r.full()), func() []menuAction { return m.ref(i) })
	}
	return section("refs", list...)
}

// The badge that stands for the labels without room in the row.
func (m graphMenu) refs() []menuAction {
	var list []menuAction
	if m.h.workspaceGraph == nil && slices.ContainsFunc(m.c.refs, func(r historyRef) bool { return !r.tag }) {
		list = section("checkout", choice(iconCheckout, "Checkout Branch", func() {
			if m.valid() {
				m.a.checkoutHistory(m.i, -1, false)
			}
		}).more())
	}
	if n := len(m.c.refs); n > 3*graphMenuRefs {
		// Too many for a menu without scrolling. The palette can filter them.
		list = append(list, section("refs", choice(iconBranch, "Find Branch or Tag", func() {
			names := make([]string, n)
			for i, r := range m.c.refs {
				names[i] = r.full()
			}
			m.a.syncMenu(m.act(iconBranch, "Branches and tags at %s", nil, m.c.id), m.a.refMenu(m.s, names, nil, func(i int) {
				if m.valid() {
					m.show(m.ref(i))
				}
			})...)
		}).more())...)
	} else {
		list = append(list, m.refList()...)
	}
	return append(list, m.toCommit())
}

func (m graphMenu) toCommit() menuAction {
	return section("commit", m.menu(m.act(iconCommit, "Commit %s", nil, m.c.id), m.commit))[0]
}

// The menu of a branch or tag. Whatever deletes it comes last.
func (m graphMenu) ref(i int) (list []menuAction) {
	if g := m.h.workspaceGraph; g != nil {
		return m.workspaceActions(g.repo, i)
	}
	a, s, r := m.a, m.s, m.c.refs[i]
	ref, name := r.full(), r.name
	current := r.branch() && name == m.h.branch
	if r.track != "" {
		list = section("checkout", m.checkout(i, "Checkout %s as %s", ref, plain(r.track)))
	} else if !current {
		list = section("checkout", m.checkout(i, "Checkout %s", ref))
	}
	// Without a snapshot, or if the branch moved since, only look at it.
	known := s.Root != "" && s.Refs[ref] == m.c.id
	var remove []menuAction
	if known {
		var sync []menuAction
		switch {
		case r.tag:
			tag := a.tagMenu(s, name)
			sync, remove = tag[:len(tag)-1], tag[len(tag)-1:]
		case r.remote:
			sync, remove = m.remoteActions(ref)
		default:
			sync = m.localSync(name)
			remove = a.deleteBranch(s, m.c.id, name)
		}
		list = append(list, section("sync", sync...)...)
		if !current && m.c.place != onHead {
			list = append(list, section("change", m.combine(ref)...)...)
		}
		if s.Branch != "" && m.away() {
			list = append(list, section("change", m.act(iconReset, "Reset %s to %s", func() { a.resetTo(s, m.c.id) }, s.current(), ref).more())...)
		}
		edit := []menuAction{a.branchHere(s, m.c.id)}
		if r.branch() {
			edit = append(edit, a.renameBranch(s, m.c.id, name))
		}
		list = append(list, section("edit", edit...)...)
	}
	list = append(list, m.compare(historyTarget{id: m.c.id, branch: name}, ref)...)
	list = append(list, m.refCopies(r, known)...)
	list = append(list, m.toCommit())
	return append(list, section("delete", remove...)...)
}

func (m graphMenu) refCopies(r historyRef, known bool) (list []menuAction) {
	a, s, ref, name := m.a, m.s, r.full(), r.name
	what := "Branch"
	if r.tag {
		what = "Tag"
	}
	list = append(list, section("copy", choice(iconClipboard, "Copy "+what+" Name", func() {
		a.copyWithNotice(name, "Copied "+name, strings.ToLower(what)+" name")
	}))...)
	if remote, branch := s.splitRemote(ref); known && branch != "" {
		if _, repo := s.github(remote); repo != "" {
			list = append(list, section("copy", choice(iconExternal, "Open on GitHub", func() {
				a.openExternal("https://github.com/" + repo + "/tree/" + escapeRef(branch))
			}))...)
		}
	}
	return list
}

// Bring a local branch and its remote together. The current one goes
// through the same steps as the Pull and Push buttons.
func (m graphMenu) localSync(name string) (list []menuAction) {
	a, s := m.a, m.s
	if len(s.Remotes) == 0 {
		return nil
	}
	ref := "refs/heads/" + name
	pull, push := s.targets(name)
	for _, remote := range s.Remotes {
		target := s.target(remote, name)
		label := "Pull " + remote
		if remote == pull.Remote && pull.Branch != "" {
			target = pull
			if pull.Branch != name {
				label = "Pull from " + pull.name()
			}
		}
		list = append(list, choice(iconArrowDown, label, func() {
			a.pullBranch(s, name, m.c.id, target)
		}))
	}
	if name != s.Branch && pull.ID != "" && pull.ID != m.c.id {
		list = append(list, m.act(iconArrowDown, "Fast-forward to %s", func() { a.forwardBranch(s, name, m.c.id, pull) }, pull.ref()))
	}
	if push.ID == "" {
		list = append(list, m.act(iconUpload, "Publish %s", func() { a.publishBranch(s, name) }, ref).more())
	} else if push.ID != m.c.id {
		list = append(list, m.act(iconArrowUp, "Push to %s", func() { a.reviewPush(pushReview{snapshot: s, target: push, branch: name}) }, push.ref()).more())
	}
	if name == s.Branch {
		list = append(list, choice(iconRemote, "Set Pull Upstream", func() { a.setSyncTarget(s, false) }).more())
	}
	return list
}

func (m graphMenu) remoteActions(ref string) (sync, remove []menuAction) {
	a, s := m.a, m.s
	remote, branch := s.splitRemote(ref)
	if branch == "" {
		return nil, nil
	}
	sync = append(sync, choice(iconDownload, "Fetch "+remote, func() { a.fetchSync(s, []string{remote}, false, nil) }))
	if id := s.Refs["refs/heads/"+branch]; id != "" && branch != s.Branch {
		sync = append(sync, m.act(iconArrowDown, "Pull into %s", func() {
			a.pullBranch(s, branch, id, s.target(remote, branch))
		}, "refs/heads/"+branch))
	}
	if s.Branch != "" && s.Head != "" {
		if s.Pull.ref() != ref {
			sync = append(sync, m.act(iconRemote, "Set as Upstream of %s", func() { a.setUpstream(s, s.Branch, ref) }, s.current()))
		}
		remove = append(remove, m.act(iconTrash, "Delete %s on the Server", func() {
			a.reviewPush(pushReview{snapshot: s, target: s.target(remote, branch), delete: true})
		}, ref).risky().more())
	}
	return sync, remove
}

// The remote and branch of a remote-tracking branch. Both can have slashes.
func (s syncSnapshot) splitRemote(ref string) (remote, branch string) {
	name, ok := strings.CutPrefix(ref, "refs/remotes/")
	if !ok {
		return "", ""
	}
	for _, r := range s.Remotes {
		if b, ok := strings.CutPrefix(name, r+"/"); ok && len(r) > len(remote) {
			remote, branch = r, b
		}
	}
	return remote, branch
}

// The GitHub repository of a remote. Without one, prefer origin.
func (s syncSnapshot) github(remote string) (name, repo string) {
	list := []string{remote}
	if remote == "" {
		list = append([]string{"origin"}, s.Remotes...)
	}
	for _, name := range list {
		for _, addr := range s.remoteURLs(name) {
			if repo := githubRepo(addr); repo != "" {
				return name, repo
			}
		}
	}
	return "", ""
}

func (a *app) openOnGitHub(s syncSnapshot, id string) {
	a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
		repo, err := s.githubWith(ctx, id)
		return func() { a.openExternal("https://github.com/" + repo + "/commit/" + id) }, err
	})
}

// The GitHub repository that has a commit. With a fork, new commits can be
// in only one of them.
func (s syncSnapshot) githubWith(ctx context.Context, id string) (string, error) {
	first, _ := s.github("")
	for _, remote := range append([]string{first}, s.Remotes...) {
		name, repo := s.github(remote)
		if repo == "" {
			continue
		}
		if out, err := gitRun(ctx, s.Root, "", "rev-list", "--max-count=1", id, "--not", "--remotes="+name); err != nil || out == "" {
			return repo, err
		}
	}
	return "", errors.New("Push this commit to " + first + " first")
}

func (a *app) copyCommitMessage(s syncSnapshot, id string) {
	a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
		text, err := commitText(ctx, s.Root, id)
		return func() { a.copyWithNotice(text, "Copied the message of "+id[:7], "commit message") }, err
	})
}

func commitText(ctx context.Context, root, id string) (string, error) {
	return gitRun(ctx, root, "", "log", "-1", "--no-show-signature", "--format=%B", id, "--")
}

func (a *app) copyPatch(s syncSnapshot, id string) {
	a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
		text, err := commitPatch(ctx, s.Root, id)
		return func() { a.copyWithNotice(text, "Copied "+id[:7]+" as a patch", "patch") }, err
	})
}

// A patch that git am and git apply accept, also if the user's own patches
// look different. The signature keeps blank lines at the end of the diff.
func commitPatch(ctx context.Context, root, id string) (string, error) {
	text, err := gitRun(ctx, root, "", "format-patch", "-1", "--stdout", "--no-cover-letter", "--signature=Quack", "--src-prefix=a/", "--dst-prefix=b/", "--binary", "--no-color", "--no-ext-diff", id, "--")
	if err == nil && !strings.Contains(text, "\ndiff --git ") {
		err = errors.New("This commit changes no files")
	}
	return text + "\n", err
}

// Move a branch that isn't checked out to its upstream, without touching
// any files.
func (a *app) forwardBranch(s syncSnapshot, name, id string, t syncTarget) {
	done := "Fast-forwarded " + name + " to " + t.name()
	a.syncChange(s, "Fast-forward "+name, false, func(ctx context.Context) error {
		if err := branchCheck(ctx, s, name, id); err != nil {
			return err
		}
		if id == t.ID || gitCommand(ctx, s.Root, "merge-base", "--is-ancestor", t.ID, id).Run() == nil {
			done = name + " is already up to date"
			return nil
		}
		if _, err := gitRun(ctx, s.Root, "", "merge-base", "--is-ancestor", id, t.ID); err != nil {
			return errors.New(name + " has commits that " + t.name() + " doesn't · nothing changed")
		}
		// Unlike update-ref, this refuses a branch that is in use elsewhere.
		_, err := gitRun(ctx, s.Root, "", "branch", "-f", "--no-track", "--", name, t.ID)
		return err
	}, func(err error) {
		if err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
		a.notify(iconCheck, done)
	})
}

// A branch name as part of a web address. Its slashes stay.
func escapeRef(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
