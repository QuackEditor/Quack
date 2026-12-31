package main

import (
	"os"
	"path/filepath"
	"testing"
)

func tabContext(t *testing.T, a *app, x int) *treeMenu {
	t.Helper()
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 3, x: x, y: tabMid})
	}
	if a.treeMenu == nil || a.treeMenu.tabs == nil || a.tabRow.drag != nil {
		t.Fatal("expected a tab bar menu without a drag")
	}
	return a.treeMenu
}

func clickTabAction(t *testing.T, a *app, i int) {
	t.Helper()
	row := a.treeMenuLayout().rows[i]
	for _, kind := range []int{evMouse, evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: row.x + 12, y: row.y + row.h/2})
		if kind != evUp && a.treeMenu == nil {
			t.Fatal("action fired before release")
		}
	}
}

func TestTabMenuCopyPath(t *testing.T) {
	a := tabApp(t, 500)
	active, target := a.current(), a.Tabs[1]
	x := a.tabs[1].x + 40
	m := tabContext(t, a, x)
	if m.tab != target || m.action(2).mode != "copyPath" || m.disabled(2) || a.current() != active {
		t.Fatal("Copy Path should target the background tab without selecting it")
	}
	a.key(event{key: "Escape"})
	target.Untitled = true
	if !tabContext(t, a, x).disabled(2) {
		t.Fatal("untitled tab offered Copy Path")
	}
}

func TestTabMenuBackgroundTab(t *testing.T) {
	a := tabApp(t, 500)
	active, target := a.current(), a.Tabs[1]
	target.Preview = true
	x := a.tabs[1].closeBox().x + 10
	m := tabContext(t, a, x)
	want := []string{"Pin Tab", "Reveal File in Tree", "Copy Path", "Close Tab", "Close Tabs to the Right", "Close All Other Tabs", "Reopen Closed Tab", "Split Editor Right", "Split Editor Down"}
	if m.tab != target || a.current() != active || m.count() != len(want) {
		t.Fatal("right click changed selection or targeted the wrong tab")
	}
	for i, label := range want {
		if m.action(i).label != label || m.divider(i) != (i == 3 || i == 6 || i == 7) {
			t.Fatal("wrong menu grouping", i, m.action(i))
		}
	}
	a.key(event{key: "F2"})
	if a.treeMenu != m || len(a.Tabs) != 4 {
		t.Fatal("tree shortcut activated a tab action")
	}
	clickTabAction(t, a, 0)
	if !target.Pinned || target.Preview || a.current() != active || a.checkpoint.IsZero() {
		t.Fatal("pinning the preview should keep it without switching tabs")
	}
	if tabContext(t, a, x).action(0).label != "Unpin Tab" {
		t.Fatal("missing unpin action")
	}
	a.key(event{key: "Down"})
	a.key(event{key: "Return"})
	if target.Pinned || target.Preview || a.current() != active {
		t.Fatal("unpin changed the active tab or restored preview mode")
	}
	target.doc.set(point(5))
	tabContext(t, a, x)
	clickTabAction(t, a, 3)
	if a.current() != active || len(a.Tabs) != 3 || a.Tabs[1].Name != "c.go" {
		t.Fatal("closed the wrong tab")
	}
	a.layoutTabs(500)
	m = tabContext(t, a, a.Width+480)
	if m.tab != nil || m.count() != 1 || m.action(0).label != "Reopen Closed Tab" || m.divider(0) {
		t.Fatal("empty space should only offer reopen")
	}
	clickTabAction(t, a, 0)
	if a.activeName() != "b.go" || a.doc().main() != point(5) || a.current().Preview {
		t.Fatal("reopen lost the closed tab's position")
	}
}

