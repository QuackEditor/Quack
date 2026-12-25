package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// A path names the file at that commit, never the restore destination.
type fileVersion struct {
	path, blob string
}

// --follow can cross directories and omit parents. Read the resulting blob
// from the raw change itself instead of querying the current path at each
// commit. Count the rows from this same walk, including renames.
func streamFileHistory(ctx context.Context, root, head, path string, result chan<- historyBatch) (batch historyBatch, err error) {
	if head == "" || head == "(initial)" {
		return batch, nil
	}
	cmd := gitCommand(ctx, root, "log", "--follow", "--raw", "--no-abbrev", "--no-relative",
		"--no-show-signature", "--no-notes", "--no-decorate", "--no-color", "-z",
		"--format=%H%x00%ct%x00%an%x00%ae%x00%s", head, "--", ":(top,literal)"+filepath.ToSlash(path))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return batch, err
	}
	if err = cmd.Start(); err != nil {
		return batch, err
	}
	defer func() {
		out.Close()
		if e := cmd.Wait(); err == nil && e != nil {
			err = fmt.Errorf("File history: %w %s", e, strings.TrimSpace(stderr.String()))
		}
	}()
	reader := bufio.NewReader(out)
	field := func() string {
		if err != nil {
			return ""
		}
		var s string
		s, err = reader.ReadString(0)
		return strings.TrimSuffix(s, "\x00")
	}
	for ctx.Err() == nil {
		id := field()
		if err == io.EOF && id == "" {
			return batch, nil
		}
		when, _ := strconv.ParseInt(field(), 10, 64)
		c := historyCommit{id: id, when: when, author: field(), email: field(), subject: field()}
		raw := strings.Fields(field())
		if len(raw) != 5 || len(id) < 7 || !strings.HasPrefix(raw[0], ":") {
			return batch, fmt.Errorf("Invalid file history record")
		}
		name := field()
		if raw[4][0] == 'R' || raw[4][0] == 'C' {
			name = field()
		}
		if err != nil {
			return batch, err
		}
		c.file = &fileVersion{path: name}
		if strings.HasPrefix(raw[1], "100") {
			c.file.blob = raw[3]
		} else if raw[4] == "D" {
			c.subject = "Deleted · " + c.subject
		}
		batch.rows = append(batch.rows, c)
		if len(batch.rows) == historyPage {
			select {
			case result <- batch:
				batch = historyBatch{}
			case <-ctx.Done():
				return batch, ctx.Err()
			}
		}
	}
	return batch, ctx.Err()
}

type revisionAction struct {
	label string
	run   func()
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
	actions = append(actions, a.compareActions(h, historyTarget{id: c.id, file: c.file})...)
	a.showRevisionMenu(e, actions...)
}
