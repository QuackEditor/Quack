package main

import (
	"path/filepath"
	"slices"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The path identifies the preview, not a document to load. Keep the two
// tabs distinct even when the file is a replaceable single-click preview.
func (a *app) showPageTab(p *extensionPage, run *extensionRun, spec *extbridge.PageTab) error {
	owner := run.ext
	name := filepath.FromSlash(spec.Path)
	_, declared := owner.Commands[spec.Refresh]
	if owner.API < 4 || len(name) > 4096 || !extensionPath(name) || name == "." || filepath.Clean(name) != name ||
		filepath.ToSlash(name) != spec.Path || spec.Refresh != "" && !declared {
		return extbridge.Errorf(extbridge.InvalidArgument, "Use a project path and a declared refresh command")
	}
	p.owner, p.tab = owner, spec
	current := a.current()
	source, index := -1, -1
	for i, t := range a.Tabs {
		if !t.Untitled && t.Name == name {
			source = i
		}
		if old := t.page; old != nil && old.web == nil && old.extension == p.extension && old.tab.Path == spec.Path {
			index = i
			p.wantRow = max(old.card.row, old.wantRow)
			a.releaseHoverCard(&old.card)
			t.page = p
		}
	}
	if index == -1 {
		if run.openedPage {
			return extbridge.Errorf(extbridge.InvalidArgument, "Open at most one new page tab per command")
		}
		run.openedPage = true
		index = min(a.Active+1, len(a.Tabs))
		if source >= 0 {
			index = source + 1
		}
		// A synthetic name keeps tab navigation unique without colliding with files.
		t := &tab{
			Name:     "\x00page:" + p.extension + ":" + spec.Path,
			Title:    "Preview: " + extensionText(filepath.Base(name), 100),
			Untitled: true, page: p,
		}
		a.Tabs = slices.Insert(a.Tabs, index, t)
		if a.Active >= index && len(a.Tabs) > 1 {
			a.Active++
		}
	}
	if source >= 0 {
		a.Tabs[source].Preview = false
	}
	if current != a.Tabs[index] || a.extensions.page != nil {
		a.dismissHover()
		a.showTab(index)
	} else {
		a.paint = true
	}
	return nil
}

// Display the cached page immediately. The extension can replace it only
// while this tab still has focus, just like a user-invoked command.
func (a *app) refreshPageTab(p *extensionPage) {
	if p.web != nil || p.tab.Refresh == "" || !a.undisturbed() || !a.extensionAllowed(p.owner) || a.extensions.byID(p.extension) != p.owner {
		return
	}
	target := &extbridge.CommandTarget{Kind: "tab", Path: p.tab.Path}
	p.refresh = a.launchExtension(p.owner, p.owner.Name, extbridge.RunCommand, extbridge.Run{Command: p.tab.Refresh, Target: target})
}

func (a *app) releasePage(p *extensionPage) {
	a.releaseHoverCard(&p.card)
	p.opening = nil
	if r := a.extensions.runs[p.refresh]; r != nil {
		r.cancelled = true
		a.cancelExtension(p.refresh)
	}
	p.refresh = 0
}

// A rescan replaces the manifest objects. Keep actions bound to the approved
// owner and remove tabs whose extension is gone or no longer allowed.
func (a *app) resolvePageTabs() {
	for i := len(a.Tabs) - 1; i >= 0; i-- {
		p := a.Tabs[i].page
		if p == nil || p.web != nil {
			continue
		}
		x := a.extensions.byID(p.extension)
		if x == nil || !a.extensionAllowed(x) || x.grant() != p.owner.grant() {
			a.removeTab(i, false)
			continue
		}
		p.owner, p.iconSource = x, ""
	}
}