func TestTabMenuRevealFile(t *testing.T) {
	a := tabApp(t, 520)
	active := a.current()
	name := filepath.Join("src", "b.go")
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, name), []byte("package src\n"), 0600))
	a.openMode(name, false)
	a.activate(0)
	a.layoutTabs(520)
	a.animateTabs(a.tabRow.last.Add(tabResizeTime))
	a.layoutTabs(520)
	a.search.set("query")
	tabContext(t, a, a.tabs[1].x+40)
	clickTabAction(t, a, 1)
	if a.treeMenu != nil || a.current() != active || a.searchMode() || a.focus != "tree" {
		t.Fatal("revealing a background tab should focus the tree without changing the active file")
	}
	if !a.Expanded["src"] || a.treeSelect < 0 || a.entries[a.treeSelect].name != name {
		t.Fatal("expected the nested file, not the identically named root file")
	}
}

func TestTabMenuCloseGroups(t *testing.T) {
	a := tabApp(t, 500)
	target := a.Tabs[1]
	a.activate(3)
	tabContext(t, a, a.tabs[1].x+40)
	clickTabAction(t, a, 4)
	if len(a.Tabs) != 2 || a.Tabs[0].Name != "a.go" || a.current() != target || len(a.nav.closed) != 2 {
		t.Fatal("close right should keep the clicked tab and everything to its left")
	}
	a.layoutTabs(500)
	m := tabContext(t, a, a.tabs[1].x+40)
	if !m.disabled(4) || m.disabled(5) || m.disabled(6) {
		t.Fatal("wrong actions available on the last tab")
	}
	clickTabAction(t, a, 4)
	if a.treeMenu != m || len(a.Tabs) != 2 {
		t.Fatal("disabled action accepted a click")
	}
	clickTabAction(t, a, 6)
	if a.activeName() != "d.go" {
		t.Fatal("bulk close did not preserve reopen history")
	}
	a.layoutTabs(500)
	tabContext(t, a, a.tabs[1].x+40)
	clickTabAction(t, a, 5)
	if len(a.Tabs) != 1 || a.current() != target || a.Active != 0 {
		t.Fatal("close others should keep the clicked tab")
	}
}

func TestTabMenuProtectedTabs(t *testing.T) {
	a := tabApp(t, 500)
	draft, target, pinned := a.Tabs[0], a.Tabs[1], a.Tabs[3]
	a.typed("draft")
	pinned.Pinned = true
	tabContext(t, a, a.tabs[1].x+40)
	clickTabAction(t, a, 5)
	if a.dialog != "closeGroup" {
		t.Fatal("missing confirmation")
	}
	a.dialogAction(closeSave)
	if len(a.Tabs) != 3 || a.current() != draft || a.Tabs[1] != target || a.Tabs[2] != pinned {
		t.Fatal("bulk close lost a draft, pin or target")
	}
	a.layoutTabs(500)
	tabContext(t, a, a.tabs[0].x+40)
	clickTabAction(t, a, 3)
	if a.dialog != "close" || !draft.dirty() || a.treeMenu != nil {
		t.Fatal("direct close should prompt for unsaved changes")
	}
}

func TestTabMenuShortcuts(t *testing.T) {
	a := tabApp(t, 500)
	tabContext(t, a, a.tabs[2].x+40)
	a.key(event{ctrl: true, shift: true, key: "E"})
	if a.treeMenu != nil || a.focus != "tree" || a.treeSelect < 0 || a.entries[a.treeSelect].name != "c.go" || a.activeName() != "a.go" {
		t.Fatal("reveal shortcut should apply to the menu target")
	}
	tabContext(t, a, a.tabs[2].x+40)
	a.key(event{ctrl: true, key: "W"})
	if a.treeMenu != nil || len(a.Tabs) != 3 || a.activeName() != "a.go" || a.Tabs[2].Name != "d.go" {
		t.Fatal("close shortcut should apply to the menu target")
	}
	tabContext(t, a, a.Width+480)
	a.key(event{ctrl: true, shift: true, key: "T"})
	if a.treeMenu != nil || a.activeName() != "c.go" {
		t.Fatal("reopen shortcut should work in the tab bar menu")
	}
}

