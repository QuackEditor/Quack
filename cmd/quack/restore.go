package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errChangeMoved = errors.New("Change moved · refresh and try again")

func gitObject(ctx context.Context, root, ref string) (string, error) {
	b, err := gitCommand(ctx, root, "rev-parse", "--verify", "--end-of-options", ref).Output()
	if err != nil {
		return "", errors.New("Version unavailable for this file")
	}
	return strings.TrimSpace(string(b)), nil
}

// Recompute against the selected Git blob. In particular a visible HEAD
// change may split into multiple staged changes or have no staged match.
func restoreRange(ctx context.Context, root, oid string, draft *tree, row int, target *gitHunk) (gitHunk, string, error) {
	diff := diffKey{base: oid, snapshot: draft, draft: true}.compare(ctx, root)
	var hit *gitHunk
	if target == nil {
		hit = diff.at(row)
		if hit == nil && row == draft.lines()-1 {
			hit = diff.at(row + 1)
		}
	} else {
		for i := range diff.hunks {
			h := &diff.hunks[i]
			if h.line >= target.line+max(1, target.added) || target.line >= h.line+max(1, h.added) {
				continue
			}
			if hit != nil {
				return gitHunk{}, "", errors.New("Multiple changes here · close the diff and place the cursor on one")
			}
			hit = h
		}
	}
	if hit == nil {
		return gitHunk{}, "", errors.New("No single change here in that version")
	}
	if hit.removed == 0 {
		return *hit, "", nil
	}
	// The display patch packs deleted rows with a synthetic newline. Read
	// the actual blob for byte-exact CRLF and unterminated final lines.
	var out bytes.Buffer
	cmd := gitCommand(ctx, root, "cat-file", "blob", oid)
	cmd.Stdout = limitedBuffer{&out}
	if err := cmd.Run(); err != nil {
		return gitHunk{}, "", err
	}
	b := out.Bytes()
	b = b[bomSize(b):]
	start, end := 0, 0
	for n := 0; n < hit.old+hit.removed; n++ {
		if n == hit.old {
			start = end
		}
		if end >= len(b) {
			return gitHunk{}, "", errChangeMoved
		}
		i := bytes.IndexByte(b[end:], '\n')
		if i < 0 {
			end = len(b)
		} else {
			end += i + 1
		}
	}
	return *hit, string(b[start:end]), nil
}

// Git can match a last line without a newline to one with it, so a deletion
// after that line needs a separator before the restored text.
func (d *document) restoreLines(h *gitHunk, text string) {
	if d.eol == "\r\n" {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	}
	start, end := d.root.start(h.line), d.root.start(h.line+h.added)
	if start > 0 && start == d.root.len() && d.root.at(start-1) != '\n' {
		text = d.eol + text
	}
	d.apply([]change{{start, end, text}}, false)
	d.set(point(d.root.start(h.line)))
}

func (a *app) restoreChange(staged bool) {
	d := a.doc()
	if a.revision != nil || a.remote != nil || a.comparison != nil || a.git.branch == "" || d == nil || d.binary() {
		a.message("Open a Git change first")
		return
	}
	if d.src != nil && d.src.ready != nil {
		a.message("Wait for indexing")
		return
	}
	root, name := a.root, a.activeName()
	draft, disk := d.root, d.disk
	file := draft.fileTree(d.hasBOM())
	if draft.len() > maxDiffBytes {
		a.message(errPreviewLarge.Error())
		return
	}
	row := draft.prefix(d.main().Head).lines
	var target *gitHunk
	if a.changes.open != nil {
		h := a.currentChange(true)
		if h == nil {
			a.message(errChangeMoved.Error())
			return
		}
		selected := *h
		target = &selected
	}
	head := a.git.head
	original := a.git.mark(name).original
	ref := "HEAD:./" + filepath.ToSlash(name)
	if original != "" {
		ref = original
	}
	if staged {
		ref = ":./" + filepath.ToSlash(name)
	}
	a.gitScan(func(ctx context.Context) func() {
		failed := func(err error) func() { return func() { a.git.requested = true; a.message(err.Error()) } }
		check := func() (string, error) {
			info, err := os.Stat(filepath.Join(root, name))
			if err != nil || !sameFile(disk, info) {
				return "", errChangeMoved
			}
			if !staged || target != nil {
				id, err := gitObject(ctx, root, "HEAD")
				if err != nil || id != head {
					return "", errChangeMoved
				}
			}
			return gitObject(ctx, root, ref)
		}
		oid, err := check()
		if err != nil {
			return failed(err)
		}
		h, text, err := restoreRange(ctx, root, oid, file, row, target)
		if target != nil && !staged && err == nil && (target.line != h.line || target.added != h.added || target.old != h.old || target.removed != h.removed) {
			return failed(errChangeMoved)
		}
		if err != nil {
			return failed(err)
		}
		if current, err := check(); err != nil || current != oid {
			return failed(errChangeMoved)
		}
		return func() {
			if a.doc() != d || d.root != draft || a.activeName() != name || a.comparison != nil || a.git.head != head || target != nil && (a.changes.open == nil || *a.changes.open != *target) {
				a.message(errChangeMoved.Error())
				return
			}
			d.restoreLines(&h, text)
			a.editDone()
		}
	})
}

func (a *app) restoreButton(x, y int) commandID {
	h := a.changes.open
	if h == nil || a.comparison != nil || a.codeRight()-a.Width < 430 || a.baseRow(a.editorList().index(y)) != h.line {
		return 0
	}
	for _, id := range []commandID{restoreHead, restoreIndex} {
		if a.restoreBox(id, y).has(x, y) {
			return id
		}
	}
	return 0
}

func (a *app) restoreBox(id commandID, y int) box {
	if id == restoreHead {
		return box{a.codeRight() - 238, y, 106, a.lh}
	}
	return box{a.codeRight() - 132, y, 102, a.lh}
}
