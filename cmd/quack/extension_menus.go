package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// A single sidebar view can supply a recognizable default for the whole
// extension. Menu construction only uses native icons, without loading assets.
func (ext *installedExtension) viewIconName() string {
	if len(ext.Views) == 1 {
		for _, view := range ext.Views {
			return view.Icon
		}
	}
	return ""
}

func (c extensionCommand) menuIcon() symbol {
	name := c.ext.Commands[c.id].Icon
	if name == "" {
		name = c.ext.viewIconName()
	}
	if _, ok := viewIcons[name]; ok {
		return viewButtonIcon(name)
	}
	return iconExtension
}

// One extra row keeps the anchored menu within the window, even with many
// extensions. Resolve visibility entirely from the already loaded manifests.
func (a *app) addExtensionMenu(m *treeMenu, kind, name string, selection bool) {
	if a.remote != nil || !extensionPath(name) || len(a.extensions.commands) == 0 {
		return
	}
	suffix := strings.ToLower(filepath.Ext(name))
	var list []menuAction
	for _, c := range a.extensions.commands {
		if c.view {
			continue
		}
		spec := c.ext.Commands[c.id]
		targetKind := kind
		if selection && slices.Contains(spec.Menus, "selection") {
			targetKind = "selection"
		}
		if !slices.Contains(spec.Menus, targetKind) || kind != "folder" && spec.When != nil && !slices.Contains(spec.When.Extensions, suffix) {
			continue
		}
		target := &extbridge.CommandTarget{Kind: targetKind, Path: filepath.ToSlash(name)}
		list = append(list, choice(c.menuIcon(), c.name, func() {
			if a.extensions.byID(c.ext.ID) != c.ext || m.doc != nil && (m.doc != a.doc() || m.doc.version != m.version) || m.tab != nil && (!slices.Contains(a.Tabs, m.tab) || m.tab.Name != name) {
				return
			}
			a.startTarget(c, target)
		}))
	}
	if len(list) == 1 {
		m.extension = &list[0]
	} else if len(list) > 1 {
		more := choice(iconExtension, "Extensions…", func() { a.syncMenu(choice(iconExtension, "Extensions", nil), list...) })
		m.extension = &more
	}
}

func (a *app) pickManyFor(c *extensionClient, r *extensionRun, ask uint64, title string, items []extbridge.PickItem) {
	if len(items) == 0 {
		c.reply(ask, []int{}, nil)
		return
	}
	if title == "" {
		title = r.name
	}
	checked := make([]bool, len(items))
	var show func()
	show = func() {
		list := make([]menuAction, 1, len(items)+1)
		var selected []int
		for i, item := range items {
			if checked[i] {
				selected = append(selected, i)
			}
			list = append(list, checkChoice(checked[i], item.Label, func() { checked[i] = !checked[i]; show() }).noted(item.Note))
		}
		list[0] = choice(iconCheck, "Done", func() { c.answer(a, r, append([]int{}, selected...)) })
		a.syncMenu(choice(iconExtension, title, nil), list...)
		r.ask, r.picker = ask, a.picker
		a.picker.cancel = func() { c.answer(a, r, nil) }
	}
	show()
}

// Immutable after discovery. A document only checks its suffix when
// resolving its language, including after a rename or an extension reload.
type fileAssociations map[string]syntaxKind

func (s *extensionScan) addAssociations(x *installedExtension) {
	for suffix, lang := range x.FileAssociations {
		if s.associations == nil {
			s.associations = &fileAssociations{}
		}
		if _, exists := (*s.associations)[suffix]; exists {
			s.problems = append(s.problems, x.ID+" · Another pack already associates "+suffix)
			continue
		}
		(*s.associations)[suffix] = fences[lang]
	}
}

func (d *document) setAssociations(associations *fileAssociations) {
	d.associations = associations
	d.language = detectedLanguage{}
	d.symbols = nil
}

func (a *app) useFileAssociations() {
	if a.session == nil || a.remote != nil || a.session.associations == a.extensions.associations {
		return
	}
	a.session.associations = a.extensions.associations
	for _, t := range a.Tabs {
		if t.doc != nil {
			t.doc.setAssociations(a.session.associations)
		}
	}
	a.paint = true
}
