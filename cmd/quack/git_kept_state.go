package main

import (
	"context"
	"path/filepath"
	"reflect"
)

// What an open commit was loaded from, so a session can load it again. All
// IDs are resolved, so a branch that moves doesn't change what comes back.
type commitRef struct {
	ID     string
	Parent int         `json:",omitempty"`
	Range  *savedRange `json:",omitempty"`
	// A push preview compares a commit with one ID and names both sides.
	From, Left, Right string `json:",omitempty"`
}

type savedTarget struct {
	ID     string
	Branch string `json:",omitempty"`
	File   bool   `json:",omitempty"`
	Path   []byte `json:",omitempty"` // JSON cannot hold every name
	Blob   string `json:",omitempty"`
}

type savedRange struct {
	Base, Target savedTarget
	Tips         bool `json:",omitempty"`
}

// A file open from a commit. Its text stays in Git.
type savedDiff struct {
	commitRef
	Changes       *savedEntry `json:",omitempty"`
	Path          []byte      `json:",omitempty"` // empty for the overview
	Label         string      `json:",omitempty"`
	Row           position    `json:",omitempty"` // a line of the newer version
	Closed        bool        `json:",omitempty"` // the commit is open without a file
	List          position    `json:",omitempty"` // scroll position in the sidebar
	ReturnChanges bool        `json:",omitempty"`
}

func rangeRef(r historyRange) commitRef {
	save := func(t historyTarget) savedTarget {
		s := savedTarget{ID: t.id, Branch: t.branch}
		if t.file != nil {
			s.File, s.Path, s.Blob = true, []byte(t.file.path), t.file.blob
		}
		return s
	}
	return commitRef{ID: r.target.id, Range: &savedRange{save(r.base), save(r.target), r.tips}}
}

func (s savedTarget) target() historyTarget {
	t := historyTarget{id: s.ID, branch: s.Branch}
	if s.File {
		t.file = &fileVersion{path: string(s.Path), blob: s.Blob}
	}
	return t
}

func (r commitRef) same(other commitRef) bool { return reflect.DeepEqual(r, other) }

// A session file can be damaged. Only pass on what looks like an ID.
func (r commitRef) valid() bool {
	ids := []string{r.ID}
	if r.From != "" {
		ids = append(ids, r.From)
	}
	if r.Range != nil {
		ids = append(ids, r.Range.Base.ID, r.Range.Target.ID)
	}
	for _, id := range ids {
		if len(id) < 7 {
			return false
		}
		for _, c := range id {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
	}
	return r.Parent >= 0
}

func (r commitRef) load(ctx context.Context, root string) (commitDetails, error) {
	switch {
	case r.Range != nil:
		return historyRange{base: r.Range.Base.target(), target: r.Range.Target.target(), tips: r.Range.Tips}.load(ctx, root)
	case r.From != "":
		c := commitDetails{id: r.ID, left: r.Left, right: r.Right, byline: "Push preview", message: r.Left + " → " + r.Right}
		err := c.loadChanges(ctx, root, []string{r.From, r.ID})
		return c, err
	}
	return readCommit(ctx, root, r.ID, r.Parent)
}

func (d *keptDiff) save() *savedDiff {
	if p := d.revisionPreview; p != nil {
		d.row = p.draftPosition()
	} else if d.page != nil {
		d.row = d.page.row
	}
	if d.changes != nil {
		return &savedDiff{Changes: saveEntry(*d.changes), Row: d.row}
	}
	return &savedDiff{commitRef: d.ref, Path: []byte(d.path), Label: d.label, Row: d.row}
}

// The comparison loads once its tab is selected.
func (s *savedDiff) kept() *keptDiff {
	if s.Changes != nil {
		e := entry{dir: true, staged: s.Changes.Staged}
		return &keptDiff{changes: &e, label: e.gitSection(), row: s.Row}
	}
	if !s.valid() || len(s.Path) > 0 && !filepath.IsLocal(string(s.Path)) {
		return nil
	}
	d := &keptDiff{path: string(s.Path), label: s.Label, ref: s.commitRef, row: s.Row}
	if s.Range == nil && s.From == "" {
		d.commit = s.ID
	}
	return d
}

func (s *session) restoreDiffs() {
	tabs := s.Tabs[:0]
	active := s.Active
	for i, t := range s.Tabs {
		if t.Diff != nil {
			if t.diff = t.Diff.kept(); t.diff == nil {
				if i < s.Active {
					active--
				}
				continue
			}
		}
		tabs = append(tabs, t)
	}
	s.Tabs, s.Active = tabs, active
}

// The commit in the sidebar, unless a kept tab brings it back.
func (a *app) openCommit() *savedDiff {
	v := a.inspection()
	if v == nil || v.ref.ID == "" || a.showingKept() {
		return nil
	}
	s := &savedDiff{commitRef: v.ref, Row: v.scroll, Closed: v.idle, List: v.row}
	switch {
	case v.selected >= 0:
		s.Path = []byte(v.paths[v.selected])
		if a.revision != nil {
			s.Row = a.revision.draftPosition()
		}
	case v.loading != nil:
		s.Path = []byte(v.path)
	default:
		s.Closed = true
		if v.overview != nil {
			s.Row = v.overview.row
		}
	}
	return s
}

func (a *app) reopenCommit(s *savedDiff) {
	if s == nil || !s.valid() {
		return
	}
	if !a.sidebarHistory() && s.ReturnChanges {
		a.history.returnChanges, a.history.fromPanel = true, false
	}
	a.beginInspection(string(s.Path), 0, s.commitRef)
	v := a.inspection()
	v.idle, v.scroll, v.row = s.Closed, s.Row, s.List
}
