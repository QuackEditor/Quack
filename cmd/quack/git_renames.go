package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Git reports a rename/rename as three separate unmerged paths. Correlate
// them with the two rename diffs, even when one side also edited the file.
type renameConflict struct {
	Original, Left, Right string
	Versions              map[string]syncFile
	Stages                map[string]string
	KeepBoth              bool
}

func renameMap(ctx context.Context, s syncSnapshot, base, tip string) map[string]string {
	data, err := gitCommand(ctx, s.Root, "diff", "--name-status", "--diff-filter=R", "-M", "-z", base, tip, "--").Output()
	if err != nil {
		return nil
	}
	result := map[string]string{}
	cols := strings.Split(string(data), "\x00")
	for len(cols) >= 3 {
		if !strings.HasPrefix(cols[0], "R") {
			return nil
		}
		result[filepath.FromSlash(cols[1])] = filepath.FromSlash(cols[2])
		cols = cols[3:]
	}
	return result
}

// The two versions Git is combining with HEAD: the incoming one and the one
// that both started from. A revert goes back to the parent.
func (s syncSnapshot) sides(ctx context.Context) (base, other string, err error) {
	parent := func(head string) (string, error) { return gitRun(ctx, s.Root, "", "rev-parse", "--verify", head+"^") }
	switch s.Operation {
	case "Rebase":
		base, err = parent("REBASE_HEAD")
		return base, "REBASE_HEAD", err
	case "Cherry-pick":
		base, err = parent("CHERRY_PICK_HEAD")
		return base, "CHERRY_PICK_HEAD", err
	case "Revert":
		other, err = parent("REVERT_HEAD")
		return "REVERT_HEAD", other, err
	}
	base, err = gitRun(ctx, s.Root, "", "merge-base", "HEAD", "MERGE_HEAD")
	return base, "MERGE_HEAD", err
}
func renameGroups(ctx context.Context, s syncSnapshot, files map[string]conflictStages) map[string]*renameConflict {
	if len(files) < 3 {
		return nil
	}
	base, other, e := s.sides(ctx)
	if e != nil {
		return nil
	}
	left, right := renameMap(ctx, s, base, "HEAD"), renameMap(ctx, s, base, other)
	groups := map[string]*renameConflict{}
	for src, to := range left {
		b := right[src]
		if b == "" || to == b || files[src][1].id == "" || files[to][2].id == "" || files[b][3].id == "" {
			continue
		}
		r := &renameConflict{Original: src, Left: to, Right: b, Versions: map[string]syncFile{}, Stages: map[string]string{}}
		for _, name := range []string{src, to, b} {
			r.Stages[name] = fmt.Sprint(files[name])
			groups[name] = r
		}
	}
	return groups
}
func (g *renameConflict) draft(ctx context.Context, s syncSnapshot, path string, files map[string]conflictStages) (*conflictDraft, error) {
	for _, name := range []string{g.Original, g.Left, g.Right} {
		v, e := diskVersion(s.Root, name)
		if e != nil {
			return nil, e
		}
		g.Versions[name] = v
	}
	if g.Versions[g.Original].Mode != "" {
		return nil, errors.New("Original path is occupied · review it separately")
	}
	for name, staged := range map[string]gitVersion{g.Left: files[g.Left][2], g.Right: files[g.Right][3]} {
		v, e := staged.read(ctx, s.Root)
		if e == nil && !g.Versions[name].same(v) {
			// A merge does not rewrite a file whose content it keeps, so the
			// file can have the line endings of either form.
			v, e = v.checkedOut(ctx, s.Root, name)
		}
		if e != nil {
			return nil, e
		}
		if !g.Versions[name].same(v) {
			return nil, errors.New("Renamed file changed · review it separately")
		}
	}
	_, other, e := s.sides(ctx)
	if e != nil {
		return nil, e
	}
	left, e := treeVersion(ctx, s.Root, s.Head, g.Left)
	if e == nil {
		left, e = left.checkedOut(ctx, s.Root, g.Left)
	}
	if e != nil {
		return nil, e
	}
	right, e := treeVersion(ctx, s.Root, other, g.Right)
	if e == nil {
		right, e = right.checkedOut(ctx, s.Root, g.Right)
	}
	if e != nil {
		return nil, e
	}
	base, e := files[g.Original][1].read(ctx, s.Root)
	if e == nil {
		base, e = base.checkedOut(ctx, s.Root, g.Original)
	}
	if e != nil {
		return nil, e
	}
	result, _, e := mergedVersion(ctx, s.Root, base, left, right)
	if e != nil {
		return nil, e
	}
	return &conflictDraft{Name: path, Stage: "merge", Base: base, Left: left, Right: right, Before: g.Versions[path], Result: result, Rename: g}, nil
}
func (g *renameConflict) resolve(ctx context.Context, root string, d *conflictDraft, stage bool) error {
	m, e := indexEntries(ctx, root, true)
	if e != nil {
		return e
	}
	for path, sig := range g.Stages {
		if fmt.Sprint(m[path]) != sig {
			return errors.New("Rename changed · review again")
		}
		v, e := diskVersion(root, path)
		if e != nil || !v.same(g.Versions[path]) {
			return fmt.Errorf("Changed since review · %s", path)
		}
	}
	if g.KeepBoth {
		for path, v := range map[string]syncFile{g.Left: d.Left, g.Right: d.Right} {
			if e := putVersion(root, path, g.Versions[path], v); e != nil {
				return e
			}
			g.Versions[path] = v
		}
	} else {
		if e := putVersion(root, d.Name, g.Versions[d.Name], d.Result); e != nil {
			return e
		}
		g.Versions[d.Name] = d.Result
		if !stage {
			return nil
		}
		other := g.Left
		if d.Name == other {
			other = g.Right
		}
		if e := putVersion(root, other, g.Versions[other], syncFile{}); e != nil {
			return e
		}
	}
	_, e = gitRun(ctx, root, "", "--literal-pathspecs", "add", "-A", "--", g.Original, g.Left, g.Right)
	return e
}
func (a *app) chooseRename(s syncSnapshot, g *renameConflict, files map[string]conflictStages) {
	start := func(name string, both bool) {
		g.KeepBoth = both
		a.syncTask("Reading renamed files", func(ctx context.Context) (func(), error) {
			d, e := g.draft(ctx, s, name, files)
			return func() { a.openConflict(s, d) }, e
		})
	}
	a.syncMenu(choice(iconRename, "Renamed "+g.Original, nil),
		choice(iconFile, "Use "+g.Left, func() { start(g.Left, false) }),
		choice(iconFile, "Use "+g.Right, func() { start(g.Right, false) }),
		choice(iconUseBoth, "Keep both paths", func() { start(g.Left, true) }))
}