func TestTabMenuEmptyAndStale(t *testing.T) {
	a := previewApp(t)
	m := tabContext(t, a, a.Width+50)
	a.key(event{key: "Down"})
	a.key(event{key: "Return"})
	if a.treeMenu != m || m.count() != 1 || !m.disabled(0) || m.selected != -1 {
		t.Fatal("empty history should have no selectable actions")
	}
	a.key(event{key: "Escape"})
	a = tabApp(t, 500)
	tabContext(t, a, a.tabs[1].x+40)
	a.removeTab(1, false)
	clickTabAction(t, a, 5)
	if a.treeMenu != nil || len(a.Tabs) != 3 || a.Tabs[1].Name != "c.go" {
		t.Fatal("stale menu acted on a replacement tab")
	}
}

func TestTabBarWindowGrip(t *testing.T) {
	a := previewApp(t)
	a.win = &window{style: customFrame, layoutScale: 1}
	a.strip, _ = layoutBar(a.w, a.Width, bar, true, customFrame)
	x := a.strip.drag.x + 10
	if m := tabContext(t, a, x); m.count() != 1 || a.drag != "" {
		t.Fatal("right click started a window drag")
	}
	a.key(event{key: "Escape"})
	a.strip.buttons[newTabButton] = box{a.strip.drag.x - newTabWidth, 0, newTabWidth, bar}
	for _, b := range a.strip.buttons[saveButton:] {
		if b.w == 0 {
			continue // Only visible controls own clicks.
		}
		a.mouse(event{kind: evDown, button: 3, x: b.x + b.w/2, y: tabMid})
		if a.treeMenu != nil {
			t.Fatal("title bar control opened the tab menu")
		}
	}
}

func TestTabMenuFitsLabels(t *testing.T) {
	a := tabApp(t, 500)
	a.w = 1000
	// Wide enough that the longest labels overflow the default panel.
	for _, f := range []*face{&a.ui, &a.small} {
		f.glyphs = make(map[rune]glyph)
		for r := ' '; r <= '~'; r++ {
			f.glyphs[r] = glyph{advance: 12}
		}
	}
	m := tabContext(t, a, a.tabs[1].closeBox().x+10)
	l := a.treeMenuLayout()
	if l.panel.w <= 288 || l.panel.x < 6 || l.panel.x+l.panel.w > a.w-6 {
		t.Fatal("menu did not grow within the window", l.panel)
	}
	for i := range m.tabs {
		space := l.rows[i].w - 46
		if key := a.menuShortcut(i); key != "" {
			space -= a.width(&a.small, key) + 20
		}
		if label := m.action(i).label; a.fitName(&a.ui, label, space) != label {
			t.Fatal("truncated menu label", label)
		}
	}
}

func TestTabDiscardClicks(t *testing.T) {
	for _, button := range []int{1, 2} {
		a := tabApp(t, 500)
		a.typed("draft")
		b := a.tabClose(a.tabs[0].box)
		x := b.x + b.w/2
		if button == 2 {
			x = a.tabs[0].x + 40
		}
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, button: button, ctrl: button == 1, x: x, y: tabMid})
		}
		if a.dialog != "" || len(a.Tabs) != 3 || a.Tabs[0].Name != "b.go" {
			t.Fatal(button, a.dialog, len(a.Tabs))
		}
	}
}

func TestTabDiscardGroup(t *testing.T) {
	for _, mode := range []string{"closeRight", "closeOthers"} {
		a := tabApp(t, 500)
		for i := range a.Tabs {
			a.activate(i)
			a.typed("draft")
		}
		target := a.Tabs[1]
		a.chooseTabAction(target, mode)
		if a.dialog != "closeGroup" || a.closeFocus != closeCancel {
			t.Fatal(mode)
		}
		a.key(event{key: "Escape"})
		if len(a.Tabs) != 4 || a.dialog != "" {
			t.Fatal("cancel")
		}
		a.chooseTabAction(target, mode)
		a.dialogAction(closeDiscard)
		want := 1
		if mode == "closeRight" {
			want = 2
		}
		if len(a.Tabs) != want || a.current() != target || !target.dirty() || a.dialog != "" {
			t.Fatal(mode)
		}
	}
}
