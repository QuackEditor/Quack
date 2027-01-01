package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

// Close the project and open it again as another window would.
func reopenWorld(t *testing.T, a *app) *app {
	t.Helper()
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	b := historyApp(t, a.root)
	prepareStatusPainter(b)
	b.files = b.small
	b.prefs = a.prefs
	b.graph, b.Tabs = nil, nil
	t.Cleanup(b.closeGraph)
	t.Cleanup(b.closeReview)
	status := b.git.gitStatus
	b.git.gitStatus = gitStatus{} // it arrives after the window opens
	b.git.requested = true
	must(t, json.Unmarshal(data, b.session))
	if a.workspace != nil {
		must(t, b.initWorkspace(a.workspaceConfig()))
	}
	b.restoreDiffs()
	b.loadProject("")
	if b.term != nil && b.term.current != nil {
		// Record startup requests without launching real shells in the fixture.
		b.term.send = make(chan tb.Request, 32)
	}
	b.pollWorld()
	b.git.gitStatus, b.git.requested = status, false
	settleWorld(t, b)
	return b
}

func settleWorld(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.returning != nil || a.history.busy() || a.graph.busy() || a.searchBusy() || a.scanning != nil {
		a.tick()
		if time.Now().After(deadline) {
			t.Fatalf("the world did not come back: %+v", a.returning)
		}
		time.Sleep(time.Millisecond)
	}
	a.tick()
}

func worldApp(t *testing.T) (*app, func(...string)) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, run := gitFixture(t)
	for _, dir := range []string{"one", "two"} {
		must(t, os.Mkdir(filepath.Join(root, dir), 0755))
	}
	for i := 0; i < 12; i++ {
		for _, name := range []string{"one/a.go", "two/b.go"} {
			must(t, os.WriteFile(filepath.Join(root, name), []byte(fmt.Sprintf("package p\n\nvar topic%d int\nvar other int\n", i)), 0644))
		}
		run("add", ".")
		run("commit", "-qm", fmt.Sprintf("change %d", i))
	}
	a := historyApp(t, root)
	prepareStatusPainter(a)
	a.files = a.small
	a.Tabs = nil
	a.session.capture = a.captureWorld
	t.Cleanup(a.closeGraph)
	t.Cleanup(a.closeReview)
	a.open("one/a.go")
	return a, run
}

func TestWorldSearch(t *testing.T) {
	a, _ := worldApp(t)
	a.focus = "search"
	a.setSearchFolder("two")
	a.search.set("other")
	a.options.WholeWord = true
	a.scheduleSearch()
	settleWorld(t, a)
	if len(a.results) != 2 {
		t.Fatal("expected one result", a.results)
	}
	a = reopenWorld(t, a)
	if a.search.text != "other" || a.quick || !a.options.WholeWord || a.options.Folder != "two" || len(a.results) != 2 || a.resultSelect != 1 || a.focus != "search" {
		t.Fatal("wrong search", a.search.text, a.options, len(a.results), a.resultSelect, a.focus)
	}
	// Clearing it returns to the whole tree.
	a.clearSearch()
	if a.folderTree != nil || len(a.entries) < 2 {
		t.Fatal("expected the full tree", a.entries)
	}

	a.quick, a.focus = true, "search"
	a.search.set("go")
	a.scheduleSearch()
	settleWorld(t, a)
	a.resultSelect = 1
	want := a.results[1].path
	a = reopenWorld(t, a)
	if !a.quick || a.resultSelect != 1 || a.results[1].path != want {
		t.Fatal("wrong file search", a.quick, a.resultSelect, a.results)
	}
}

