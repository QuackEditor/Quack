package main

import "slices"

type tabMenuAction struct {
	treeAction
	shortcut string
	disabled bool
}

func (a *app) openTabMenu(x, y int) {
	i := -1
	if area, ok := a.tabAt(x, y); ok {
		i = area.idx
	}
	a.openTabMenuAt(x, y, i)
}

func (a *app) openTabMenuAt(x, y, i int) {
	m := &treeMenu{x: x, y: y, selected: -1}
	reopen := tabMenuAction{treeAction{"reopenTab", "Reopen Closed Tab", iconClock}, "Ctrl+Shift+T", len(a.nav.closed) == 0}
	if i >= 0 && i < len(a.Tabs) {
		m.tab = a.Tabs[i]
		pin := "Pin Tab"
		if m.tab.Pinned {
			pin = "Unpin Tab"
		}
		tabs := a.Tabs
		if a.grouped() && slices.Contains(a.groups.focus.tabs, m.tab) {
			tabs = a.groups.focus.tabs
			i = slices.Index(tabs, m.tab)
		}
		right := slices.ContainsFunc(tabs[i+1:], a.canCloseInGroup)
		others := right || slices.ContainsFunc(tabs[:i], a.canCloseInGroup)
		m.tabs = []tabMenuAction{
			{treeAction{"pinTab", pin, iconPin}, "", false},
			{treeAction{"revealFile", "Reveal File in Tree", iconFolder}, "Ctrl+Shift+E", m.tab.Untitled},
			{treeAction{"copyPath", "Copy Path", iconClipboard}, "", m.tab.Untitled && (m.tab.diff == nil || m.tab.path() == "")},
			{treeAction{"closeTab", "Close Tab", iconClose}, "Ctrl+W", a.busy(m.tab)},
			{treeAction{"closeRight", "Close Tabs to the Right", iconCloseRight}, "", !right},
			{treeAction{"closeOthers", "Close All Other Tabs", iconCloseOthers}, "", !others},
			reopen,
		}
		if m.tab.diff == nil && m.tab.page == nil {
			m.tabs = append(m.tabs,
				tabMenuAction{treeAction{"splitRight", "Split Editor Right", iconSplitRight}, "Ctrl+Alt+\\", false},
				tabMenuAction{treeAction{"splitDown", "Split Editor Down", iconSplitDown}, "Ctrl+Alt+-", false})
			if a.grouped() {
				m.tabs = append(m.tabs,
					tabMenuAction{treeAction{"moveGroup", "Move Tab to Next Editor Group", iconMoveGroup}, "Ctrl+Alt+Shift+PageDown", false},
					tabMenuAction{treeAction{"joinGroups", "Join All Editor Groups", iconJoinGroups}, "", false})
			}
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
	case "splitRight", "splitDown", "moveGroup":
		a.switchTab(i)
		if mode == "moveGroup" {
			a.cycleGroup(1, true)
		} else {
			a.splitEditor(mode == "splitDown")
		}
	case "joinGroups":
		a.groupKey(joinEditors)
	case "pinTab":
		a.pinTab(target)
	case "revealFile":
		a.revealEntry(target.Name)
	case "copyPath":
		a.copyEntryPath(target.path())
	case "closeTab":
		a.removeTab(i, false)
	case "closeRight":
		a.requestCloseGroup(i+1, target)
	case "closeOthers":
		a.requestCloseGroup(0, target)
	}
}
