package main

import "slices"

type tabMenuAction struct {
	treeAction
	shortcut string
	disabled bool
}

func (a *app) openTabMenu(x, y int) {
	m := &treeMenu{x: x, y: y, selected: -1}
	reopen := tabMenuAction{treeAction{"reopenTab", "Reopen closed tab", iconClock}, "Ctrl+Shift+T", len(a.nav.closed) == 0}
	if area, ok := a.tabAt(x, y); ok && area.idx < len(a.Tabs) {
		m.tab = a.Tabs[area.idx]
		pin := "Pin tab"
		if m.tab.Pinned {
			pin = "Unpin tab"
		}
		right := slices.ContainsFunc(a.Tabs[area.idx+1:], a.canCloseSaved)
		others := right || slices.ContainsFunc(a.Tabs[:area.idx], a.canCloseSaved)
		m.tabs = []tabMenuAction{
			{treeAction{"pinTab", pin, iconPin}, "", false},
			{treeAction{"revealFile", "Reveal file in tree", iconFolder}, "Ctrl+Shift+E", false},
			{treeAction{"closeTab", "Close tab", iconClose}, "Ctrl+W", a.busy(m.tab)},
			{treeAction{"closeRight", "Close tabs to the right", iconCloseRight}, "", !right},
			{treeAction{"closeOthers", "Close all other tabs", iconCloseOthers}, "", !others},
			reopen,
		}
	} else {
		m.tabs = []tabMenuAction{reopen}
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
	case "closeTab":
		a.removeTab(i, false)
	case "closeRight":
		a.closeSavedFrom(i+1, target)
	case "closeOthers":
		a.closeSavedFrom(0, target)
	}
}