func TestWorldHistory(t *testing.T) {
	a, _ := worldApp(t)
	a.toggleHistory()
	settleWorld(t, a)
	a.history.selected, a.history.row = 7, 3
	want := a.history.rows[7].id
	a = reopenWorld(t, a)
	if h := a.history; h == nil || h.fromBlame || h.selected != 7 || h.rows[7].id != want || h.row != 3 || a.focus != "tree" {
		t.Fatal("wrong history")
	}

	// A search, then a commit open above its results.
	a.focus = "historyQuery"
	a.history.query.set("change 1")
	a.updateHistoryQuery()
	settleWorld(t, a)
	if len(a.history.rows) != 3 {
		t.Fatal("expected three commits", len(a.history.rows))
	}
	a.history.selected = 2
	a = reopenWorld(t, a)
	if h := a.history; h.query.text != "change 1" || len(h.rows) != 3 || h.selected != 2 || a.focus != "historyQuery" {
		t.Fatal("wrong history search", h.query.text, len(h.rows), h.selected, a.focus)
	}
	a.chooseHistory(1, -1, false)
	settleWorld(t, a)
	id := a.inspection().id
	a = reopenWorld(t, a)
	if v := a.inspection(); v == nil || v.id != id || a.overview() == nil {
		t.Fatal("expected the commit")
	}
	a.leaveInspection()
	if h := a.history; h == nil || h.query.text != "change 1" || len(h.rows) != 3 || h.selected != 1 {
		t.Fatal("Back should return to the search")
	}
	a.exitHistory()

	// An earlier version of a file.
	a.loadHistory("one/a.go")
	settleWorld(t, a)
	a.chooseHistory(4, -1, false)
	for a.revision.old == nil {
		a.tick()
		time.Sleep(time.Millisecond)
	}
	id = a.revision.commit.id
	a = reopenWorld(t, a)
	if h := a.history; h == nil || h.file != "one/a.go" || h.selected != 4 || a.revision == nil || a.revision.commit.id != id || a.current().Name != "one/a.go" || len(a.Tabs) != 1 {
		t.Fatal("wrong file history")
	}
}

func TestWorldLocalTimeline(t *testing.T) {
	root := t.TempDir()
	const name = "note.txt"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("current"), 0600))
	a := historyApp(t, root)
	a.Tabs = nil
	a.session.capture = a.captureWorld
	a.open(name)
	job := a.prefs.timelineJob(a.timelineDir(name), name)
	job.before, job.after, job.original, job.when = []byte("before"), []byte("current"), true, time.Now().UnixNano()
	must(t, job.store())
	a.loadHistory(name)
	settleWorld(t, a)
	a.history.hideGit = true
	a.history.filterTimeline()
	a.history.selected = 1
	a.previewRevision(a.history.rows[1], false)
	waitRevision(t, a)
	a = reopenWorld(t, a)
	if h := a.history; h == nil || h.file != name || !h.hideGit || h.selected != 1 || a.revision == nil || a.revision.historical || a.revision.restore || a.revision.commit.id != h.rows[1].id {
		t.Fatal("local Timeline comparison was not restored", a.notice)
	}
	a.exitHistory()
	a = reopenWorld(t, a)
	if a.history != nil {
		t.Fatal("closed Timeline reopened")
	}
}

func TestWorldWorkspaceTimeline(t *testing.T) {
	dir, _ := syncFixture(t)
	a := historyApp(t, t.TempDir())
	a.Tabs = nil
	a.session.capture = a.captureWorld
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: t.TempDir()}, {Path: dir}}}))
	name := filepath.Join(a.workspace.folders[1].key, "a")
	a.loadHistory(name)
	settleWorld(t, a)
	a.focus = "tree"
	a.history.hideLocal = true
	a.history.filterTimeline()
	a.history.selected = 0
	id := a.history.rows[0].id
	a = reopenWorld(t, a)
	if h := a.history; h == nil || h.file != name || !h.hideLocal || h.selected != 0 || h.rows[0].id != id || a.focus != "tree" || len(a.Tabs) != 0 {
		t.Fatal("workspace Timeline did not reopen on its own", a.notice)
	}
}

