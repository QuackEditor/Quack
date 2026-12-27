package main

import (
	"slices"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Run one of Quack's own commands for an extension, as the palette would. The
// caller has checked that the user is still where the extension started.
func (a *app) runForExtension(r *extensionRun, id string) error {
	if err := r.ext.Permissions.CheckCommand(id); err != nil {
		return err
	}
	name := extbridge.QuackCommands[id]
	i := slices.IndexFunc(shortcutCommands, func(c command) bool { return c.name == name })
	// In a merge, the same commands finish or change the merge.
	if i < 0 || a.syncUI.editor != nil || !a.offers(shortcutCommands[i]) || !shortcutCommands[i].available(a.doc()) {
		return extbridge.Errorf(extbridge.Failed, name+" isn't available here")
	}
	tab, focus := a.current(), a.focus
	a.focus = "code"
	a.runCommand(shortcutCommands[i])
	if a.focus == "code" && a.current() == tab && focus != "code" {
		a.focus = focus // stay in the sidebar
	}
	r.origin = a.extensionOrigin()
	a.paint = true
	return nil
}

func (c *extensionClient) selectIn(a *app, r *extensionRun, id uint64, list []extbridge.Range) {
	t := a.current()
	if t == nil || t.doc == nil || t.diff != nil || a.doc() != t.doc || t.doc.binary() {
		c.reply(id, nil, extbridge.Errorf(extbridge.NotFound, "There is no document in the current tab"))
		return
	}
	d := t.doc
	if d.root.len() > extbridge.MaxText {
		c.reply(id, nil, extbridge.Errorf(extbridge.TooLarge, "The document is over 1 MiB"))
		return
	}
	select {
	case c.work <- struct{}{}:
	default:
		c.reply(id, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return
	}
	root := d.root
	go func() {
		defer func() { <-c.work }()
		text, err := documentText(root)
		var carets []cursor
		if err == nil {
			carets, err = extensionCarets(text, list)
		}
		if err != nil {
			c.reply(id, nil, err)
			return
		}
		c.post(func(a *app) {
			// The version in the origin also covers the text.
			if r.origin != a.extensionOrigin() || !a.undisturbed() || d.src.ready != nil {
				c.reply(id, nil, extbridge.Errorf(extbridge.UserMoved, "The user went on to something else"))
				return
			}
			for i, v := range carets {
				carets[i] = cursor{d.boundary(v.Anchor), d.boundary(v.Head)}
			}
			d.rememberSelection()
			d.set(carets[0])
			d.carets = carets
			a.focus = "code"
			a.reveal()
			a.paint = true
			r.origin = a.extensionOrigin()
			c.reply(id, nil, nil)
		})
	}()
}

// The main one is the first in the API and the last in a document.
func extensionCarets(text string, list []extbridge.Range) ([]cursor, error) {
	edits := make([]extbridge.Edit, len(list))
	for i, v := range list {
		edits[i].Range = v
	}
	ops, err := extensionEdits(text, edits)
	if err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "Selections must be inside the document, without overlaps or a common start")
	}
	first := list[0].Start
	carets := make([]cursor, 0, len(ops))
	var main cursor
	for _, op := range ops {
		v := cursor{op.a, op.b}
		if len(ops) == 1 || extensionPosition(text, op.a) == first {
			main = v
		} else {
			carets = append(carets, v)
		}
	}
	return append(carets, main), nil
}

// A generated draft is literal, including dollar signs. Construct its tree
// and initial undo history off the window thread before giving it a tab.
func (c *extensionClient) insertFor(a *app, m extbridge.Message, run uint64, text string) {
	r := c.running(a, m, run)
	if r == nil {
		return
	}
	if m.Method == "documents.insertSnippet" {
		d := a.doc()
		if d == nil || d.readOnly || d.binary() || a.gitPreviewOpen() || d.src.ready != nil || len(d.carets) != 1 || text == "" {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Use a nonempty snippet in an editable text tab with one cursor"))
			return
		}
		if !a.expandTemplate(text, true) {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "The expanded snippet exceeds 64 KiB or 1,000 fields"))
			return
		}
		a.paint = true
		a.focus = "code"
		r.origin = a.extensionOrigin()
		c.reply(m.ID, nil, nil)
		return
	}
	if r.createdDraft || a.syncUI.editor != nil {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Only one new draft per command, outside a merge"))
		return
	}
	select {
	case c.work <- struct{}{}:
	default:
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return
	}
	r.createdDraft = true
	origin := r.origin
	go func() {
		defer func() { <-c.work }()
		d := blankDocument("")
		if text != "" {
			d.apply([]change{{0, 0, text}}, false)
			d.set(point(0))
		}
		c.post(func(a *app) {
			if c.running(a, m, run) == nil {
				return
			}
			if origin != a.extensionOrigin() || a.syncUI.editor != nil {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.UserMoved, "The active tab changed"))
				return
			}
			a.openUntitled(d)
			r.origin = a.extensionOrigin()
			c.reply(m.ID, nil, nil)
		})
	}()
}
