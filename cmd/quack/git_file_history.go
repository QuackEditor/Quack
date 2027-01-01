package main

import (
	"bufio"
	"context"
	"io"
	"strconv"
	"strings"
)

// A path names the file at that commit, never the restore destination.
type fileVersion struct {
	path, blob               string
	before, from             string
	local, original, current bool
	event                    timelineEvent
	beforeCommit             string
	plus, minus              int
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
	if c.file.current {
		return
	}
	h.selected = i
	var actions []menuAction
	if c.file.blob != "" {
		// Local events can reference the same saved bytes as Current.
		// Reapplying them would only discard unsaved edits.
		current := h.rows[0].file
		if !c.file.local || !current.current || c.file.blob != current.blob {
			actions = append(actions, menuAction{icon: iconUndo, label: "Restore and Save", run: func() {
				if a.history == h && !h.stale() {
					a.previewRevision(c, true)
				}
			}})
		}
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

// --follow omits unrelated branches and rewrites parents. Replay only IDs
// and parents in graph order, stopping once every file commit has a lane.
func resolveTimelineLanes(ctx context.Context, root, head string, lanes map[string]int) {
	refs, err := historyRefs(ctx, root)
	if err != nil {
		return
	}
	source := historySource{refs: refs, ready: make(chan struct{})}
	close(source.ready)
	tips, err := source.revisions(ctx, head)
	if err != nil || tips == "" {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := gitCommand(ctx, root, "rev-list", "--date-order", "--parents", "--stdin")
	cmd.Stdin = strings.NewReader(tips)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		out.Close()
		return
	}
	var graph historyGraph
	left := len(lanes)
	r := bufio.NewReader(out)
	for left > 0 {
		line, err := r.ReadString('\n')
		if err != nil {
			break
		}
		id, parents, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		c := historyCommit{id: id}
		graph.connect(&c, parents)
		if _, ok := lanes[id]; ok {
			lanes[id] = c.lane
			left--
		}
	}
	cancel()
	out.Close()
	cmd.Wait()
}
