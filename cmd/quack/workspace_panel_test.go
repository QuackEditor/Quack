package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitRepoPanel(t *testing.T, a *app) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for {
		a.pollGit(time.Now())
		a.pollHistory()
		if !a.git.requested && a.git.panel.results == nil && !a.history.busy() && !a.graph.busy() {
			return
		}
		if time.Now().After(until) {
			t.Fatal("panel not ready", a.notice)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestWorkspaceRepoPanel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	left, gitLeft := syncFixture(t)
	right, gitRight := syncFixture(t)
	gitLeft("branch", "topic")
	gitRight("switch", "-qc", "develop")
	gitRight("commit", "-qm", "server", "--allow-empty")
	must(t, os.WriteFile(filepath.Join(right, "a"), []byte("edited"), 0600))
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: left, Name: "Website"}, {Path: right, Name: "Backend"}, {Path: t.TempDir(), Name: "Notes"}}}))
	a.w, a.h = 1240, 700
	prepareStatusPainter(a)
	a.icons[iconFolder] = box{w: 20, h: 20}
	a.strong = a.small
	a.focused = true
	a.rebuild()
	a.open(filepath.Join(a.workspace.folders[0].key, "a"))
	a.git.requested = true
	waitRepoPanel(t, a)
	if len(a.git.panel.repos) != 2 || a.selectedRepo().root != left || a.graph != nil || a.git.branch != "" {
		t.Fatal("wrong repositories or loaded hidden panel")
	}
	clickBranch(a)
	waitRepoPanel(t, a)
	if !a.graphPanelOpen() || a.history != nil || a.graph == nil || a.graph.branch != "test/main" || len(a.graph.rows) != 1 || len(a.graph.rows[0].refs) < 2 {
		t.Fatal("missing local graph or labels")
	}
	gear, search := a.syncGear(), a.graphSearchButton()
	if gear.w == 0 || search.x+search.w != gear.x {
		t.Fatal("overlapping controls")
	}
	clickAt(a, gear.x+10, gear.y+12)
	if !a.GitControls || a.syncHeight() != syncRow {
		t.Fatal("gear did not reveal controls")
	}
	a.drawStatus()
	b := a.status.repo
	clickAt(a, b.x+10, b.y+12)
	if a.picker == nil || len(a.picker.menu) != 3 {
		t.Fatal("repository selector", a.notice)
	}
	selectMergeRow(t, a, "Backend")
	waitRepoPanel(t, a)
	if a.GitFolder != a.workspace.folders[1].key || a.selectedRepo().root != right || a.graph.branch != "develop" || a.graph.rows[0].subject != "server" || a.statusGitState().count != 1 || a.activeName() != filepath.Join(a.workspace.folders[0].key, "a") {
		t.Fatal("pin changed the editor or failed to update status")
	}
	a.drawStatus()
	b = a.status.git
	clickAt(a, b.x+10, b.y+12)
	if a.picker == nil || !strings.HasPrefix(a.picker.title.label, "Backend") || a.picker.menu[0].label != "a" {
		t.Fatal("changes targeted the wrong repository")
	}
	a.finishCommands(false)
	b = a.status.branches
	clickAt(a, b.x+10, b.y+12)
	waitWorkspaceMerge(t, a)
	if a.picker == nil || !strings.HasPrefix(a.picker.title.label, "Backend") {
		t.Fatal("switch branch targets wrong folder", a.notice)
	}
	a.finishCommands(false)
	a.openHistorySearch()
	a.history.query.set("server")
	a.updateHistoryQuery()
	if a.history.total != 1 {
		t.Fatal("selected repo search")
	}
	a.selectRepo("")
	waitRepoPanel(t, a)
	if a.selectedRepo().root != left || a.history.query.text != "server" || a.history.total != 0 {
		t.Fatal("did not preserve query across repositories")
	}
	a.clearHistorySearch()
	a.clearHistorySearch()
	waitRepoPanel(t, a)
	if !a.graphPanelOpen() || a.graph.branch != "test/main" {
		t.Fatal("did not return to selected panel")
	}
	a.open(filepath.Join(a.workspace.folders[1].key, "a"))
	waitRepoPanel(t, a)
	if a.selectedRepo().root != right || a.graph.branch != "develop" {
		t.Fatal("did not follow file")
	}
	a.selectRepo(a.workspace.folders[0].key)
	gitLeft("switch", "-q", "topic")
	must(t, os.WriteFile(filepath.Join(right, "a"), []byte("base\n"), 0600))
	a.repoSaved(a.activeName())
	waitRepoPanel(t, a)
	if a.git.panel.repos[1].status.count != 0 || a.graph.branch != "test/main" {
		t.Fatal("save should refresh only the saved folder")
	}
	a.git.requested = true
	waitRepoPanel(t, a)
	if a.graph.branch != "topic" || a.statusGitState().branch != "topic" {
		t.Fatal("external checkout failed")
	}
	a.setRestricted(true)
	waitRepoPanel(t, a)
	if a.selectedRepo() != nil || a.graph != nil {
		t.Fatal("restricted project still shows repository")
	}
}

func TestWorkspaceRepoStatusLayout(t *testing.T) {
	a := keyApp(t, emacsMode, strings.Repeat("x", 123456))
	a.workspace = &workspace{}
	a.git.panel.repo = folderRepo{key: "repo", root: t.TempDir(), display: "Very long repository name", status: gitStatus{branch: "feature/long-branch-name", count: 1234}}
	prepareStatusPainter(a)
	a.icons[iconFolder] = box{w: 20, h: 20}
	a.focus, a.keys.emacs.mark = "code", true
	a.current().Name = filepath.Join("repo", "long", "file", "name.ts")
	a.doc().set(point(a.doc().root.len()))
	a.h = 400
	for width := 540; width <= 1400; width += 5 {
		a.w, a.list = width, nil
		a.full()
		a.drawStatus()
		s := a.status
		right := 0
		for i, b := range []box{s.repo, s.branch, s.branches, s.git, s.path, s.cursor, s.indent, s.wrap, s.language, s.color, s.keyboard} {
			if i == 4 && b.w == 0 {
				continue
			}
			if b.w <= 0 || b.x < right || b.x+b.w > width {
				t.Fatalf("window %d, control %d, right %d, box %+v", width, i, right, b)
			}
			right = b.x + b.w
		}
	}
}
