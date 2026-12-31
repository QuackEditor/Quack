package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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

func clickBranch(a *app) {
	a.drawStatus()
	clickAt(a, a.status.branch.x+10, a.status.branch.y+10)
}

func TestGraphPanelRemembersChoice(t *testing.T) {
	a, run := graphPanelApp(t)
	waitGraph(t, a)
	if s := a.sidebarList(); a.prefs.GraphPanel || a.graphBar().h != 0 || s.top()+s.height != a.contentBottom() {
		t.Fatal("expected the file tree to fill the sidebar")
	}
	a.pollHistory()
	if a.graph != nil {
		t.Fatal("loaded the graph while closed")
	}

	clickBranch(a)
	waitGraph(t, a)
	if !a.graphPanelOpen() || a.history != nil || len(a.graph.rows) != 2 {
		t.Fatal("the branch name did not open the panel")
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
		t.Fatal("restart closed the panel")
	}

	clickBranch(a)
	run("switch", "-q", "other")
	a.git.requested = true
	waitGraph(t, a)
	saved, err = loadPreferences()
	must(t, err)
	if a.git.branch != "other" || a.graph != nil || a.graphBar().h != 0 || a.graphPanelOpen() || saved.GraphPanel {
		t.Fatal("a branch switch opened the closed panel")
	}
}

func TestGraphPanelSearchReusesCommits(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	g := a.graph
	g.selected = 1
	open := func() {
		t.Helper()
		b := a.graphSearchButton()
		clickAt(a, b.x+b.w/2, b.y+b.h/2)
		// Check the first frame, before polling could fill a replacement list.
		if a.history != g || a.graph != nil || g.pending != nil || g.selected != 1 || len(g.rows) != 2 || a.focus != "historyQuery" {
			t.Fatal("opening search replaced the panel commits")
		}
	}
	open()
	a.clearHistorySearch()
	if a.graph != g || a.history != nil {
		t.Fatal("closing search dropped the panel commits")
	}
	open()
	a.typed("add a.go")
	waitHistory(t, a)
	if a.history.graph != g || len(a.history.rows) != 1 {
		t.Fatal("search did not filter the panel graph")
	}
	clickBranch(a)
	if a.graph != g || g.query.text != "" || g.pending != nil || len(g.rows) != 2 {
		t.Fatal("returning to the panel did not restore the unfiltered commits")
	}
}

