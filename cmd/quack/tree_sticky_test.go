package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func stickyTreeApp(t *testing.T) *app {
	t.Helper()
	a := previewApp(t)
	a.h = 400
	a.prefs.ScrollSpeed = 0
	a.Expanded["cmd"] = true
	for _, dir := range []string{"cmd/quack", "cmd/tools", "docs"} {
		a.Expanded[filepath.FromSlash(dir)] = true
		path := filepath.Join(a.root, dir)
		must(t, os.MkdirAll(path, 0700))
		for i := range 20 {
			must(t, os.WriteFile(filepath.Join(path, fmt.Sprintf("%02d.go", i)), nil, 0600))
		}
	}
	a.rebuild()
	return a
}

func TestStickyTreeFolders(t *testing.T) {
	a := stickyTreeApp(t)
	p, _ := a.sidebarPanes()
	top, h := p.top(), p.stride
	check := func(level, index, y int) {
		t.Helper()
		if got, at, _ := a.stickyFolder(p, level); got != index || at != y {
			t.Fatalf("level %d at offset %d: got (%d, %d), want (%d, %d)", level, p.offset(), got, at, index, y)
		}
	}
	check(0, -1, 0)
	for _, offset := range []int{1, 7 * h, 13*h + h/2} {
		p.moveTo(p.pad + offset)
		check(0, 0, top)
		check(1, 1, top+h)
		check(2, -1, 0)
	}

	// The last file in quack pushes its header under cmd. Both the
	// remaining part of that header and the incoming folder are live.
	p.moveTo(p.pad + 20*h + h/2)
	check(0, 0, top)
	check(1, 1, top+h-h/2)
	boundary := top + 2*h - h/2
	for _, test := range []struct{ y, index int }{{top, 0}, {boundary - 1, 1}, {boundary, 22}} {
		a.mouse(event{kind: evDown, x: 60, y: test.y, button: 3})
		if a.treeMenu == nil || a.treeMenu.item != a.entries[test.index] {
			t.Fatalf("wrong context menu at y=%d: %+v", test.y, a.treeMenu)
		}
		press(a, "Escape", 0)
	}
	p.moveTo(p.pad + 22*h)
	check(0, 0, top)
	check(1, 22, top+h)

	// A top-level sibling displaces both headers in turn.
	p.moveTo(p.pad + 42*h + h/2)
	check(0, 0, top-h/2)
	check(1, -1, 0)
	p.moveTo(p.pad + 43*h + 1)
	check(0, 43, top)
	check(1, -1, 0)
}

func TestStickyTreeCollapseAndReveal(t *testing.T) {
	a := stickyTreeApp(t)
	p, _ := a.sidebarPanes()
	h := p.stride
	p.moveTo(p.pad + 9*h)
	a.focus, a.treeSelect = "tree", 11
	press(a, "Up", 0)
	if a.treeSelect != 10 || p.origin()+10*h < p.top()+2*h {
		t.Fatal("arrow navigation left the selection under a header")
	}
	a.beginNaming("rename", a.entries[9])
	if a.namingBox().y < p.top()+2*h {
		t.Fatal("rename field is hidden by a header")
	}
	a.endNaming(true)
	a.mouse(event{kind: evDown, x: 60, y: p.top() + h + 2, button: 1})
	if a.treeSelect != 1 || a.expanded(a.entries[1]) || p.origin() != p.top() || a.entries[2].name != filepath.FromSlash("cmd/tools") {
		t.Fatal("collapsing a pinned folder lost its place", a.treeSelect, p.origin(), a.entries[2])
	}
}

func TestStickyTreeGitSections(t *testing.T) {
	a := previewApp(t)
	a.h = 720
	data := "# branch.head main\x00"
	for i := range 30 {
		data += fmt.Sprintf("1 MM N... 1 1 1 h i src/lib/%02d.go\x00", i)
	}
	a.git.gitStatus = parseGitStatus(data, "")
	a.toggleGitView()
	work, staged := a.sidebarPanes()
	for _, p := range []sidebarPane{work, staged} {
		p.moveTo(6 * p.stride)
		for level := range 2 {
			index, y, _ := a.stickyFolder(p, level)
			if index != p.first+level || y != p.top()+level*p.stride {
				t.Fatal("header crossed Git section", p, index, y)
			}
		}
		p.height = 3 * p.stride
		if index, _, _ := a.stickyFolder(p, 1); index >= 0 {
			t.Fatal("headers took more than half of a short pane")
		}
	}
}

func TestStickyTreeSeparator(t *testing.T) {
	a := stickyTreeApp(t)
	prepareStatusPainter(a)
	a.files = a.small
	a.scrollCap = box{w: 5, h: 5}
	a.icons[iconScrollUp], a.icons[iconScrollDown] = a.icons[iconDown], a.icons[iconDown]
	// End the nested folder with a sibling file. The separator travels
	// from below both headers to just below the remaining parent.
	a.entries = append(a.entries[:22], a.entries[44:]...)
	for i := 22; i < len(a.entries) && a.entries[i].depth > 0; i++ {
		a.entries[i].name = filepath.Join("cmd", filepath.Base(a.entries[i].name))
	}
	p, _ := a.sidebarPanes()
	for _, dpi := range []scale{1, 1.25, 1.5, 1.65, 1.75, 2, 3} {
		a.scale = dpi
		low, high := dpi.px(p.top()+p.stride), dpi.px(p.top()+2*p.stride)
		boundary := dpi.px(p.top() + p.pad + 22*p.stride)
		for offset := boundary - high - 3; offset <= boundary-low+3; offset++ {
			*p.pos = position(offset) / position(dpi) / position(p.stride)
			a.list = a.list[:0]
			a.drawSidebarPane(p)
			want := clamp(boundary-offset, low, high)
			count := 0
			for _, q := range a.list {
				if q.color == a.border {
					count++
					if q.h != 1 || int(q.y) != want {
						t.Fatalf("scale %v offset %d: separator at %d, height %d, want one pixel at %d", dpi, offset, q.y, q.h, want)
					}
				}
			}
			if count != 1 {
				t.Fatalf("scale %v offset %d: got %d separators", dpi, offset, count)
			}
		}
	}
}

func TestEmptyTreeClickClearsSelection(t *testing.T) {
	a := previewApp(t)
	a.h = 500
	must(t, os.Mkdir(filepath.Join(a.root, "folder"), 0700))
	a.rebuild()
	p, _ := a.sidebarPanes()
	clickAt(a, 50, p.origin()+p.stride+2)
	name := a.activeName()
	if name == "" || a.treeSelect != 1 {
		t.Fatal("file not selected", name, a.treeSelect)
	}
	for _, y := range []int{p.origin() + p.count*p.stride, p.top()} {
		clickAt(a, 50, y)
		if a.focus != "tree" || a.treeSelect != -1 || a.activeName() != name {
			t.Fatal("empty click", y, a.focus, a.treeSelect, a.activeName())
		}
		press(a, "Return", 0)
		if a.treeSelect != -1 || a.Expanded["folder"] {
			t.Fatal("Enter opened a deselected folder")
		}
		press(a, "F2", 0)
		if a.naming != nil {
			t.Fatal("F2 targeted the active tab after deselection")
		}
		press(a, "Down", 0)
		if a.treeSelect != 0 {
			t.Fatal("skipped first row", a.treeSelect)
		}
	}
}
