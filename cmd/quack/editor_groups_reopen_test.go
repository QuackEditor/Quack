package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEditorGroupReopenShared(t *testing.T) {
	a := previewApp(t)
	a.w, a.h = 1450, 650
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(strings.Repeat("hello world\n", 200)), 0600))
	a.open("a.go")
	a.typed("draft")
	shared, d := a.current(), a.doc()
	d.set(point(2))
	d.row = 15
	a.splitEditor(false)
	a.layoutGroups()
	left, right := a.groups.root.first.leaf, a.groups.focus
	d.set(cursor{4, 8})
	d.row = 66
	a.openMode("b.go", false)
	a.switchTab(0)
	press(a, "W", ctrl)
	if a.groups.focus != right || a.activeName() != "b.go" || len(a.nav.closed) != 1 {
		t.Fatal("duplicate close was not recorded")
	}
	press(a, "T", ctrl|shift)
	if a.groups.focus != right || a.current() != shared || a.doc() != d || len(a.Tabs) != 2 || !d.dirty() ||
		right.tabs[0] != shared || d.main() != (cursor{4, 8}) || d.row != 66 || len(a.nav.closed) != 0 {
		t.Fatal("shortcut did not restore the shared view in place", a.activeName(), d.main(), d.row)
	}
	a.focusGroup(left, shared)
	if d.main() != point(2) || d.row != 15 {
		t.Fatal("reopen changed the other group's selection or viewport", d.main(), d.row)
	}
}

func TestEditorGroupReopenBackgroundMenu(t *testing.T) {
	a := tabApp(t, 600)
	a.w, a.h = 1600, 800
	shared := a.current()
	a.doc().set(point(1))
	a.splitEditor(false)
	left, right := a.groups.root.first.leaf, a.groups.focus
	a.doc().set(point(8))
	a.focusGroup(left, a.Tabs[1])
	// The right view owns the live document. Close the background view
	// on the left and reopen through empty space on that same tab bar.
	a.chooseTabAction(shared, "closeTab")
	a.layoutGroups()
	a.focusGroup(right, shared)
	a.mouse(event{kind: evDown, button: 3, x: left.area.x + 300, y: left.area.y + bar/2})
	if a.treeMenu == nil || a.treeMenu.disabled(0) {
		t.Fatal("reopen missing in group menu")
	}
	clickTabAction(t, a, 0)
	if a.groups.focus != left || a.current() != shared || a.doc().main() != point(1) ||
		len(a.Tabs) != 4 || shared.parked[right].Carets[0] != point(8) {
		t.Fatal("menu did not restore the parked view")
	}
}

func TestEditorGroupReopenHistory(t *testing.T) {
	a := tabApp(t, 600)
	a.splitEditor(false)
	left, right := a.groups.root.first.leaf, a.groups.focus
	a.moveGroupTab(left, right, a.Tabs[2], 1)
	a.removeTab(a.Active, false) // c.go on the right
	a.focusGroup(left, a.Tabs[1])
	a.removeTab(a.Active, false) // b.go on the left
	a.focusGroup(right, right.selected)
	a.reopenTab()
	if a.activeName() != "c.go" || a.groups.focus != right || len(a.nav.closed) != 1 {
		t.Fatal("did not prefer the focused group's history", a.activeName())
	}
	// Open b.go on the right before reopening its closed view on the left.
	a.open("b.go")
	b := a.current()
	a.focusGroup(left, left.selected)
	a.reopenTab()
	if a.groups.focus != left || a.current() != b || b.Preview || !slices.Contains(right.tabs, b) || len(a.Tabs) != 4 {
		t.Fatal("reopen jumped to the other group or duplicated the draft")
	}
}

func TestEditorGroupReopenLastView(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.splitEditor(true)
	a.groups.root.share = .63
	a.doc().set(point(6))
	a.removeTab(a.Active, false)
	if a.groups != nil {
		t.Fatal("empty group should collapse")
	}
	a.reopenTab()
	if a.groups == nil || !a.groups.root.down || a.groups.root.share != .63 || a.groups.focus != a.groups.root.second.leaf ||
		a.doc().main() != point(6) || len(a.Tabs) != 1 {
		t.Fatal("lost the closed split")
	}
	a.openMode("b.go", false)
	a.removeTab(0, false)
	a.removeTab(a.Active, false)
	a.reopenTab()
	if a.groups == nil || a.activeName() != "b.go" || a.groups.root.first.leaf.selected.Name != "a.go" {
		t.Fatal("lost the group of a closed non-shared file")
	}
}

func TestEditorGroupReopenAfterRestart(t *testing.T) {
	a := previewApp(t)
	a.session.capture = a.captureWorld
	a.open("a.go")
	a.doc().set(point(1))
	a.splitEditor(false)
	a.doc().set(point(6))
	a.openMode("b.go", false)
	a.chooseTabAction(a.current(), "closeOthers")
	if len(a.nav.closed) != 1 {
		t.Fatal("bulk close lost shared view")
	}
	must(t, a.persist())
	root := a.root
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	a.loadGroups()
	a.recallWorld(s.World)
	right := a.groups.root.second.leaf
	a.reopenTab()
	if a.groups.focus != right || a.activeName() != "a.go" || a.doc().main() != point(6) || len(right.tabs) != 2 {
		t.Fatal("closed view did not survive restart")
	}
	a.cycleGroup(-1, false)
	if a.doc().main() != point(1) {
		t.Fatal("overwrote the left view")
	}
}

func TestEditorGroupReopenNested(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.splitEditor(false)
	a.splitEditor(true)
	a.cycleGroup(1, false)
	a.doc().set(point(3))
	a.removeTab(a.Active, false)
	if a.groups == nil || !a.groups.root.down {
		t.Fatal("expected the surviving vertical stack")
	}
	a.reopenTab()
	n := a.groups.root
	if n.down || !n.second.down || n.first.leaf != a.groups.focus || a.doc().main() != point(3) || len(a.Tabs) != 1 {
		t.Fatal("reopening a side pane split the surviving stack")
	}
	// Closing the lower right view can land in the left pane because it
	// also has the file open. The missing pane still belongs on the right.
	a.cycleGroup(-1, false)
	a.doc().set(point(7))
	press(a, "W", ctrl)
	press(a, "T", ctrl|shift)
	n = a.groups.root
	if !n.second.down || n.second.second.leaf != a.groups.focus || a.doc().main() != point(7) || len(a.Tabs) != 1 {
		t.Fatal("reopen missed the lower right group after focus moved left")
	}
}

func TestEditorGroupReopenUntitled(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	a.typed("draft")
	untitled := a.current()
	a.splitEditor(false)
	a.openMode("b.go", false)
	a.removeTab(0, false)
	a.reopenTab()
	if a.current() != untitled || a.groups.focus != a.groups.root.second.leaf {
		t.Fatal("untitled view not restored")
	}
	checkText(t, a, "draft")
	a.removeTab(0, false)
	a.cycleGroup(-1, false)
	a.removeTab(0, true)
	if len(a.nav.closed) != 0 {
		t.Fatal("discarded untitled file left a stale reopen action")
	}
}