func TestGraphPanelInspect(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.open("a.go")
	d := a.doc()
	clickBranch(a)
	waitGraph(t, a)
	g := a.graph
	check := func(h *gitHistory, i int) {
		t.Helper()
		waitGraph(t, a)
		v, top, p := a.inspection(), a.sidebarList(), a.graphPane()
		if v == nil || v.id != h.rows[i].id || a.overview() == nil || top.pos != &v.row {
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

	// Closing the panel while a commit is open leaves the commit alone.
	a.chooseHistory(1, -1, false)
	check(full, 1)
	clickBranch(a)
	if a.inspection() == nil || a.commits() != nil || a.graph != nil || a.graphBar().h != 0 {
		t.Fatal("closing the panel closed the commit")
	}
}

// Actions that start in the panel or move the graph into it.
func TestGraphPanelActions(t *testing.T) {
	a, run := graphPanelApp(t)
	clickBranch(a)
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
	for _, y := range []int{s.origin() + s.stride/2, a.graphBar().y, a.graphBar().y + 10} {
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
			for i, share := range []float64{0, .01, .99, 0, .01, .99, 0, .01, .99} {
				font := []float64{10, 16, 36}[i/3]
				a.win, a.w, a.h, a.prefs.InterfaceSize = style, size.w, size.h, font
				a.Width = max(minSidebarWidth, size.w/4)
				a.GraphShare = share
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
	a.win, a.GraphShare = nil, 0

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
	a.sizedDisks = make(map[int]box)
	for size := 1; size <= 14; size++ {
		a.sizedDisks[size] = box{w: size, h: size}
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
	if got := painted(); got != "" {
		t.Fatalf("closed panel: %q", got)
	}
	clickBranch(a)
	waitGraph(t, a)
	if got := painted(); !strings.Contains(got, "2 commits") || !strings.Contains(got, a.graph.rows[1].id[:7]) {
		t.Fatalf("open panel: %q", got)
	}
}

func TestGraphPanelResize(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	middle := a.graphBar().y
	drag := func(from, to int) {
		a.mouse(event{kind: evDown, button: 1, x: 60, y: from})
		a.mouse(event{kind: evMouse, x: 60, y: to})
		a.mouse(event{kind: evUp, button: 1, x: 60, y: to})
	}
	// Grabbing the edge a pixel off must not make it jump.
	drag(middle+1, middle-79)
	if got := a.graphBar().y; got != middle-80 || a.drag != "" {
		t.Fatal("the edge did not follow the pointer", middle, got)
	}
	// The panel keeps its share of the sidebar when the window grows.
	h, share := a.graphPanelHeight(), a.GraphShare
	a.h += 200
	if a.graphPanelHeight() <= h || a.GraphShare != share {
		t.Fatal("the panel did not grow with the window")
	}
	a.h -= 200
	drag(a.graphBar().y, a.h)
	if p := a.graphPane(); p.height < p.stride {
		t.Fatal("no room for commits", p.height)
	}
	drag(a.graphBar().y, 0)
	if s := a.sidebarList(); s.height < s.stride {
		t.Fatal("no room for files", s.height)
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 2, x: 60, y: a.graphBar().y})
	a.mouse(event{kind: evUp, button: 1, clicks: 2, x: 60, y: a.graphBar().y})
	if a.graphBar().y != middle {
		t.Fatal("double-click did not reset the height")
	}
	// The header works like the edge.
	drag(middle+gitHeaderHeight/2, middle+gitHeaderHeight/2-40)
	if got := a.graphBar().y; got != middle-40 || a.drag != "" {
		t.Fatal("the header did not resize the panel", middle, got)
	}
}

func TestBranchPanelControls(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.strong = a.small
	clickBranch(a)
	waitGraph(t, a)
	snap, err := syncRead(context.Background(), a.root, syncSnapshot{})
	must(t, err)
	a.syncUI.snap = snap
	if b, search := a.syncGear(), a.graphSearchButton(); b.w == 0 || b.x+b.w != a.Width-4 || search.x+search.w != b.x || b.y != search.y {
		t.Fatal("expected gear to the right of search", b, search)
	}
	gear := func() { b := a.syncGear(); clickAt(a, b.x+b.w/2, b.y+b.h/2) }

	// Without a remote the gear is just a menu.
	gear()
	if a.picker == nil || a.syncHeight() != 0 {
		t.Fatal("missing Git actions")
	}
	press(a, "Escape", 0)

	// A branch that was never pushed has the controls without the counts.
	a.syncUI.snap.Remotes = []string{"origin"}
	gear()
	if a.picker != nil || a.syncHeight() != syncRow {
		t.Fatal("missing controls for an unpublished branch", a.syncHeight())
	}
	gear()

	remote := syncTarget{Remote: "origin", Branch: "main"}
	a.syncUI.snap.Pull, a.syncUI.snap.Push = remote, remote
	folded, bar := a.graphPane(), a.graphBar()
	if folded.top() != bar.y+bar.h || a.syncHeight() != 0 {
		t.Fatal("the controls did not start folded")
	}
	gear()
	open := a.graphPane()
	if a.syncHeight() == 0 || a.graphBar() != bar || open.top() != folded.top()+a.syncHeight() || open.top()+open.height != folded.top()+folded.height {
		t.Fatal("the gear did not unfold the controls above the commits", open)
	}
	a.syncBar(0, 0, false)
	y := a.graphBar().y + gitHeaderHeight + 12
	for _, x := range []int{20, a.Width / 2, a.Width - 20} {
		if !a.overSyncButton(x, y) || a.overSyncButton(x, open.top()+4) {
			t.Fatal("wrong pointer over the controls", x)
		}
	}
	clickAt(a, a.Width-20, y)
	if a.picker == nil {
		t.Fatal("missing the More menu")
	}
	press(a, "Escape", 0)

	// Progress is in the header, where the gear cancels it.
	cancelled := false
	a.syncUI.busy, a.syncUI.label, a.syncUI.cancel = make(chan func()), "Fetching origin", func() { cancelled = true }
	if label, _, fetched := a.syncStatus(500); label != "Fetching origin" || fetched {
		t.Fatal("missing progress", label)
	}
	a.disks[1] = box{w: 2, h: 2}
	label, tint, fetched := a.syncStatus(500)
	if end := a.drawSyncStatus(0, 20, label, tint, fetched); !a.loading.shown || end != syncSpinnerWidth+a.width(&a.small, label) {
		t.Fatal("missing spinner before fetch progress", end)
	}
	if gear(); !cancelled || a.syncHeight() == 0 {
		t.Fatal("the gear did not cancel")
	}
	a.syncUI.busy, a.syncUI.label, a.syncUI.cancel = nil, "", nil
	a.syncUI.fetched = map[string]time.Time{"origin": time.Date(2020, 12, 23, 12, 25, 0, 0, time.Local)}
	for _, want := range []string{"Dec 23 12:25", "Dec 23"} {
		if got, _, fetched := a.syncStatus(fetchedIcon + a.width(&a.small, want)); got != want || !fetched {
			t.Fatal("wrong status", got, want)
		}
	}
	gear()
	if a.syncHeight() != 0 {
		t.Fatal("the gear did not fold the controls")
	}
	a.syncUI.recovery = true
	if a.syncHeight() == 0 {
		t.Fatal("folded away the button to resume local work")
	}
	a.syncUI.recovery = false

	// The caret picks a branch and leaves the panel alone.
	a.drawStatus()
	clickAt(a, a.status.branches.x+5, a.status.branches.y+10)
	if a.picker == nil || !a.graphPanelOpen() {
		t.Fatal("the caret did not open the branch picker")
	}
	waitBranchPicker(t, a)
	if _, n := a.picker.place(); n != 3 {
		t.Fatal("missing branches", a.picker.matches)
	}
	press(a, "Escape", 0)

	// Git Changes leaves the controls to the panel, even when they are
	// unfolded, except for the button to resume local work. The branch name
	// goes back to the panel from there and from the full history.
	a.GitControls = true
	a.toggleGitView()
	row := a.searchRow()
	for _, resume := range []bool{false, true} {
		a.syncUI.recovery = resume
		files, _ := a.sidebarPanes()
		l := a.commitLayout()
		if (a.syncHeight() > 0) != resume || a.syncGear().w != 0 || files.header != row.y+row.h+a.syncHeight() || l.field.y-13+l.height != a.contentBottom() {
			t.Fatal("misplaced controls in Git Changes", resume, files.header)
		}
	}
	clickAt(a, 40, row.y+row.h+14)
	if a.picker == nil {
		t.Fatal("could not resume local work from Git Changes")
	}
	press(a, "Escape", 0)
	a.syncUI.recovery, a.GitControls = false, false
	clickBranch(a)
	if a.gitView != nil || !a.graphPanelOpen() || a.focus != "graph" {
		t.Fatal("the branch name did not replace Git Changes")
	}
	waitGraph(t, a)
	gearX := a.syncGear().x
	b := a.graphSearchButton()
	clickAt(a, b.x+b.w/2, b.y+b.h/2)
	waitGraph(t, a)
	if s := a.sidebarList(); a.focus != "historyQuery" || a.listInPanel() || s.top()+s.height != a.contentBottom() || a.syncGear().y != row.y+row.h || a.syncGear().h != gitHeaderHeight {
		t.Fatal("the search button did not open the full history", a.focus)
	}
	if got := a.syncGear().x; got != gearX {
		t.Fatal("opening search moved the gear horizontally", gearX, got)
	}
	clickBranch(a)
	waitGraph(t, a)
	if a.history != nil || !a.graphPanelOpen() {
		t.Fatal("the branch name did not return to the panel")
	}
	press(a, "F", ctrl)
	if a.focus != "historyQuery" {
		t.Fatal("Ctrl+F did not search the history", a.focus)
	}
}

func TestGraphPanelEdgeHover(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	for len(a.entries) < 40 {
		a.entries = append(a.entries, a.entries[0])
	}
	a.files = a.small
	hovered := func() bool {
		a.list = nil
		p, _ := a.sidebarPanes()
		a.drawSidebarPane(p)
		return slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.hover })
	}
	h := a.graphHandle()
	a.mx, a.my = 40, h.y-1
	if !hovered() {
		t.Fatal("expected the row above the panel")
	}
	for a.my = h.y; a.my < h.y+h.h; a.my++ {
		if hovered() {
			t.Fatal("a file lights up under the panel's edge", a.my-a.graphBar().y)
		}
	}
}

// A file cut off by the panel must not light up from inside the panel.
func TestGraphPanelCapturesFileHover(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	p := a.graphPane()
	clickAt(a, a.historyLayout(&a.graph.rows[0]).hash+2, p.origin()+p.stride/2)
	waitGraph(t, a)
	v := a.inspection()
	if v == nil || len(v.paths) == 0 {
		t.Fatal("missing commit files")
	}
	for len(v.paths) < 40 {
		v.paths = append(v.paths, v.paths[0])
	}
	a.files, a.ui.glyphs, a.prefs.GitAvatars = a.small, a.small.glyphs, avatarOff
	hovered := func() bool {
		a.list = nil
		a.drawInspector(v, a.sidebarList())
		return slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.hover })
	}
	h := a.graphHandle()
	a.mx, a.my = 40, h.y-1
	if !hovered() {
		t.Fatal("expected the file above the panel")
	}
	// Whatever the scroll position, some row crosses the edge.
	stride := a.sidebarList().stride
	for height := 0; height < stride; height++ {
		a.resizeGraphPanel(200 + height)
		top := a.graphBar().y
		for a.my = top; a.my < top+stride; a.my++ {
			if hovered() {
				t.Fatal("a file lights up under the panel", a.my-top)
			}
		}
	}
}

