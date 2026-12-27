package main

import (
	"context"
	"errors"
	"strconv"
)

// What an operation brings into the current branch. The kind also names the
// Git command for the ones that take commits instead of a branch.
type gitGoal struct {
	Kind    string `json:",omitempty"`
	ID      string `json:",omitempty"` // of the commit to integrate
	Name    string `json:",omitempty"` // as shown to the user
	Ref     string `json:",omitempty"` // must still point to ID when the operation starts
	Message string `json:",omitempty"` // for a merge commit
	NoFF    bool   `json:",omitempty"` // write a merge commit in any case
	Parent  int    `json:",omitempty"` // of a merge, to compare it with

	// An interactive rebase replays the commits after Base, or all of them,
	// onto ID. Both are empty when it starts at the first commit.
	Base    string       `json:",omitempty"`
	Steps   []rebaseStep `json:",omitempty"`
	Comment string       `json:",omitempty"` // character for Git's own notes
}

func pullGoal(s syncSnapshot) gitGoal {
	return gitGoal{Kind: "pull", ID: s.Pull.ID, Name: s.Pull.name()}
}

// The full branch name or commit ID, for menus.
func (g gitGoal) ref() string {
	switch {
	case g.Ref != "":
		return g.Ref
	case g.Kind == "pull":
		return "refs/remotes/" + g.Name
	case g.Kind == "interactive" || g.ID == "":
		return plain(g.Name)
	}
	return g.ID
}

func (g gitGoal) label() string {
	switch g.Kind {
	case "merge":
		return "Merge"
	case "rebase", "interactive":
		return "Rebase"
	case "cherry-pick":
		return "Cherry-pick"
	case "revert":
		return "Revert"
	case "reset":
		return "Reset"
	}
	return "Pull"
}

// Apply the changes of a single commit, forwards or backwards.
func (g gitGoal) picks() bool { return g.Kind == "cherry-pick" || g.Kind == "revert" }

// Say what happened, for an operation that ran without stopping.
func (g gitGoal) done(s syncSnapshot) string {
	switch g.Kind {
	case "merge":
		return "Merged " + g.Name + " into " + s.Branch
	case "rebase":
		return "Rebased " + s.Branch + " onto " + g.Name
	case "interactive":
		return "Rebased " + plural(len(g.Steps), "commit")
	case "cherry-pick":
		return "Cherry-picked " + g.Name
	case "revert":
		return "Reverted " + g.Name
	}
	return "Git operation complete"
}

func (g gitGoal) check(s syncSnapshot) error {
	switch {
	case s.Operation != "":
		return errors.New("Finish the " + s.Operation + " in progress first")
	case s.Head == "":
		return errors.New("Make a first commit before this")
	case s.Branch == "" && !g.picks():
		return errors.New("Checkout a local branch first")
	case g.ID == "" && g.Kind == "pull":
		return errors.New("Check upstream before pulling")
	case g.Kind == "interactive":
		return checkSteps(g.Steps)
	case g.ID == "":
		return errors.New("Choose a commit first")
	}
	return nil
}

func (g gitGoal) moved(old, now syncSnapshot) bool {
	if g.Kind == "pull" && g.Ref == "" {
		return now.Pull != old.Pull
	}
	return g.Ref != "" && now.Refs[g.Ref] != g.ID
}

func changedPaths(ctx context.Context, root, from, to string) ([]string, error) {
	return syncPaths(ctx, root, "diff", "--name-only", "--no-renames", "-z", from, to, "--")
}

// List the files that change on either side, and how the histories relate:
// "ff" when the branch can move ahead, "choose" when both have commits of
// their own, or nothing when there is nothing to do.
func (g gitGoal) changes(ctx context.Context, s syncSnapshot) (paths []string, strategy string, err error) {
	if g.picks() {
		if g.Parent > 0 {
			paths, err = changedPaths(ctx, s.Root, g.ID+"^"+strconv.Itoa(g.Parent), g.ID)
		} else {
			paths, err = syncPaths(ctx, s.Root, "diff-tree", "--root", "-r", "--no-commit-id", "--name-only", "--no-renames", "-z", g.ID, "--")
		}
		return paths, g.Kind, err
	}
	if g.Kind == "interactive" {
		base := g.Base
		if base == "" {
			if base, err = gitRun(ctx, s.Root, "", "hash-object", "-t", "tree", "--stdin"); err != nil {
				return nil, "", err
			}
		}
		paths, err = changedPaths(ctx, s.Root, base, s.Head)
		if err == nil && g.ID != "" && g.ID != base {
			var onto []string
			onto, err = changedPaths(ctx, s.Root, base, g.ID)
			paths = append(paths, onto...)
		}
		return paths, g.Kind, err
	}
	if g.Kind == "reset" {
		paths, err = changedPaths(ctx, s.Root, s.Head, g.ID)
		return paths, g.Kind, err
	}
	base, err := gitRun(ctx, s.Root, "", "merge-base", s.Head, g.ID)
	if err != nil {
		return nil, "", errors.New("Cannot find a common ancestor")
	}
	if base == g.ID {
		return nil, "", nil
	}
	if paths, err = changedPaths(ctx, s.Root, base, g.ID); err != nil || base == s.Head && !g.NoFF {
		return paths, "ff", err
	}
	local, err := changedPaths(ctx, s.Root, base, s.Head)
	return append(paths, local...), "choose", err
}
