package main

import (
	"io"
	"strconv"
	"strings"
)

// A path names the file at that commit, never the restore destination.
type fileVersion struct {
	path, blob   string
	before, from string
	local        bool
	plus, minus  int
}

// --follow can cross directories and omit parents. Read the resulting blob
// from the raw change rather than querying the current path at each commit.
func (r *gitReader) fileChange(c *historyCommit) {
	f, name, _ := r.change(r.field())
	if r.err != nil {
		return
	}
	c.file = &fileVersion{path: name, from: f.from}
	if strings.HasPrefix(f.oldMode, "100") {
		c.file.before = f.before
	}
	stat := strings.SplitN(r.field(), "\t", 3)
	if len(stat) != 3 {
		r.err = io.ErrUnexpectedEOF
		return
	}
	if stat[2] == "" {
		r.field()
		r.field()
	}
	c.file.plus, _ = strconv.Atoi(stat[0])
	c.file.minus, _ = strconv.Atoi(stat[1])
	if stat[0] == "-" {
		c.file.plus = -1
	}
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
		actions = append(actions, menuAction{icon: iconUndo, label: "Restore and Save", run: func() {
			if a.history == h && !h.stale() {
				a.previewRevision(c, true)
			}
		}})
		actions = append(actions, choice(iconCompare, "Compare with Current", func() {
			if a.history == h && !h.stale() {
				a.previewRevision(c, false)
			}
		}))
	}
	if !c.file.local {
		actions = append(actions, a.copyID(c.id))
		actions = append(actions, section("compare", a.compareActions(h, historyTarget{id: c.id, file: c.file})...)...)
	}
	a.showRevisionMenu(e, actions...)
}