func TestSplitCorner(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	x, y := a.Width, a.graphBar().y
	if !a.splitCornerAt(x, y).graph || a.splitCornerAt(x, y-40).active() || a.splitCornerAt(x-20, y).active() {
		t.Fatal("wrong corner")
	}
	a.mouse(event{kind: evDown, button: 1, x: x, y: y + 1})
	a.mouse(event{kind: evMouse, x: x + 30, y: y - 19})
	if a.Width != x+30 || a.graphBar().y != y-20 {
		t.Fatal("expected both edges to move", a.Width-x, a.graphBar().y-y)
	}
	a.mouse(event{kind: evUp, button: 1, x: x + 30, y: y - 19})
	if a.drag != "" {
		t.Fatal("still dragging")
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 2, x: x + 30, y: y - 20})
	if a.GraphShare != defaultGraphShare || a.SidebarShare != defaultSidebarShare {
		t.Fatal("double-click did not reset both")
	}
}

func TestGraphPanelBelowExtensionView(t *testing.T) {
	a, _ := graphPanelApp(t)
	waitGraph(t, a)
	v := &extensionView{title: "Tests", rows: make([]viewRow, 60)}
	a.extensions.view, a.focus = v, extensionFocus
	clickBranch(a)
	waitGraph(t, a)
	if !a.viewShown() || !a.graphPanelOpen() {
		t.Fatal("branch button should open the graph below Tests")
	}
	l, g := a.viewLayout(), a.graphPane()
	if l.area.y+l.area.h != g.header || l.list.top()+l.list.height != g.header {
		t.Fatal("extension view does not end at the graph header")
	}
	if a.sidebarAt(l.list.origin()+3).pos != &v.row || a.sidebarAt(g.origin()+3).pos != &a.graph.row {
		t.Fatal("sidebar input routed to the wrong pane")
	}
	press(a, "Tab", 0)
	if a.focus != extensionFocus {
		t.Fatal("Tab from graph did not focus Tests", a.focus)
	}
	press(a, "Tab", 0)
	if a.focus != "graph" {
		t.Fatal("Tab from Tests did not focus graph", a.focus)
	}
	clickBranch(a)
	if s := a.viewLayout().list; a.graphPanelOpen() || !a.viewShown() || s.top()+s.height != a.contentBottom() {
		t.Fatal("closing the graph should expand Tests")
	}
	clickBranch(a)
	waitGraph(t, a)
	a.resizeGraphPanel(a.h)
	if s := a.viewLayout().list; s.height < s.stride+2*treePad {
		t.Fatal("resizing graph hid the last visible Tests row")
	}
	b := a.viewLayout().close
	clickAt(a, b.x+b.w/2, b.y+b.h/2)
	if a.viewShown() || !a.graphPanelOpen() {
		t.Fatal("closing Tests should restore the tree above the graph")
	}
}