func TestWorldChanges(t *testing.T) {
	a, run := worldApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "one/a.go"), []byte("package changed\n"), 0644))
	must(t, os.WriteFile(filepath.Join(a.root, "two/b.go"), []byte("package changed\n"), 0644))
	run("add", "two")
	a.git.requested = true
	for a.git.requested || a.git.result != nil {
		a.pollGit(time.Now())
		time.Sleep(time.Millisecond)
	}
	a.toggleGitView()
	fold := entry{name: "one", dir: true, depth: 1}
	a.gitView.collapsed[fold] = true
	staged := entry{name: "two/b.go", staged: true}
	a.revealGit(staged)
	a.openReview(entry{name: "two/b.go", depth: 2, staged: true})
	a.commit.set("feat: a message\n\nnot done")
	settleWorld(t, a)
	a.focus = "commit"
	a.openCommands()
	a.picker.matches, a.picker.selected = []command{{id: switchProject}}, 0
	a.finishCommands(true)
	if !a.closeProject || a.focus != "commit" {
		t.Fatal("switching from the palette lost the focus", a.focus)
	}
	count := len(a.entries)
	a = reopenWorld(t, a)
	if v := a.gitView; v == nil || !v.collapsed[fold] || len(a.entries) != count || a.review == nil || a.review.item.name != "two/b.go" || a.revision == nil {
		t.Fatal("wrong changes", a.gitView != nil, len(a.entries), count, a.review != nil)
	}
	if a.commit.text != "feat: a message\n\nnot done" || a.focus != "commit" || a.commit.at != len(a.commit.text) || a.commit.anchor != a.commit.at {
		t.Fatal("wrong commit message", a.commit.text, a.focus)
	}
	a.closeGitView()
	if len(a.entries) < 2 || a.entries[0].name != "one" {
		t.Fatal("expected the file tree", a.entries)
	}
}

func TestWorldEditor(t *testing.T) {
	a, _ := worldApp(t)
	from := a.location()
	a.open("two/b.go")
	a.remember(from)
	a.focus = "code"
	a.prompt("replace")
	a.field.set("topic")
	a.replacement.set("subject")
	a.focus = "replacement"
	a = reopenWorld(t, a)
	if a.dialog != "replace" || a.field.text != "topic" || a.replacement.text != "subject" || a.focus != "replacement" {
		t.Fatal("wrong find panel", a.dialog, a.field.text, a.replacement.text, a.focus)
	}
	a.dialogAction(dismissPanel)
	a.travel(false)
	if a.current().Name != "one/a.go" {
		t.Fatal("expected to go back to the first file")
	}
	a.focus = "code"
	if a = reopenWorld(t, a); a.focus != "code" || a.current().Name != "one/a.go" || a.dialog != "" {
		t.Fatal("expected the editor", a.focus)
	}
	a.travel(true)
	if a.current().Name != "two/b.go" {
		t.Fatal("expected to go forward again")
	}

	// Closing the window early must not lose what was still loading.
	a.toggleHistory()
	settleWorld(t, a)
	must(t, a.persist())
	b := historyApp(t, a.root)
	data, err := os.ReadFile(a.state)
	must(t, err)
	b.Tabs = nil
	must(t, json.Unmarshal(data, b.session))
	b.git.requested = true
	b.loadProject("")
	b.pollWorld()
	if b.history != nil || b.captureWorld().History == nil {
		t.Fatal("expected the history to be on its way")
	}

	// Nothing about it may reach a session saved by an older version.
	c := historyApp(t, a.root)
	c.loadProject("")
	if c.returning != nil || c.focus != "search" {
		t.Fatal("expected the search field for a new project")
	}
}

// A commit's tab can stay on screen without the commit beside it.
func TestWorldCommitTab(t *testing.T) {
	a, _ := worldApp(t)
	a.toggleHistory()
	settleWorld(t, a)
	a.chooseHistory(3, -1, false)
	settleWorld(t, a)
	a.switchTab(0)
	a.switchTab(1)
	a.toggleGitView()
	if len(a.Tabs) != 2 || !a.Tabs[1].Preview || a.Active != 1 || a.inspection() != nil {
		t.Fatal("expected a temporary tab without its commit", len(a.Tabs), a.Active)
	}
	name := a.Tabs[1].title()
	a = reopenWorld(t, a)
	if len(a.Tabs) != 2 || a.Active != 1 || a.current().title() != name || !a.current().Preview || a.overview() == nil || a.inspection() != nil || a.gitView == nil {
		t.Fatal("the temporary tab did not come back", len(a.Tabs), a.Active, a.inspection() != nil)
	}
}

