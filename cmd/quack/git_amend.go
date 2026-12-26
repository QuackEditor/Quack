package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// While Amend is on, the commit field has the message of the last commit.
// The one it held before waits here.
type amendState struct {
	Head    string // the commit that Amend was switched on for
	Message string
	Draft   string `json:",omitempty"`
	Pushed  bool   `json:",omitempty"` // and the user wants to amend it anyway
}

func (a *app) amending() bool {
	return a.amend.Head != "" && a.amend.Head == a.git.head && a.syncUI.snap.Operation == ""
}

func (a *app) canAmend() bool {
	return a.gitView != nil && a.git.head != "" && !a.git.conflicts && a.syncUI.snap.Operation == ""
}

func (a *app) setMessage(text string) {
	a.commit = commitField{}
	a.commit.restore(text)
	a.commit.multiline = true
}

func (a *app) stopAmend() {
	if a.amend.Head == "" {
		return
	}
	a.setMessage(a.amend.Draft)
	a.amend, a.paint = amendState{}, true
}

// Another commit on the branch or an operation like a merge ends Amend, so
// that it can't change a commit the user hasn't seen. Don't throw away a message that was edited.
func (a *app) checkAmend() {
	if a.amend.Head == "" || a.git.head == "" || a.amending() || a.gitJob != nil {
		return
	}
	if a.commit.text == a.amend.Message || a.commit.text == "" {
		a.stopAmend()
		return
	}
	a.setMessage(joinMessages(a.commit.text, a.amend.Draft))
	a.amend = amendState{}
	a.message("The branch changed · Amend is off")
}

func joinMessages(texts ...string) string {
	texts = slices.DeleteFunc(texts, func(s string) bool { return strings.TrimSpace(s) == "" })
	return strings.Join(texts, "\n\n")
}

type lastCommit struct {
	parents   []string
	message   string
	published bool
}

func (c lastCommit) subject() string {
	line, _, _ := strings.Cut(c.message, "\n")
	return line
}

func readLastCommit(ctx context.Context, s syncSnapshot) (c lastCommit, err error) {
	if s.Head == "" {
		return c, errors.New("No commits yet")
	}
	out, err := gitRun(ctx, s.Root, "", "show", "-s", "--no-show-signature", "--no-notes", "--no-color", "--format=%P%x00%B", s.Head, "--")
	if err != nil {
		return c, err
	}
	parents, message, _ := strings.Cut(out, "\x00")
	c.parents, c.message = strings.Fields(parents), strings.TrimSpace(message)
	c.published, err = isPublished(ctx, s.Root, s.Head)
	return c, err
}

func isPublished(ctx context.Context, root, id string) (bool, error) {
	local, err := gitRun(ctx, root, "", "rev-list", "-n1", id, "--not", "--remotes")
	return err == nil && local == "", err
}

// The commit can have been pushed after Amend was switched on.
var errAmendPushed = errors.New("This commit is already pushed")

// Ask before replacing a commit that others may have.
func (a *app) ifPublished(published bool, action string, next func()) {
	if !published {
		next()
		return
	}
	a.syncMenu(choice(iconWarning, "This commit is already pushed", nil), cancelChoice(),
		choice(iconCommit, action, next).noted("Needs a force push").risky())
}

func (a *app) toggleAmend() {
	if a.amend.Head != "" {
		a.stopAmend()
		return
	}
	a.startAmend()
}

func (a *app) startAmend() {
	a.withSnapshot(func(s syncSnapshot) {
		if a.syncUI.recovery || s.Operation != "" {
			a.recoverMenu(s)
			return
		}
		if a.amend.Head == s.Head && s.Head != "" {
			a.showCommitField()
			return
		}
		a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
			c, err := readLastCommit(ctx, s)
			return func() {
				a.ifPublished(c.published, "Amend it anyway", func() {
					if a.git.head != s.Head {
						a.message(errCheckoutMoved.Error())
						return
					}
					a.amend = amendState{Head: s.Head, Message: c.message, Draft: a.commit.text, Pushed: c.published}
					a.setMessage(c.message)
					a.showCommitField()
				})
			}, err
		})
	})
}

func (a *app) showCommitField() {
	a.clearSearch()
	if a.gitView == nil {
		a.toggleGitView()
	}
	if a.gitView != nil {
		a.focus, a.paint = "commit", true
	}
}

