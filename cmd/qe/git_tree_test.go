package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func gitTreeApp(t *testing.T) *app {
	t.Helper()
	a := previewApp(t)
	must(t, os.MkdirAll(filepath.Join(a.root, "src", "lib"), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, "src", "lib", "x.go"), []byte("package lib\n"), 0600))
	a.git.gitStatus = parseGitStatus("# branch.head main\x00? src/lib/x.go\x00! b.go\x001 .D N... 1 1 0 h i gone/y.go\x001 M. N... 1 1 1 h i a.go\x00", "")
	a.rebuild()
	return a
}

func TestGitTreeReview(t *testing.T) {
	a := gitTreeApp(t)
	a.Expanded["src"] = true
	a.rebuild()
	a.TreeRow, a.treeSelect = 1.25, 1
	before := slices.Clone(a.entries)
	a.focus = "search"
	a.search.set("project")
	a.scheduleSearch()
	press(a, "G", ctrl|shift)
	want := []entry{
		{dir: true},
		{name: "gone", dir: true, depth: 1}, {name: filepath.Join("gone", "y.go"), depth: 2},
		{name: "src", dir: true, depth: 1}, {name: filepath.Join("src", "lib"), dir: true, depth: 2},
		{name: filepath.Join("src", "lib", "x.go"), depth: 3},
		{dir: true, staged: true}, {name: "a.go", depth: 1, staged: true},
	}
	if a.git.count != 3 || a.gitView == nil || !slices.Equal(a.entries, want) || a.focus != "tree" || a.searchBusy() || a.searchMode() {
		t.Fatalf("filtered tree: %+v, %d paths, focus %q", a.entries, a.git.count, a.focus)
	}
	if a.sidebarList().pos == &a.TreeRow || a.sidebarList().offset() != 0 {
		t.Fatal("filter reused normal scroll position")
	}
	a.openEntry(2)
	if a.current() != nil || a.review == nil || a.notice != "" {
		t.Fatal("attempted to open a deletion")
	}
	press(a, "Down", 0)
	if a.activeName() != want[5].name || a.treeSelect != 5 || a.focus != "tree" || !a.current().Preview {
		t.Fatal("arrow did not preview the first available file")
	}
	press(a, "Down", 0)
	if a.review == nil || a.review.item.name != "a.go" || len(a.Tabs) != 1 || a.focus != "tree" {
		t.Fatal("preview was not reused")
	}
	press(a, "Up", 0)
	press(a, "Return", 0)
	if a.activeName() != want[5].name || a.focus != "code" || a.gitView == nil {
		t.Fatal("Enter should focus the preview without leaving the filter")
	}
	a.typed("draft")
	press(a, "F8", 0)
	if a.review == nil || a.review.item.name != "a.go" || a.focus != "review" || len(a.Tabs) != 1 || !a.Tabs[0].dirty() {
		t.Fatal("F8 replaced the edited tab")
	}
	a.openEntry(3)
	if a.expanded(want[3]) || !a.Expanded["src"] || len(a.entries) != 6 {
		t.Fatal("filtered folder collapse leaked into the session")
	}
	press(a, "Escape", 0)
	if a.gitView != nil || a.TreeRow != 1.25 || a.treeSelect != 1 || !slices.Equal(a.entries, before) || len(a.Expanded) != 1 || !a.Expanded["src"] {
		t.Fatal("Escape did not restore the original tree")
	}
}

func TestGitTreeNavigation(t *testing.T) {
	for _, profile := range keyboardModes {
		t.Run(profile, func(t *testing.T) {
			a := gitTreeApp(t)
			a.prefs.KeyboardMode = profile
			x := filepath.Join("src", "lib", "x.go")
			press(a, "F8", shift)
			if a.activeName() != "a.go" || a.focus != "code" {
				t.Fatal("expected last available change")
			}
			press(a, "F8", 0)
			if a.activeName() != x || !a.Expanded["src"] || !a.Expanded[filepath.Dir(x)] || a.entries[a.treeSelect].name != x || a.gitView != nil {
				t.Fatal("F8 failed to wrap and reveal the file in the normal tree")
			}
			press(a, "G", ctrl|shift)
			if a.gitView == nil || a.focus != "tree" || a.entries[a.treeSelect].name != x {
				t.Fatal("shortcut did not focus the active file")
			}
			a.openEntry(3)
			press(a, "F8", shift)
			press(a, "F8", 0)
			if a.activeName() != x || !a.expanded(entry{name: "src", dir: true, depth: 1}) || a.entries[a.treeSelect].name != x || a.focus != "tree" {
				t.Fatal("F8 did not reopen the collapsed parent")
			}
			press(a, "Return", 0)
			press(a, "Escape", 0)
			if a.gitView != nil {
				t.Fatal("could not exit filter from editor")
			}
		})
	}
}

func TestGitTreeStatusButtonAndRefresh(t *testing.T) {
	a := gitTreeApp(t)
	// Use the real status layout, including the redraw between press
	// and release when the editor has no document.
	a.scale, a.palette = 1, &themes[0]
	a.full()
	a.icons[iconBranch], a.icons[iconGitDiff] = box{w: 20, h: 20}, box{w: 20, h: 20}
	a.disks[5] = box{w: 10, h: 10}
	a.small.glyphs = make(map[rune]glyph)
	for r := ' '; r <= '~'; r++ {
		a.small.glyphs[r] = glyph{at: box{w: 7, h: 12}, advance: 7}
	}
	a.drawStatus()
	b := a.status.git
	if b.x < 34+a.width(&a.small, a.git.branch) || b.w == 0 || b.y != a.contentBottom() {
		t.Fatal("missing filter beside the branch", b)
	}
	mouse := func(kind, x int) {
		a.mouse(event{kind: kind, button: 1, x: x, y: b.y + b.h/2})
		a.drawStatus()
	}
	mouse(evDown, b.x+8)
	mouse(evUp, b.x-1)
	if a.gitView != nil {
		t.Fatal("release outside the button toggled the filter")
	}
	mouse(evDown, b.x+8)
	mouse(evUp, b.x+8)
	if a.gitView == nil || a.current() != nil {
		t.Fatal("button requires an open tab")
	}
	refresh := func(data string, id byte) {
		status := parseGitStatus(data, "")
		status.digest[0] = id
		a.git.result = make(chan gitStatus, 1)
		a.git.result <- status
		a.pollGit(time.Now())
	}
	refresh("# branch.head main\x00", 1)
	if a.gitView == nil || len(a.entries) != 2 || a.git.count != 0 {
		t.Fatal("commit did not empty the open filter")
	}
	refresh("# branch.head main\x00? c.go\x00", 2)
	if len(a.entries) != 3 || a.entries[1].name != "c.go" || a.git.count != 1 {
		t.Fatal("new status did not invalidate the cached tree")
	}
	mouse(evDown, b.x+8)
	mouse(evUp, b.x+8)
	if a.gitView != nil || len(a.entries) != 5 {
		t.Fatal("second click did not restore tree")
	}
	choose(t, a, "toggle git changes", toggleGitView)
	refresh("", 3)
	if a.gitView != nil || len(a.entries) != 5 {
		t.Fatal("lost Git status left a stale filter")
	}
}