// Close a commit's tab while a file from it is open. The tab used before has
// not been on screen since the project opened.
func TestCloseRestoredOverview(t *testing.T) {
	a, _ := worldApp(t)
	a.toggleHistory()
	settleWorld(t, a)
	a.chooseHistory(3, -1, false)
	settleWorld(t, a)
	a.keepDiff()
	a = reopenWorld(t, a)
	if len(a.Tabs) != 2 || a.Active != 1 || a.Tabs[0].doc != nil || a.inspection() == nil {
		t.Fatal("expected the kept overview", len(a.Tabs), a.Active)
	}
	a.inspectFile(a.inspection(), 0)
	settleWorld(t, a)
	a.removeTab(1, false)
	if len(a.Tabs) != 1 || a.doc() == nil || a.focus != "code" {
		t.Fatal("the file is not on screen", len(a.Tabs), a.focus)
	}
}

func TestTerminalWorld(t *testing.T) {
	a, _ := worldApp(t)
	a.newTerminal("one", false, false)
	a.newTerminal("two", false, true)
	a.showTerminal(a.term.sections[0])
	a.newTerminal("", false, false)
	a.term.current.active = a.term.current.tabs[0]
	a.term.current.active.row = 45.375
	a.term.current.active.requested = 12
	a.ProblemsShare = .41
	b := reopenWorld(t, a)
	if !b.termVisible() || b.focus != "terminal" || b.ProblemsShare != .41 || len(b.term.sections) != 2 || b.term.current != b.term.sections[0] {
		t.Fatalf("terminal layout %v focus %s", b.term, b.focus)
	}
	tab := b.term.current
	if len(tab.tabs) != 2 || tab.active != tab.tabs[0] || tab.active.row != .375 || tab.tabs[0].start.Dir != filepath.Join(a.root, "one") || b.term.sections[1].active.start.Dir != filepath.Join(a.root, "two") {
		t.Fatal("split or working directory lost")
	}
	b.hideTerminal()
	c := reopenWorld(t, b)
	if c.term == nil || c.termVisible() || len(c.term.send) != 3 || c.focus == "terminal" {
		t.Fatal("restoring hidden shells must preserve the closed panel and focus")
	}
	for range 3 {
		if q := <-c.term.send; q.Op != "open" || !q.Background {
			t.Fatal("expected background shell", q)
		}
	}
	c.toggleTerminalPanel()
	if c.term.current.active.id != 1 {
		t.Fatal("wrong restored pane")
	}
	c.newTerminal("", false, false)
	if c.term.current.active.id != 4 {
		t.Fatal("reused restored pane ID")
	}
	for c.term != nil && c.term.current != nil {
		c.terminalCommand(closeTerm)
	}
	d := reopenWorld(t, c)
	if !d.termVisible() || d.term.current != nil || d.term.send != nil {
		t.Fatal("empty terminal dock should reopen without a shell")
	}
}

func TestTerminalRemoteWorld(t *testing.T) {
	a := problemsApp(t)
	a.remote = &sshProject{root: "/remote", shared: []string{"-S", "old-socket"}, args: []string{"-T", "--", "server"}}
	a.newTerminal("one", false, false)
	if !slices.Equal(a.term.current.active.start.SSH, []string{"-S", "none", "--", "server"}) {
		t.Fatal("remote terminal shared window socket", a.term.current.active.start.SSH)
	}
	a.term.current.active.frame.Directory = "file://server/remote/a%20b"
	a.newTerminal("", true, true)
	s := a.term.save()
	a.remote.shared[1] = "new-socket"
	a.restoreTerminals(s)
	q := a.term.sections[0].active.start
	if q.Dir != "/remote/a b" || !slices.Equal(q.SSH, []string{"-S", "none", "--", "server"}) || len(a.term.current.active.start.SSH) != 0 {
		t.Fatal("wrong remote directory or transport", q)
	}
	a.remote.shared = nil
	a.restoreTerminals(s)
	q = a.term.sections[0].active.start
	if !slices.Equal(q.SSH, []string{"--", "server"}) || len(a.term.current.active.start.SSH) != 0 {
		t.Fatal("wrong unmultiplexed remote transport", q)
	}
}
