package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitGraph(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.gitJob != nil || a.git.requested || a.git.result != nil || a.history.busy() ||
		a.graphPanelOpen() && (a.panelHistory() == nil || a.panelHistory().busy() || a.panelHistory().refresh) {
		a.pollGitJob()
		a.pollGit(time.Now())
		a.pollHistory()
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the graph", a.notice)
		}
		time.Sleep(time.Millisecond)
	}
	if h := a.commits(); h != nil && h.err != nil {
		t.Fatal(h.err)
	}
}

// Two commits, with the branches topic and other on the first one.
func graphPanelApp(t *testing.T) (*app, func(...string)) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, run := gitFixture(t)
	add := func(name string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0644))
		run("add", ".")
		run("commit", "-qm", "add "+name)
	}
	add("a.go")
	run("branch", "topic")
	run("branch", "other")
	add("b.go")
	a := historyApp(t, root)
	t.Cleanup(a.closeGraph)
	a.h = 600
	prepareStatusPainter(a)
	return a, run
}

func clickAt(a *app, x, y int) {
	a.mouse(event{kind: evDown, button: 1, x: x, y: y})
	a.mouse(event{kind: evUp, button: 1, x: x, y: y})
}

func clickGraphBar(a *app) { clickAt(a, 60, a.graphBar().y+5) }

func TestGraphPanelRemembersFold(t *testing.T) {
	a, run := graphPanelApp(t)
	waitGraph(t, a)
	s, bar := a.sidebarList(), a.graphBar()
	if a.prefs.GraphPanel || bar.h != gitHeaderHeight || bar.y+bar.h != a.contentBottom() || s.top()+s.height != bar.y {
		t.Fatal("expected just a bar below the file tree", bar)
	}
	a.pollHistory()
	if a.graph != nil {
		t.Fatal("loaded the graph while folded")
	}

	clickGraphBar(a)
	waitGraph(t, a)
	if !a.graphPanelOpen() || a.history != nil || len(a.graph.rows) != 2 {
		t.Fatal("the bar did not open the graph")
	}
	run("switch", "-q", "topic")
	a.git.requested = true
	waitGraph(t, a)
	if !a.graphPanelOpen() || a.graph.branch != "topic" || a.graph.head != a.git.head || len(a.graph.rows) != 2 {
		t.Fatal("the open graph did not follow the branch", a.git.branch)
	}

	// Restart with the saved settings.
	saved, err := loadPreferences()
	must(t, err)
	next := historyApp(t, a.root)
	t.Cleanup(next.closeGraph)
	next.h, next.prefs = 600, saved
	waitGraph(t, next)
	if next.graph == nil || len(next.graph.rows) != 2 {
		t.Fatal("restart folded the panel")
	}

	clickGraphBar(a)
	run("switch", "-q", "other")
	a.git.requested = true
	waitGraph(t, a)
	saved, err = loadPreferences()
	must(t, err)
	if a.git.branch != "other" || a.graph != nil || a.graphBar().h != gitHeaderHeight || a.graphPanelOpen() || saved.GraphPanel {
		t.Fatal("a branch switch opened the folded panel")
	}
}

