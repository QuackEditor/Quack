package main

import (
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func (p *extensionPage) bindActions(owner *installedExtension, actions []extbridge.PageAction) error {
	p.projectImages = owner != nil && owner.Permissions.Project == "read"
	if len(actions) == 0 {
		return nil
	}
	invalid := extbridge.Errorf(extbridge.InvalidArgument, "Use up to 20 labeled actions with a declared command or a project location")
	if owner.API < 4 || len(actions) > 20 {
		return invalid
	}
	for _, v := range actions {
		if v.Label == "" || extensionText(v.Label, 80) != v.Label {
			return invalid
		}
		if v.Command != "" {
			if _, ok := owner.Commands[v.Command]; !ok || v.Path != "" || v.Position != nil {
				return invalid
			}
		} else {
			name := filepath.FromSlash(v.Path)
			if !extensionPath(name) || name == "." || filepath.Clean(name) != name {
				return invalid
			}
			if pos := v.Position; pos != nil && (pos.Line < 0 || pos.Character < 0 || pos.Line > 1<<30 || pos.Character > 1<<30) {
				return invalid
			}
		}
	}
	p.owner, p.actions = owner, actions
	return nil
}

type pageButton struct {
	box
	label string
	index int
}

func (p *extensionPage) visibleActions() []extbridge.PageAction {
	if l := p.card.markdown; l != nil && l.blocked && !p.remoteImages {
		return append(p.actions[:len(p.actions):len(p.actions)], extbridge.PageAction{Label: "Load remote images"})
	}
	return p.actions
}

func (a *app) pageButtons(p *extensionPage) []pageButton {
	actions := p.visibleActions()
	if len(actions) == 0 {
		return nil
	}
	right := a.revisionClose().x - 4
	makeButton := func(x int, s string, i int) pageButton {
		w := 16 + a.width(&a.small, s)
		return pageButton{box{x - w, a.barHeight() + 3, w, revisionBar - 6}, s, i}
	}
	list := make([]pageButton, len(actions))
	x := right
	for i := len(list) - 1; i >= 0; i-- {
		list[i] = makeButton(x, actions[i].Label, i)
		x = list[i].x - 4
		if x < a.Width+90 {
			return []pageButton{makeButton(right, "Actions…", -1)}
		}
	}
	return list
}

// Only the native buttons can dispatch actions. No links in the Markdown
// are interpreted as commands and the page never holds a command open.
func (a *app) pageAction(p *extensionPage, i int) {
	if a.page() != p || !a.undisturbed() {
		return
	}
	if i == len(p.actions) && i < len(p.visibleActions()) {
		p.remoteImages, p.key, a.paint = true, pageKey{}, true
		return
	}

	if i < 0 {
		actions := p.visibleActions()
		list := make([]menuAction, len(actions))
		for j, v := range actions {
			list[j] = choice(iconExtension, v.Label, func() { a.pageAction(p, j) })
		}
		a.syncMenu(choice(iconExtension, p.title, nil), list...)
		return
	}
	if a.extensions.byID(p.extension) != p.owner || p.owner == nil || i >= len(p.actions) {
		return
	}
	if proposal := p.preview; proposal != nil {
		if i == 0 && p.truncated {
			a.message("The diff is too long to display. Widen the window or preview fewer edits.")
			return
		}
		if i == 0 && p.measuring() {
			a.message("Wait for the preview to finish loading")
			return
		}
		a.closePage()
		if i != 0 {
			return
		}
		d := a.doc()
		if d == nil || d != proposal.doc || a.privateToolFile() || d.version != proposal.version || d.readOnly || d.src.ready != nil || a.gitPreviewOpen() {
			a.message("The document changed. Preview the edits again.")
			return
		}
		d.applyLineEdits(proposal.ops)
		a.extensionEdited()
		return
	}
	v := p.actions[i]
	if v.Command != "" {
		for _, c := range a.extensions.commands {
			if c.ext == p.owner && !c.view && c.id == v.Command {
				if p.tab == nil {
					a.closePage()
				}
				a.startExtension(c)
				return
			}
		}
		return
	}
	if p.opening != nil {
		return
	}
	dir, name := a.root, filepath.FromSlash(v.Path)
	done := make(chan func(), 1)
	p.opening = done
	go func() {
		err := checkExtensionFile(dir, name)
		done <- func() {
			if a.page() != p || !a.undisturbed() || a.extensions.byID(p.extension) != p.owner {
				return
			}
			if err != nil {
				a.message(err.Error())
				return
			}
			if p.tab == nil {
				a.closePage()
			}
			a.openExtensionLocation(name, v.Position)
			if p.tab != nil && v.Path == p.tab.Path && a.activeName() == name {
				a.keepPreview()
			}
		}
		postWake()
	}()
}