func TestSplitCornerBottom(t *testing.T) {
	for _, right := range []bool{false, true} {
		a := problemsApp(t)
		a.win = &window{}
		a.w, a.EmptyRightSidebar = 1400, true
		a.layoutSidebars()
		a.showOutputPanel(true)
		x, y := a.Width, a.problemsPanel().y
		if right {
			x = a.w
		}
		a.mouse(event{kind: evMouse, x: x + 2, y: y + 1})
		if a.win.cursor != cursorMove || !a.corner.bottom || a.corner.right != right {
			t.Fatalf("right=%t: wrong corner %+v, cursor %v", right, a.corner, a.win.cursor)
		}
		a.mouse(event{kind: evDown, button: 1, x: x + 2, y: y + 1})
		a.mouse(event{kind: evMouse, x: x + 32, y: y - 19})
		a.w = a.windowWidth()
		a.layoutSidebars()
		got := a.Width
		if right {
			got = a.w
		}
		if got != x+30 || a.problemsPanel().y != y-20 || a.win.cursor != cursorMove {
			t.Fatalf("right=%t: edges moved by %d, %d", right, got-x, a.problemsPanel().y-y)
		}
		a.mouse(event{kind: evUp, button: 1, x: x + 32, y: y - 19})
		if a.drag != "" {
			t.Fatal("still dragging", a.drag)
		}
		a.mouse(event{kind: evDown, button: 1, clicks: 2, x: x + 30, y: y - 20})
		if a.ProblemsShare != defaultProblemsShare || right && a.web.requested != defaultWebSideWidth || !right && a.SidebarShare != defaultSidebarShare {
			t.Fatal("corner reset did not restore both defaults")
		}
	}
}