func TestGraphPanelInspect(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.open("a.go")
	d := a.doc()
	clickGraphBar(a)
	waitGraph(t, a)
	g := a.graph
	check := func(h *gitHistory, i int) {
		t.Helper()
		waitGraph(t, a)
		v, top, p := a.inspection(), a.sidebarList(), a.graphPane()
		if v == nil || v.id != h.rows[i].id || a.revision == nil || top.pos != &v.row {
			t.Fatal("commit not shown above the panel", v)
		}
		if a.commits() != h || p.pos != &h.row || h.selected != i || top.top()+top.height != a.graphBar().y {
			t.Fatal("the graph did not stay below the commit")
		}
		if a.gitJob != nil || a.git.branch != "test/main" {
			t.Fatal("clicking a commit switched the branch")
		}
	}
	click := func(i, x int) {
		s := a.graphPane()
		clickAt(a, x, s.origin()+i*s.stride+s.stride/2)
	}
	click(0, a.historyLayout(&g.rows[0]).hash+2)
	check(g, 0)
	// A branch label in the panel, while a commit is already open.
	label := a.historyLayout(&g.rows[1]).labels[0]
	if label.w == 0 {
		t.Fatal("missing branch label")
	}
	click(1, label.x+1)
	check(g, 1)
	press(a, "Escape", 0)
	if a.history != nil || a.graph != g || a.focus != "graph" || a.sidebarList().pos != &a.TreeRow || a.doc() != d {
		t.Fatal("Escape did not restore the file tree above the graph", a.focus)
	}
	press(a, "Escape", 0)
	if a.focus != "code" || !a.graphPanelOpen() {
		t.Fatal("Escape did not return to the editor")
	}

	// The full history shares its own list with the panel and gets it back.
	a.toggleHistory()
	waitGraph(t, a)
	full := a.history
	if a.graphBar().h != 0 || a.commits() != full {
		t.Fatal("the full history should fill the sidebar")
	}
	a.chooseHistory(1, -1, false)
	check(full, 1)
	press(a, "Escape", 0)
	if a.history != full || a.inspection() != nil || a.graphBar().h != 0 || full.selected != 1 {
		t.Fatal("Escape did not restore the full history")
	}

	// Folding while a commit is open leaves the commit alone.
	a.chooseHistory(1, -1, false)
	check(full, 1)
	clickGraphBar(a)
	if a.inspection() == nil || a.commits() != nil || a.graph != nil || a.graphBar().h != gitHeaderHeight {
		t.Fatal("folding the panel closed the commit")
	}
}

// Actions that start in the panel or move the graph into it.
func TestGraphPanelActions(t *testing.T) {
	a, run := graphPanelApp(t)
	clickGraphBar(a)
	waitGraph(t, a)

	// Nothing is selected in the new tree yet.
	a.focus, a.treeSelect = "tree", -1
	for _, want := range []string{"graph", "tree"} {
		if press(a, "Tab", 0); a.treeSelect != -1 || a.focus != want {
			t.Fatal("Tab left the tree and graph", a.focus)
		}
	}

	// A blamed line in the editor doesn't replace the commit card.
	a.open("a.go")
	g, s := a.graph, a.graphPane()
	a.blame.hits = []blameHit{{box: box{x: a.Width, w: 10, h: 10}}}
	a.focused, a.mx, a.my = true, a.historyLayout(&g.rows[1]).hash+2, s.origin()+s.stride+s.stride/2
	a.drawButtonHint()
	if a.buttonHint != g.rows[1].id {
		t.Fatal("missing commit card", a.buttonHint)
	}
	a.blame.hits = nil

	// The unmerged commits of a branch, from the panel's menu.
	snap, err := syncRead(context.Background(), a.root, syncSnapshot{})
	must(t, err)
	a.syncHistory(snap)
	a.inspectCommit(g.rows[1].id, 0, "", 0)
	waitGraph(t, a)
	press(a, "Escape", 0)
	if a.gitView != nil || a.history != nil || a.focus != "graph" {
		t.Fatal("Escape did not return to the panel", a.focus)
	}

	// Search the full history and double-click the match.
	a.toggleHistory()
	waitGraph(t, a)
	a.history.query.set("add")
	a.updateHistoryQuery()
	waitGraph(t, a)
	full := a.history
	a.chooseHistory(1, -1, false)
	waitGraph(t, a)
	s = a.graphPane()
	for _, y := range []int{s.origin() + s.stride/2, a.graphBar().y + 5} {
		a.mouse(event{kind: evDown, button: 1, clicks: 2, x: a.historyLayout(&full.rows[0]).hash + 2, y: y})
		a.mouse(event{kind: evUp, button: 1, clicks: 2, x: a.historyLayout(&full.rows[0]).hash + 2, y: y})
		if !a.graphPanelOpen() || a.inspection().id != full.rows[1].id {
			t.Fatal("the second click hit the panel")
		}
	}

	// Quick clicks on two rows in the panel can count as a double-click.
	for i, row := range full.rows[:2] {
		x, y := a.historyLayout(&row).hash+2, s.origin()+i*s.stride+s.stride/2
		a.mouse(event{kind: evDown, button: 1, clicks: i + 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, clicks: i + 1, x: x, y: y})
		waitGraph(t, a)
		if a.inspection().id != row.id {
			t.Fatal("ignored a click on row", i)
		}
	}

	// A branch created meanwhile shows up in the match.
	a.syncChange(snap, "", false, func(context.Context) error { run("branch", "fresh"); return nil }, nil)
	for deadline := time.Now().Add(10 * time.Second); a.syncUI.busy != nil; time.Sleep(time.Millisecond) {
		if a.pollSync(time.Now()); time.Now().After(deadline) {
			t.Fatal("timed out creating a branch")
		}
	}
	waitGraph(t, a)
	found := false
	for _, ref := range a.commits().rows[0].refs {
		found = found || ref.name == "fresh"
	}
	if a.inspection() == nil || a.commits() != a.history || !found {
		t.Fatal("missing the new branch", a.commits().rows[0].refs)
	}
}

