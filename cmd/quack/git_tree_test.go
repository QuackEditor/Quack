package main

import (
	"fmt"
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

func TestFileTreeGitColors(t *testing.T) {
	a := &app{painter: &painter{}}
	a.git.folders = map[string]gitKind{"new": gitUntracked, "existing": gitUntracked}
	a.git.untrackedDirs = map[string]bool{"new": true}
	for i := range themes {
		a.palette = &themes[i]
		check := func(e entry, kind gitKind, label, marker ink) {
			t.Helper()
			if l, m := a.treeColors(e, kind); l != label || m != marker {
				t.Errorf("%s %q: got %x, %x, want %x, %x", a.palette.name, e.name, l, m, label, marker)
			}
		}
		file := entry{name: "new.go"}
		check(file, gitClean, a.fg, a.dim)
		check(file, gitIgnored, a.muted, a.muted)
		check(entry{name: "cache", dir: true}, gitIgnored, a.muted, a.muted)
		check(file, gitUntracked, a.gitNew, a.gitNew)
		check(entry{name: "new", dir: true}, gitUntracked, a.gitNew, a.gitNew)
		check(entry{name: "existing", dir: true}, gitUntracked, a.fg, a.gitNew)
		check(file, gitAdded, a.gitNew, a.gitNew)
		a.gitView = &gitView{}
		check(file, gitUntracked, a.gitNew, a.gitNew)
		a.gitView = nil
	}
}

func TestGitTreePanes(t *testing.T) {
	a := gitTreeApp(t)
	a.h = 600
	a.toggleGitView()
	click := func(x, y, button int) {
		a.mouse(event{kind: evDown, x: x, y: y, button: button})
		a.mouse(event{kind: evUp, x: x, y: y, button: button})
	}
	work, staged := a.sidebarPanes()
	bottom := a.contentBottom() - a.commitLayout().height
	if work.count != 5 || staged.count != 1 || work.top()+work.height != staged.header ||
		work.height != work.count*work.stride+2*treePad || staged.height != staged.stride+2*treePad || staged.top()+staged.height >= bottom {
		t.Fatal("short trees should group their rows above the free space", work, staged)
	}
	click(65, work.origin()+work.count*work.stride+1, 1)
	if a.treeSelect != -1 {
		t.Fatal("blank space in Unstaged hit a staged row")
	}
	click(65, staged.origin()+3, 3)
	if a.treeMenu == nil || !a.treeMenu.item.staged || a.treeMenu.action(0).label != "Unstage File" {
		t.Fatal("wrong context menu for staged row")
	}
	press(a, "Escape", 0)
	click(a.Width-17, staged.header+1, 1)
	work, staged = a.sidebarPanes()
	if staged.count != 0 || staged.height != 0 || staged.header != work.top()+work.height || work.count != 5 {
		t.Fatal("collapsed Staged should reduce to its header")
	}
	click(a.Width-17, staged.header+1, 1)
	click(a.Width-17, work.header+1, 1)
	work, staged = a.sidebarPanes()
	if work.count != 0 || work.top() != staged.header || staged.count != 1 || a.entries[staged.first].name != "a.go" {
		t.Fatal("collapsing Unstaged broke the staged tree")
	}
	click(65, staged.origin()+3, 1)
	defer a.closeReview()
	if a.review == nil || a.review.item != a.entries[staged.first] {
		t.Fatal("staged click did not open the review")
	}
}

func TestGitTreeScroll(t *testing.T) {
	a := previewApp(t)
	a.h = 520
	data := "# branch.head main\x00"
	for i := 0; i < 24; i++ {
		data += fmt.Sprintf("1 MM N... 1 1 1 h i %02d.go\x00", i)
	}
	a.git.gitStatus = parseGitStatus(data+"1 MM N... 1 1 1 h i a.go\x00", "")
	a.toggleGitView()
	defer a.closeReview()
	a.commit.set("\n\n\n\n\n")
	for _, h := range []int{520, 300} {
		a.h = h
		work, staged := a.sidebarPanes()
		bottom := a.commitLayout().field.y - 13
		if staged.top()+staged.height != bottom || bottom-staged.header != (bottom-work.header)/2 ||
			staged.height < staged.stride || work.height < work.stride || work.top()+work.height != staged.header {
			t.Fatal("overflowing trees should share the remaining space", h, work, staged)
		}
	}
	a.h = 520
	work, staged := a.sidebarPanes()
	a.prefs.ScrollSpeed = 0
	for _, p := range []sidebarPane{staged, work} {
		a.mouse(event{kind: evWheel, x: 24, y: p.top() + 5, dy: -2})
		if p.offset() != 2*p.stride || p == staged && work.offset() != 0 {
			t.Fatal("wheel moved the wrong tree", work.offset(), staged.offset())
		}
	}
	x := a.Width - scrollW/2
	start, height := staged.thumb()
	a.mouse(event{kind: evDown, button: 1, x: x, y: start + height/2})
	a.mouse(event{kind: evMouse, x: x, y: work.top()})
	a.mouse(event{kind: evUp, button: 1, x: x, y: work.top()})
	if work.offset() != 2*work.stride || staged.offset() != 0 {
		t.Fatal("drag across divider switched trees")
	}
	a.prefs = defaults()
	press(a, "F8", shift)
	if a.review == nil || staged.destination() != float64(staged.limit()) {
		t.Fatal("Shift+F8 did not reveal the last staged row")
	}
	a.treeSelect = staged.first
	press(a, "Up", 0)
	if a.activeName() != "a.go" || a.review != nil || work.destination() != float64(work.limit()) {
		t.Fatal("Up did not reveal the last unstaged row across the divider")
	}
	a.search.set("file")
	results, extra := a.sidebarPanes()
	if results.pos != &a.resultRow || extra.pos != nil {
		t.Fatal("search should replace both trees")
	}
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
	prepareStatusPainter(a)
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
	if a.gitView == nil {
		t.Fatal("press did not open the filter")
	}
	mouse(evUp, b.x+8)
	if a.gitView == nil || len(a.Tabs) != 1 || !a.current().Preview || !a.showingKept() {
		t.Fatal("expected a preview tab when opening changes without a file")
	}
	if a.treeSelect != 0 || a.review == nil || a.review.page == nil || a.review.item != (entry{dir: true}) {
		t.Fatal("expected the Unstaged overview on opening Git changes")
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
	if a.gitView != nil || a.review != nil || len(a.entries) != 5 {
		t.Fatal("second click did not restore tree")
	}
	choose(t, a, "toggle git changes", toggleGitView)
	refresh("", 3)
	if a.gitView != nil || a.review != nil || len(a.entries) != 5 {
		t.Fatal("lost Git status left a stale filter")
	}
}

func TestGitTreeOpenWorkingFile(t *testing.T) {
	a := previewApp(t)
	a.h = 650
	a.git.gitStatus = parseGitStatus("# branch.head main\x001 MM N... 1 1 1 h i sub/a.go\x001 .D N... 1 1 0 h i sub/gone.go\x001 M. N... 1 1 1 h i outside.go\x00", "sub/")
	a.open("b.go")
	a.toggleGitView()
	work, staged := a.sidebarPanes()
	open := func(p sidebarPane, row int, want bool) {
		t.Helper()
		a.mouse(event{kind: evDown, button: 3, x: 65, y: p.origin() + row*p.stride + 3})
		m := a.treeMenu
		if m == nil || m.git == nil || m.action(0).mode != "git" {
			t.Fatal("lost staging action")
		}
		for i := 0; i < m.count(); i++ {
			if m.action(i).label == "Open Working File in Tab" {
				if !want {
					t.Fatal("unexpected working file for", m.item)
				}
				a.chooseTreeAction(i)
				return
			}
		}
		press(a, "Escape", 0)
		if want {
			t.Fatal("missing working file for", m.item)
		}
	}
	open(work, 1, false)
	// Staged directories sort before files.
	open(staged, 2, false)
	open(staged, 1, true)
	if a.gitView != nil || a.current().Preview || a.activeName() != "a.go" || a.diffKey().split || len(a.Tabs) != 2 {
		t.Fatal("expected a regular tab beside the previous preview")
	}
	a.typed("draft")
	d := a.doc()
	a.open("b.go")
	a.toggleGitView()
	work, _ = a.sidebarPanes()
	open(work, 0, true)
	if a.doc() != d || !d.dirty() || a.focus != "code" || len(a.Tabs) != 2 {
		t.Fatal("did not return to the existing draft")
	}
}

func TestGitTreeEmptySections(t *testing.T) {
	a := previewApp(t)
	a.h = 600
	a.git.branch = "main"
	a.toggleGitView()
	prepareStatusPainter(a)
	// Give italic glyphs distinct atlas coordinates to check the painted label.
	a.italic.glyphs = make(map[rune]glyph)
	for r := ' '; r <= '~'; r++ {
		a.italic.glyphs[r] = glyph{at: box{x: 800 + int(r), w: 6, h: 10}, advance: 6, dy: -8}
	}
	check := func(p sidebarPane, label string) {
		t.Helper()
		height := 0
		if label != "" {
			height = p.stride + 2*treePad
		}
		if p.count != 0 || p.height != height || p.limit() != 0 {
			t.Fatalf("%q: unexpected empty section %+v", label, p)
		}
		a.list = a.list[:0]
		a.drawSidebarPane(p)
		var got string
		for _, q := range a.list {
			if q.u >= 800 && q.u < 928 {
				got += string(rune(q.u - 800))
			}
		}
		if got != label {
			t.Fatalf("italic label %q, want %q", got, label)
		}
	}
	work, staged := a.sidebarPanes()
	check(work, "No unstaged files")
	check(staged, "No staged files")
	clickAt(a, a.Width-17, work.header+4)
	work, staged = a.sidebarPanes()
	check(work, "")
	check(staged, "No staged files")
	clickAt(a, a.Width-17, staged.header+4)
	clickAt(a, a.Width-17, work.header+4)
	work, staged = a.sidebarPanes()
	check(work, "No unstaged files")
	check(staged, "")
}