// Take the last commit apart again. Its changes are staged and its message
// is in the field, as before committing.
func (a *app) undoCommit(s syncSnapshot) {
	if a.syncUI.recovery || s.Operation != "" {
		a.recoverMenu(s)
		return
	}
	if s.Branch == "" {
		a.message("Checkout a local branch first")
		return
	}
	a.syncTask("Reading commit", func(ctx context.Context) (func(), error) {
		c, err := readLastCommit(ctx, s)
		if err != nil {
			return nil, err
		}
		switch len(c.parents) {
		case 0:
			return nil, errors.New("The first commit can't be undone")
		case 1:
		default:
			return nil, errors.New("The last commit is a merge · reset to the commit before it")
		}
		return func() {
			a.ifPublished(c.published, "Undo it anyway", func() {
				a.syncChange(s, "Undo commit", false, func(ctx context.Context) error {
					_, err := gitRun(ctx, s.Root, "", "reset", "--soft", c.parents[0])
					return err
				}, func(err error) {
					if err != nil {
						a.notify(iconWarning, err.Error())
						return
					}
					a.stopAmend()
					a.setMessage(joinMessages(c.message, a.commit.text))
					a.showCommitField()
					a.notify(iconCheck, "Undid "+s.Head[:7]+" · "+c.subject())
				})
			})
		}, nil
	})
}

const (
	resetSoft  = "--soft"
	resetMixed = "--mixed"
	resetFiles = "--keep" // refuses to overwrite anything that isn't committed
)

// Move the current branch to a commit. The commits after it are only in the
// reflog then, so the notice has the ID to go back to.
func (a *app) resetTo(s syncSnapshot, id string) {
	g := commitGoal("reset", id)
	a.planGoal(s, g, func(p pullPlan, r rewrite) {
		s := p.s
		run := func(mode string, prepare func(context.Context) error) {
			a.syncChange(s, "Reset", true, func(ctx context.Context) error {
				if prepare != nil {
					if err := prepare(ctx); err != nil {
						return err
					}
				}
				_, err := gitRun(ctx, s.Root, "", "reset", "-q", mode, id, "--")
				return err
			}, func(err error) {
				a.syncUI.next = time.Time{}
				if err != nil {
					a.notify(iconWarning, err.Error())
					return
				}
				a.notify(iconCheck, "Reset "+s.Branch+" to "+g.Name+" · was "+s.Head[:7])
			})
		}
		title := a.refAction(s, iconReset, "Reset %s to %s", nil, s.current(), g.ref())
		if r.commits > 0 {
			title.label += " · leaves out " + plural(r.commits, "commit")
		}
		if r.published > 0 {
			title.label += " · " + plural(r.published, "commit") + " already pushed"
		}
		a.syncMenu(title, cancelChoice(),
			choice(iconPlus, "Keep changes staged", func() { run(resetSoft, nil) }),
			choice(iconPencil, "Keep changes unstaged", func() { run(resetMixed, nil) }),
			choice(iconReset, "Reset files too", func() { a.resetWork(p, run) }).risky())
	})
}

func (a *app) resetWork(p pullPlan, run func(string, func(context.Context) error)) {
	s := p.s
	if p.ignored != nil {
		a.message(p.ignored.Error())
		return
	}
	for name := range p.selected {
		a.message("Move untracked file first · " + name)
		return
	}
	for name := range a.currentDrafts(s) {
		if slices.Contains(p.tracked, name) || slices.Contains(p.blocked, name) {
			a.message("Save or close first · " + name)
			return
		}
	}
	if len(p.tracked) == 0 {
		run(resetFiles, nil)
		return
	}
	// The files must be the ones that the user was asked about.
	check := func(ctx context.Context) error {
		now, err := planWork(ctx, s, p.goal, nil)
		if err != nil {
			return err
		}
		if now.ignored != nil {
			return now.ignored
		}
		if len(now.selected) > 0 || !slices.Equal(now.tracked, p.tracked) {
			return errors.New("Local changes moved · try again")
		}
		return nil
	}
	a.syncMenu(choice(iconWarning, "Local changes in "+plural(len(p.tracked), "file"), nil), cancelChoice(),
		choice(iconStash, "Stash them first", func() {
			run(resetFiles, func(ctx context.Context) error {
				if err := check(ctx); err != nil {
					return err
				}
				_, err := gitRun(ctx, s.Root, "", "stash", "push", "-q", "-m", "Before reset to "+p.goal.Name)
				return err
			})
		}),
		choice(iconTrash, "Discard them", func() {
			a.confirmName(choice(iconTrash, "Discard "+plural(len(p.tracked), "file"), nil), s.Branch, func() {
				run(resetFiles, func(ctx context.Context) error {
					if err := check(ctx); err != nil {
						return err
					}
					_, err := gitRun(ctx, s.Root, "", "reset", "-q", "--hard", "HEAD", "--")
					return err
				})
			})
		}).risky().more())
}
