package main

import (
	"strings"
)

// A path names the file at that commit, never the restore destination.
type fileVersion struct {
	path, blob string
}

// --follow can cross directories and omit parents. Read the resulting blob
// from the raw change rather than querying the current path at each commit.
func (r *gitReader) fileChange(c *historyCommit) {
	f, name, _ := r.change(r.field())
	if r.err != nil {
		return
	}
	c.file = &fileVersion{path: name}
	if strings.HasPrefix(f.mode, "100") {
		c.file.blob = f.after
	} else if f.kind == gitDeleted {
		c.subject = "Deleted · " + c.subject
	}
}

func (a *app) revisionMenu(e event, i int) {
	h := a.history
	c := h.rows[i]
	h.selected = i
	var actions []menuAction
	if c.file.blob != "" {
		actions = append(actions, menuAction{icon: iconUndo, label: "Restore File to This Revision", run: func() {
			if a.history == h && !h.stale() {
				a.previewRevision(c, true)
			}
		}})
	}
	actions = append(actions, a.copyID(c.id))
	actions = append(actions, section("compare", a.compareActions(h, historyTarget{id: c.id, file: c.file})...)...)
	a.showRevisionMenu(e, actions...)
}
