package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func (a *app) extensionRevision(d *document) string {
	if d.serial == 0 {
		a.extensions.serial++
		d.serial = a.extensions.serial
	}
	return fmt.Sprintf("%d.%d", d.serial, d.version)
}

func (a *app) extensionDocument(path string) (*document, error) {
	for _, t := range a.Tabs {
		if t.doc != nil && !t.Untitled && t.diff == nil && filepath.ToSlash(t.Name) == path {
			if t.doc.binary() {
				return nil, extbridge.Errorf(extbridge.InvalidArgument, path+" is a binary file")
			}
			if t.doc.root.len() > extbridge.MaxText {
				return nil, extbridge.Errorf(extbridge.TooLarge, path+" is over 1 MiB")
			}
			return t.doc, nil
		}
	}
	return nil, extbridge.Errorf(extbridge.NotFound, path+" is not open")
}

func documentText(root *tree) (string, error) {
	b := make([]byte, root.len())
	if err := readWindow(root, 0, b); err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", extbridge.Errorf(extbridge.InvalidArgument, "The document is not UTF-8 text")
	}
	return string(b), nil
}

func (c *extensionClient) activeDocument(a *app, id uint64) {
	t := a.current()
	if t == nil || t.Untitled || t.diff != nil || t.doc == nil || a.doc() != t.doc || t.doc.binary() {
		c.reply(id, nil, nil)
		return
	}
	d := t.doc
	path, revision, root := filepath.ToSlash(t.Name), a.extensionRevision(d), d.root
	carets := slices.Clone(d.carets[max(0, len(d.carets)-extbridge.MaxSelections):])
	slices.Reverse(carets) // the last one is the main one
	if root.len() > extbridge.MaxText {
		c.reply(id, nil, extbridge.Errorf(extbridge.TooLarge, path+" is over 1 MiB"))
		return
	}
	c.background(id, func() (any, error) {
		text, err := documentText(root)
		if err != nil {
			return nil, err
		}
		list := extensionRanges(text, carets)
		return extbridge.Document{Path: path, Revision: revision, Selection: list[0], Selections: list}, nil
	})
}

// Index multiline drafts once when reporting multiple selections. For a
// single caret the prefix alone is sufficient and needs no allocation.
func extensionRanges(text string, carets []cursor) []extbridge.Range {
	var starts []int
	if len(carets) > 1 {
		starts = extensionLineStarts(text)
	}
	position := func(at int) extbridge.Position {
		at = min(at, len(text))
		if starts == nil {
			return extbridge.Position(lspbridge.EndPosition(text[:at]))
		}
		line, _ := slices.BinarySearch(starts, at+1)
		line--
		return extbridge.Position{Line: line, Character: lspbridge.UTF16Len(text[starts[line]:at])}
	}
	list := make([]extbridge.Range, len(carets))
	for i, c := range carets {
		start := position(c.lo())
		end := start
		if !c.empty() {
			end = position(c.hi())
		}
		list[i] = extbridge.Range{Start: start, End: end}
	}
	return list
}

// Turn positions into bytes in one pass per edit. starts holds the lines.
func extensionOffset(text string, starts []int, p extbridge.Position) (int, bool) {
	if p.Line < 0 || p.Line >= len(starts) || p.Character < 0 {
		return 0, false
	}
	end := len(text)
	if p.Line+1 < len(starts) {
		end = starts[p.Line+1] - 1
	}
	line := text[starts[p.Line]:end]
	n := 0
	for i, r := range line {
		if n == p.Character {
			return starts[p.Line] + i, true
		}
		n++
		if r > 0xffff {
			n++
		}
		if n > p.Character {
			return 0, false // inside a surrogate pair
		}
	}
	return end, n == p.Character
}

func extensionLineStarts(text string) []int {
	starts := make([]int, 1, 1+strings.Count(text, "\n"))
	for offset := 0; offset < len(text); {
		i := strings.IndexByte(text[offset:], '\n')
		if i < 0 {
			break
		}
		offset += i + 1
		starts = append(starts, offset)
	}
	return starts
}

// Keep the first input offset so selections can restore their primary
// caret after sorting without scanning the draft again.
func extensionEdits(text string, edits []extbridge.Edit) ([]change, int, error) {
	starts := extensionLineStarts(text)
	ops := make([]change, len(edits))
	for i, e := range edits {
		from, ok := extensionOffset(text, starts, e.Range.Start)
		to, end := extensionOffset(text, starts, e.Range.End)
		if !ok || !end || from > to {
			return nil, 0, extbridge.Errorf(extbridge.InvalidArgument, fmt.Sprintf("Edit %d has a range outside the document", i+1))
		}
		ops[i] = change{from, to, e.Text}
	}
	first := 0
	if len(ops) > 0 {
		first = ops[0].a
	}
	if !disjointChanges(ops) {
		return nil, 0, extbridge.Errorf(extbridge.InvalidArgument, "Edits must not overlap or start at the same place")
	}
	return ops, first, nil
}

func (c *extensionClient) editDocument(a *app, id uint64, q extbridge.EditDocument) {
	stale := extbridge.Errorf(extbridge.StaleDocument, q.Path+" has changed since it was read")
	d, err := a.extensionDocument(q.Path)
	switch {
	case err != nil:
	case a.extensionRevision(d) != q.Revision:
		err = stale
	case a.doc() != d || d.readOnly || a.privateToolFile():
		err = extbridge.Errorf(extbridge.InvalidArgument, q.Path+" is not in the current tab")
	}
	if err != nil {
		c.reply(id, nil, err)
		return
	}
	root := d.root
	c.worker(id, func() {
		text, err := documentText(root)
		var ops []change
		if err == nil {
			ops, _, err = extensionEdits(text, q.Edits)
		}
		if err != nil {
			c.reply(id, nil, err)
			return
		}
		c.post(func(a *app) {
			// The user's typing wins.
			if a.doc() != d || a.extensionRevision(d) != q.Revision || d.src.ready != nil {
				c.reply(id, nil, stale)
				return
			}
			if len(ops) > 0 {
				d.applyLineEdits(ops)
				a.extensionEdited()
			}
			c.reply(id, map[string]string{"revision": a.extensionRevision(d)}, nil)
		})
	})
}

// Like editDone, but stay at the same place, since the user didn't type.
func (a *app) extensionEdited() {
	for _, r := range a.extensions.runs {
		if r.origin.doc == a.doc() {
			r.origin.version, r.origin.caret = a.doc().version, a.doc().main()
		}
	}
	if a.comparison != nil {
		a.endComparison()
	}
	a.closeHunk()
	a.keepPreview()
	if a.checkpoint.IsZero() {
		a.checkpoint = time.Now().Add(450 * time.Millisecond)
	}
	a.scheduleSearch()
	a.paint = true
}
