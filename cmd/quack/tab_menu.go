package main

import "slices"

type tabMenuAction struct {
	treeAction
	shortcut string
	disabled bool
}

func (a *app) openTabMenu(x, y int) {
	m := &treeMenu{x: x, y: y, selected: -1}
	reopen := tabMenuAction{treeAction{"reopenTab", "Reopen Closed Tab", iconClock}, "Ctrl+Shift+T", len(a.nav.closed) == 0}
	if area, ok := a.tabAt(x, y); ok && area.idx < len(a.Tabs) {
		m.tab = a.Tabs[area.idx]
		pin := "Pin Tab"
		if m.tab.Pinned {
			pin = "Unpin Tab"
		}
		right := slices.ContainsFunc(a.Tabs[area.idx+1:], a.canCloseSaved)
		others := right || slices.ContainsFunc(a.Tabs[:area.idx], a.canCloseSaved)
		m.tabs = []tabMenuAction{
			{treeAction{"pinTab", pin, iconPin}, "", false},
			{treeAction{"revealFile", "Reveal File in Tree", iconFolder}, "Ctrl+Shift+E", m.tab.Untitled},
			{treeAction{"copyPath", "Copy Path", iconClipboard}, "", m.tab.Untitled},
			{treeAction{"closeTab", "Close Tab", iconClose}, "Ctrl+W", a.busy(m.tab)},
			{treeAction{"closeRight", "Close Tabs to the Right", iconCloseRight}, "", !right},
			{treeAction{"closeOthers", "Close All Other Tabs", iconCloseOthers}, "", !others},
			reopen,
		}
	} else {
		m.tabs = []tabMenuAction{reopen}
	}
	if m.tab != nil && !m.tab.Untitled && m.tab.diff == nil {
		a.addExtensionMenu(m, "tab", m.tab.Name, false)
	}
	a.treeMenu = m
}

func (a *app) chooseTabAction(target *tab, mode string) {
	if mode == "reopenTab" {
		a.reopenTab()
		return
	}
	// A save can finish and close a tab while the menu is open.
	i := slices.Index(a.Tabs, target)
	if i < 0 {
		return
	}
	switch mode {
	case "pinTab":
		a.pinTab(target)
	case "revealFile":
		a.revealEntry(target.Name)
	case "copyPath":
		a.copyEntryPath(target.Name)
	case "closeTab":
		a.removeTab(i, false)
	case "closeRight":
		a.closeSavedFrom(i+1, target)
	case "closeOthers":
		a.closeSavedFrom(0, target)
	}
}