func TestGraphPanelKeepsFileTree(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.runCommand(command{id: toggleGraph})
	waitGraph(t, a)
	if a.focus != "graph" {
		t.Fatal("the command did not focus the graph", a.focus)
	}
	clickAt(a, 55, a.sidebarList().origin()+4)
	if a.activeName() != "a.go" || a.history != nil || !a.graphPanelOpen() {
		t.Fatal("could not open a file above the graph", a.activeName())
	}
	a.focus, a.treeSelect = "tree", 0
	press(a, "Down", 0)
	press(a, "Tab", 0)
	press(a, "Down", 0)
	if a.focus != "graph" || a.treeSelect != 1 || a.graph.selected != 1 {
		t.Fatal("arrows moved the wrong list", a.focus, a.treeSelect, a.graph.selected)
	}
	press(a, "Tab", 0)
	press(a, "Up", 0)
	if a.focus != "tree" || a.treeSelect != 0 || a.graph.selected != 1 {
		t.Fatal("Tab did not return to the tree", a.focus, a.treeSelect)
	}
	a.toggleGitView()
	if a.graphBar().h != 0 {
		t.Fatal("the panel covers the commit box")
	}
	a.toggleGitView()

	for _, style := range []*window{nil, {style: macFrame, layoutScale: 1}} {
		for _, size := range []box{{w: 540, h: 300}, {w: 1100, h: 700}} {
			for _, font := range []int{10, 16, 36} {
				a.win, a.w, a.h, a.prefs.InterfaceSize = style, size.w, size.h, font
				a.Width = max(minSidebarWidth, size.w/4)
				tree, bar, g := a.sidebarList(), a.graphBar(), a.graphPane()
				if tree.height <= 0 || g.height <= 0 || tree.top()+tree.height != bar.y || g.top() != bar.y+bar.h || g.top()+g.height != a.contentBottom() {
					t.Fatal("misaligned panel", size, font, tree, bar, g)
				}
				if a.sidebarAt(bar.y-1).pos != &a.TreeRow || a.sidebarAt(g.top()).pos != &a.graph.row {
					t.Fatal("wrong list under the pointer", size, font)
				}
			}
		}
	}
	a.win = nil

	a.runCommand(command{id: toggleGraph})
	a.prefs.GraphPanel = true
	branch := a.git.branch
	a.git.branch = ""
	a.pollHistory()
	if a.graph != nil || a.graphBar().h != 0 {
		t.Fatal("panel without Git")
	}
	a.git.branch, a.session.remote = branch, &sshProject{}
	a.pollHistory()
	if a.graph != nil || a.graphBar().h != 0 {
		t.Fatal("panel over SSH")
	}
	a.session.remote = nil
}

func TestGraphPanelDrawing(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.prefs.GitAvatars = avatarOff
	a.icons[iconRight] = a.icons[iconDown]
	for _, r := range []int{3, 6} {
		a.disks[r] = box{w: 2 * r, h: 2 * r}
	}
	a.small.glyphs['→'] = a.small.glyphs['-']
	for r, g := range a.small.glyphs {
		g.at.x = 100 + int(r)
		a.small.glyphs[r] = g
	}
	painted := func() string {
		a.list = a.list[:0]
		a.drawGraphPanel()
		var text strings.Builder
		for _, q := range a.list {
			if q.u >= 100 {
				text.WriteRune(rune(q.u - 100))
			}
		}
		return text.String()
	}
	if got := painted(); got != "Git graph" {
		t.Fatalf("folded bar: %q", got)
	}
	clickGraphBar(a)
	waitGraph(t, a)
	if got := painted(); !strings.Contains(got, "2 commits") || !strings.Contains(got, a.graph.rows[1].id[:7]) {
		t.Fatalf("open panel: %q", got)
	}
}