func TestSplitCornerAligned(t *testing.T) {
	a, _ := graphPanelApp(t)
	clickBranch(a)
	waitGraph(t, a)
	a.showProblemsPanel()
	x, y := a.Width, a.graphBar().y
	a.resizeProblems(a.contentBottom() - y)
	a.mouse(event{kind: evDown, button: 1, x: x, y: y})
	a.mouse(event{kind: evMouse, x: x + 25, y: y - 20})
	if a.Width != x+25 || a.graphBar().y != y-20 || a.problemsPanel().y != y-20 {
		t.Fatal("aligned dividers did not move together", a.Width-x, a.graphBar().y-y, a.problemsPanel().y-y)
	}
}

func TestGraphPanelContentResize(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.prefs.GitAvatars = avatarOff
	clickBranch(a)
	waitGraph(t, a)
	a.Width = 450
	a.GitControls = true
	a.syncUI.snap.Root = a.root
	a.syncUI.snap.Push.Remote = "origin"
	for i := range a.icons {
		a.icons[i] = box{x: int(i), w: 16, h: 16}
	}
	a.sizedDisks = make(map[int]box)
	for size := 1; size <= 26; size++ {
		a.sizedDisks[size] = box{w: size, h: size}
	}
	a.small.glyphs['→'] = a.small.glyphs['-']
	if a.syncHeight() == 0 {
		t.Fatal("expected sync controls")
	}
	for _, dpi := range []scale{1.25, 1.5, 163.0 / 96, 1.75} {
		a.scale = dpi
		var want []quad
		for height := 220; height < 260; height++ {
			a.resizeGraphPanel(height)
			a.list = a.list[:0]
			a.drawGraphPanel()
			top := uint16(a.px(a.graphBar().y))
			for i := range a.list {
				a.list[i].y -= top
			}
			if want == nil {
				want = slices.Clone(a.list)
			} else if !slices.Equal(a.list, want) {
				t.Fatalf("scale %v, height %d: graph content moved relative to panel top", dpi, height)
			}
		}
	}
}

func TestGraphPanelPreload(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.git = gitTracker{}
	a.prefs.GraphPanel = true
	want, err := gitRun(t.Context(), a.root, "", "rev-parse", "HEAD~1")
	must(t, err)
	a.World = &world{Graph: &savedHistory{Selected: want, Col: 3}}
	a.returning = &worldReturn{world: a.World}
	a.LeftSidebarHidden = true
	a.preloadGraph()
	if a.git.result != nil {
		t.Fatal("started Git for hidden sidebar")
	}
	a.LeftSidebarHidden = false
	a.preloadGraph()
	h := a.git.preload
	if h == nil || a.graph != nil {
		t.Fatal("expected private graph walk before status handoff")
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(a.git.result) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no startup status")
		}
		time.Sleep(time.Millisecond)
	}
	a.pollGit(time.Now())
	if a.graph != h || a.git.preload != nil || h.head != a.git.head || h.branch != a.git.branch || h.refresh {
		t.Fatal("did not adopt startup snapshot")
	}
	for !a.readHistory(h) {
		if time.Now().After(deadline) {
			t.Fatal("startup needed an event loop to start the walk")
		}
		time.Sleep(time.Millisecond)
	}
	a.pollWorld()
	a.pollHistory()
	if a.graph != h || len(h.rows) != 2 || h.selected < 0 || h.rows[h.selected].id != want || h.col != 3 {
		t.Fatal("lost preloaded rows or saved selection", len(h.rows), h.selected, h.col, h.err)
	}
}

func TestGraphPanelPreloadSuperseded(t *testing.T) {
	a, _ := graphPanelApp(t)
	a.git = gitTracker{}
	a.prefs.GraphPanel = true
	a.World = &world{Graph: &savedHistory{}}
	a.preloadGraph()
	old := a.git.preload
	a.git.requested = true
	waitGraph(t, a)
	if old == nil || a.graph == nil || a.graph == old || a.git.preload != nil {
		t.Fatal("startup graph survived a newer status request")
	}
}
