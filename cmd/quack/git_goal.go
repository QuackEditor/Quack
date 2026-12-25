package main

import (
	"context"
	"errors"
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
}

func pullGoal(s syncSnapshot) gitGoal {
	return gitGoal{Kind: "pull", ID: s.Pull.ID, Name: s.Pull.name()}
}

func (g gitGoal) label() string {
	switch g.Kind {
	case "merge":
		return "Merge"
	case "rebase":
		return "Rebase"
	}
	return "Pull"
}

// Say what happened, for an operation that ran without stopping.
func (g gitGoal) done(s syncSnapshot) string {
	switch g.Kind {
	case "merge":
		return "Merged " + g.Name + " into " + s.Branch
	case "rebase":
		return "Rebased " + s.Branch + " onto " + g.Name
	}
	return "Git operation complete"
}

func (g gitGoal) check(s syncSnapshot) error {
	switch {
	case s.Operation != "":
		return errors.New("Finish the " + s.Operation + " in progress first")
	case s.Head == "":
		return errors.New("Make a first commit before this")
	case s.Branch == "":
		return errors.New("Checkout a local branch first")
	case g.ID == "" && g.Kind == "pull":
		return errors.New("Check upstream before pulling")
	case g.ID == "":
		return errors.New("Choose a commit first")
	}
	return nil
}

func (g gitGoal) moved(old, now syncSnapshot) bool {
	if g.Kind == "pull" {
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
