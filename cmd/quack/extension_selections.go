package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type selectionRequest struct {
	Run                   uint64
	Text, Title, Revision string
	Texts                 []string
	Edits                 []extbridge.Edit
}

func (q selectionRequest) check() error {
	size := len(q.Text)
	nul := strings.IndexByte(q.Text, 0) >= 0
	for _, s := range q.Texts {
		size += len(s)
		nul = nul || strings.IndexByte(s, 0) >= 0
	}
	for _, e := range q.Edits {
		size += len(e.Text)
		nul = nul || strings.IndexByte(e.Text, 0) >= 0
	}
	if size > extbridge.MaxText || len(q.Texts) > extbridge.MaxSelections || len(q.Edits) > maxExtensionEdits {
		return extbridge.Errorf(extbridge.TooLarge, "Too much text or too many changes")
	}
	if nul {
		return extbridge.Errorf(extbridge.InvalidArgument, "Text must not contain NUL")
	}
	return nil
}

type selectionSnapshot struct {
	doc     *document
	version uint64
	carets  []cursor
}

var extensionCopy = copyText

func (c *extensionClient) selectionFor(a *app, m extbridge.Message, q selectionRequest) {
	r := c.running(a, m, q.Run)
	if r == nil {
		return
	}
	fail := func(code string, msg string) { c.reply(m.ID, nil, extbridge.Errorf(code, msg)) }
	if m.Method == "ui.copyText" {
		if r.ext.Permissions.Clipboard != "write" {
			fail(extbridge.PermissionDenied, "Clipboard write access is required")
			return
		}
		if r.view != nil || !a.focused {
			fail(extbridge.UserMoved, "Focus the window before copying")
			return
		}
		if !extensionCopy(q.Text) {
			fail(extbridge.Failed, "Could not copy text")
			return
		}
		c.reply(m.ID, nil, nil)
		return
	}
	d := a.doc()
	if d == nil || d.binary() || d.readOnly || a.gitPreviewOpen() || d.src.ready != nil {
		fail(extbridge.InvalidArgument, "Open an editable text document first")
		return
	}
	if m.Method == "documents.previewEdits" {
		c.previewFor(a, m, q, d)
		return
	}
	if len(d.carets) > extbridge.MaxSelections {
		fail(extbridge.TooLarge, "There can be at most 1,000 selections")
		return
	}
	if m.Method == "documents.readSelections" {
		root, carets := d.root, slices.Clone(d.carets)
		r.selection = &selectionSnapshot{d, d.version, carets}
		c.background(m.ID, func() (any, error) {
			texts := make([]string, len(carets))
			budget := extbridge.MaxText
			for i, cur := range carets {
				size := cur.hi() - cur.lo()
				if size > budget {
					return nil, extbridge.Errorf(extbridge.TooLarge, "Selections exceed 1 MiB")
				}
				budget -= size
				b := make([]byte, size)
				if err := readWindow(root, cur.lo(), b); err != nil {
					return nil, err
				}
				if !utf8.Valid(b) {
					return nil, extbridge.Errorf(extbridge.InvalidArgument, "Select UTF-8 text")
				}
				texts[len(carets)-1-i] = string(b)
			}
			return texts, nil
		})
		return
	}
	if s := r.selection; s != nil && (s.doc != d || s.version != d.version || !slices.Equal(s.carets, d.carets)) {
		fail(extbridge.StaleDocument, "The selections changed")
		return
	}
	if len(q.Texts) != len(d.carets) {
		fail(extbridge.InvalidArgument, "Provide one replacement per selection")
		return
	}
	ops := make([]change, len(q.Texts))
	for i, cur := range d.carets {
		ops[i] = change{cur.lo(), cur.hi(), q.Texts[len(ops)-1-i]}
	}
	mainStart := d.main().lo()
	slices.SortFunc(ops, func(x, y change) int { return x.a - y.a })
	primary := 0
	for i, v := range ops {
		if i > 0 && (v.a < ops[i-1].b || v.a == ops[i-1].a) {
			fail(extbridge.InvalidArgument, "Selections must not overlap")
			return
		}
		if v.a == mainStart {
			primary = i
		}
	}
	d.apply(ops, false)
	// apply returns carets in document order. Keep the primary one last.
	main := d.carets[primary]
	copy(d.carets[primary:], d.carets[primary+1:])
	d.carets[len(d.carets)-1] = main
	r.selection = nil
	a.extensionEdited()
	c.reply(m.ID, nil, nil)
}

type editProposal struct {
	doc     *document
	version uint64
	ops     []change
}

func (c *extensionClient) previewFor(a *app, m extbridge.Message, q selectionRequest, d *document) {
	switch {
	case c.query != nil:
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Another extension scan is running"))
		return
	case d.root.len() > extbridge.MaxText:
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "The document is over 1 MiB"))
		return
	case q.Revision != "" && q.Revision != a.extensionRevision(d):
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.StaleDocument, "The document changed"))
		return
	case len(q.Edits) == 0 || extensionText(q.Title, 100) == "":
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Provide a title and edits"))
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	job := &extensionQuery{call: m.ID, run: q.Run, cancel: cancel}
	c.query = job
	root, version := d.root, d.version
	go func() {
		p, err := buildPreview(ctx, root, q)
		c.post(func(a *app) {
			defer cancel()
			if c.query == job {
				c.query = nil
			}
			if ctx.Err() != nil {
				err = extbridge.Errorf(extbridge.Cancelled, "Preview cancelled")
			}
			if err != nil {
				c.reply(m.ID, nil, err)
				return
			}
			r := c.running(a, m, q.Run)
			if r == nil {
				return
			}
			if a.doc() != d || d.version != version {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.StaleDocument, "The document changed"))
				return
			}
			p.preview.doc, p.preview.version = d, version
			p.extension, p.owner = m.Extension, r.ext
			a.showPage(p)
			r.origin = a.extensionOrigin()
			c.reply(m.ID, nil, nil)
		})
	}()
}

func buildPreview(ctx context.Context, root *tree, q selectionRequest) (*extensionPage, error) {
	text, err := documentText(root)
	if err != nil {
		return nil, err
	}
	ops, err := extensionEdits(text, q.Edits)
	if err != nil {
		return nil, err
	}
	var next, patch bytes.Buffer
	last := 0
	for _, op := range ops {
		next.WriteString(text[last:op.a])
		next.WriteString(op.text)
		last = op.b
	}
	next.WriteString(text[last:])
	if err := writeDiff(ctx, &patch, []byte(text), next.Bytes()); err != nil {
		return nil, err
	}
	if patch.Len() == 0 {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "The edits make no changes")
	}
	if patch.Len() > patchLimit || bytes.Count(patch.Bytes(), []byte{'\n'}) >= maxPageLines {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The diff is too large to preview")
	}
	body := strings.NewReplacer("\t", "→   ", "\r", "␍").Replace(patch.String())
	if len(body) > patchLimit {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The diff is too large to preview")
	}
	p, err := newExtensionPage(extbridge.Page{Title: q.Title, Text: body, Runs: []lspbridge.HoverRun{{Start: 0, End: len(body), Style: lspbridge.CodeBlock}}})
	if err != nil {
		return nil, err
	}
	p.preview = &editProposal{ops: ops}
	p.actions = []extbridge.PageAction{{Label: "Apply"}, {Label: "Discard"}}
	return p, nil
}
