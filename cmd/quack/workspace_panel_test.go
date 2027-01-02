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
	click := event{kind: evDown, button: 3, x: 10, y: a.commitPane().origin() + 4}
	a.mouse(click)
	if a.picker != nil || a.treeMenu == nil || a.treeMenu.x != click.x || a.treeMenu.y != click.y || a.treeMenu.action(0).label != "View Commit Changes" || a.focus != "graph" {
		t.Fatal("panel right-click did not open the commit context menu", a.notice)
	}
	a.treeMenu = nil
	gear, search := a.syncGear(), a.graphSearchButton()
	if gear.w == 0 || search.x+search.w != gear.x {
		t.Fatal("overlapping controls")
	}
	clickAt(a, gear.x+10, gear.y+12)
	if !a.GitControls || a.syncHeight() != syncRow+23 {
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
	if a.picker != nil || a.changesRepo() == nil || a.changesRepo().root != right || len(a.entries) != 3 || a.entries[1].name != "a" || a.gitView.split != 2 {
		t.Fatal("changes targeted the wrong repository", a.entries)
	}
	o := waitStageOverview(t, a)
	if !a.showingKept() || a.review.item.staged || len(o.files) != 1 || o.files[0].name != "a" || !strings.Contains(a.current().title(), "Backend") {
		t.Fatal("missing unstaged tab", o)
	}
	a.drawStatus()
	b = a.status.git
	clickAt(a, b.x+10, b.y+12)
	if a.gitView != nil {
		t.Fatal("changes did not toggle closed")
	}
	a.switchTab(0)
	a.drawStatus()
	b = a.status.branches
	clickAt(a, b.x+10, b.y+12)
	waitBranchPicker(t, a)
	if !a.picking(branchPicker) || !strings.HasPrefix(a.picker.title.label, "Backend") {
		t.Fatal("switch branch targets wrong folder", a.notice)
	}
	a.finishCommands(false)
	a.openHistorySearch()
	a.history.query.set("server")
	a.updateHistoryQuery()
	waitRepoPanel(t, a)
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

func TestWorkspaceTreeGitColors(t *testing.T) {
	left, git := gitFixture(t)
	right, _ := gitFixture(t)
	write := func(root, name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte(body), 0600))
	}
	write(left, "src/main.go", "tracked")
	git("add", "src/main.go")
	git("commit", "-qm", "track main")
	write(left, ".gitignore", "build/\n*.go\n")
	write(right, ".gitignore", "*.txt\n")
	for _, root := range []string{left, right} {
		write(root, "build/out.bin", "cached")
		write(root, "src/extra.go", "new")
		write(root, "src/data.txt", "new")
	}
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{
		{Path: left, Name: "Project"}, {Path: right, Name: "Project"}, {Path: filepath.Join(left, "src")}, {Path: t.TempDir()},
	}}))
	a.palette = &themes[0]
	a.git.requested = true
	waitRepoPanel(t, a)
	if len(a.git.panel.repos) != 2 {
		t.Fatal("nested folder should share its repository in the picker")
	}
	check := func(folder int, path string, dir bool, want gitKind, color ink) {
		t.Helper()
		e := entry{name: filepath.Join(a.workspace.folders[folder].key, path), dir: dir}
		kind := a.treeKind(e)
		label, _ := a.treeColors(e, kind)
		if kind != want || label != color {
			t.Fatalf("%s got %v/%x, want %v/%x", e.name, kind, label, want, color)
		}
	}
	for i := range 2 {
		a.selectRepo(a.workspace.folders[i].key)
		check(0, "build", true, gitIgnored, a.muted)
		check(0, "build/out.bin", false, gitIgnored, a.muted)
		check(0, "src/extra.go", false, gitIgnored, a.muted)
		check(0, "src/main.go", false, gitClean, a.fg)
		check(0, "src/data.txt", false, gitUntracked, a.gitNew)
		check(0, "src", true, gitUntracked, a.fg)
		check(1, "build", true, gitUntracked, a.gitNew)
		check(1, "build/out.bin", false, gitUntracked, a.gitNew)
		check(1, "src/extra.go", false, gitUntracked, a.gitNew)
		check(1, "src/data.txt", false, gitIgnored, a.muted)
		check(2, "extra.go", false, gitIgnored, a.muted)
		check(3, "src/data.txt", false, gitClean, a.fg)
	}
	a.scale = 1
	a.files.glyphs = make(map[rune]glyph)
	for _, r := range "extra.go · Project…" {
		a.files.glyphs[r] = glyph{advance: 8}
	}
	a.open(filepath.Join(a.workspace.folders[0].key, "src", "extra.go"))
	a.layoutTabs(600)
	if a.tabRow.titles[0].kind != gitIgnored {
		t.Fatal("ignored tab in unselected repository")
	}
	write(left, ".gitignore", "*.txt\n")
	a.repoSaved(filepath.Join(a.workspace.folders[0].key, ".gitignore"))
	waitRepoPanel(t, a)
	a.layoutTabs(600)
	if a.tabRow.titles[0].kind != gitUntracked {
		t.Fatal("tab kept stale ignored color")
	}
	check(0, "build/out.bin", false, gitUntracked, a.gitNew)
	check(0, "src/extra.go", false, gitUntracked, a.gitNew)
	check(2, "extra.go", false, gitUntracked, a.gitNew)
	check(2, "data.txt", false, gitIgnored, a.muted)
	check(1, "src/data.txt", false, gitIgnored, a.muted)
	a.setRestricted(true)
	waitRepoPanel(t, a)
	check(0, "src/data.txt", false, gitClean, a.fg)
}

func TestWorkspaceChangesFollowFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	left, _ := syncFixture(t)
	right, git := syncFixture(t)
	must(t, os.WriteFile(filepath.Join(left, "left-only"), []byte("new\n"), 0600))
	must(t, os.WriteFile(filepath.Join(right, "a"), []byte("staged\n"), 0600))
	git("add", "a")
	must(t, os.WriteFile(filepath.Join(right, "a"), []byte("staged\nworking\n"), 0600))
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: left}, {Path: right}}}))
	a.w, a.h = 1240, 700
	prepareStatusPainter(a)
	a.icons[iconFolder] = box{w: 20, h: 20}
	a.strong = a.small
	a.focused = true
	a.rebuild()
	a.git.requested = true
	waitRepoPanel(t, a)
	clickChanges := func() {
		a.drawStatus()
		b := a.status.git
		clickAt(a, b.x+10, b.y+12)
	}
	name := filepath.Join(a.workspace.folders[1].key, "a")
	a.open(name)
	a.LeftSidebarHidden = true
	clickChanges()
	o := waitStageOverview(t, a)
	if a.LeftSidebarHidden || a.gitView == nil || a.gitView.split != 2 || len(a.entries) != 4 || !a.entries[3].staged || len(o.files) != 1 || o.files[0].name != "a" || o.added != 1 || o.removed != 0 {
		t.Fatal("wrong unstaged changes", a.entries, o)
	}
	a.keepPreview()
	kept := a.current()
	a.openChangeFromOverview("a", 2)
	if a.activeName() != name {
		t.Fatal("opened wrong folder", a.activeName())
	}
	a.open(filepath.Join(a.workspace.folders[0].key, "a"))
	waitRepoPanel(t, a)
	clickChanges()
	o = waitStageOverview(t, a)
	if len(o.files) != 1 || o.files[0].name != "left-only" || a.current() == kept {
		t.Fatal("reused other folder's overview", o)
	}
	for i, tab := range a.Tabs {
		if tab == kept {
			a.switchTab(i)
			break
		}
	}
	o = waitStageOverview(t, a)
	if a.selectedRepo().root != right || len(o.files) != 1 || o.files[0].name != "a" {
		t.Fatal("lost original repository", o)
	}
	a.openReview(entry{dir: true, staged: true})
	o = waitStageOverview(t, a)
	if !a.review.item.staged || o.removed != 1 {
		t.Fatal("wrong staged overview", o)
	}
	git("reset", "-q", "HEAD", "--", "a")
	a.git.requested = true
	waitRepoPanel(t, a)
	o = waitStageOverview(t, a)
	if len(o.files) != 0 || len(a.entries) != 3 || a.gitView.split != 2 {
		t.Fatal("stale staged overview after refresh", a.entries, o)
	}
}

func TestWorkspaceBranchBadges(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	left, _ := syncFixture(t)
	right, gitRight := syncFixture(t)
	gitRight("switch", "-qc", "develop")
	gitRight("commit", "-qm", "server", "--allow-empty")
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: left, Name: "Website"}, {Path: right, Name: "Backend"}, {Path: t.TempDir(), Name: "Notes"}}}))
	a.w, a.h = 1240, 700
	prepareStatusPainter(a)
	a.files = a.small
	a.icons[iconRight] = box{w: 20, h: 20}
	clear(a.Expanded)
	a.focused = true
	a.rebuild()
	a.git.requested = true
	waitRepoPanel(t, a)
	folders := a.workspace.folders
	click := func(i int, branch string) {
		t.Helper()
		p, _ := a.sidebarPanes()
		a.drawSidebarPane(p)
		if folders[2].branchBadge.w != 0 {
			t.Fatal("badge on plain folder")
		}
		b := folders[i].branchBadge
		if b.x != 36+a.width(&a.files, folders[i].shortName())+7 || b.w != a.width(a.graphFont(), branch)+2*historyBadgePad {
			t.Fatalf("unexpected %s badge %v", branch, b)
		}
		a.win = &window{}
		for _, hit := range []struct{ x, cursor int }{{b.x - 1, cursorArrow}, {b.x, cursorHand}, {b.x + b.w - 1, cursorHand}, {b.x + b.w, cursorArrow}} {
			a.mouse(event{kind: evMouse, x: hit.x, y: b.y + b.h/2})
			if a.win.cursor != hit.cursor {
				t.Fatalf("branch cursor at %d = %d, want %d", hit.x, a.win.cursor, hit.cursor)
			}
		}
		a.win = nil
		clickAt(a, b.x+b.w/2, b.y+b.h/2)
		waitRepoPanel(t, a)
		if a.GitFolder != folders[i].key || a.graph == nil || a.graph.branch != branch || a.Expanded[folders[i].key] {
			t.Fatalf("click on %s selected %q, expanded %v", branch, a.GitFolder, a.Expanded)
		}
	}
	click(1, "develop")
	if a.graph.rows[0].subject != "server" {
		t.Fatal("wrong commit graph")
	}
	click(0, "test/main")
	b := folders[0].branchBadge
	clickAt(a, 40, b.y+b.h/2)
	if !a.Expanded[folders[0].key] {
		t.Fatal("folder label did not expand")
	}
}

func TestWorkspaceSyncControls(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	left, other := syncFixture(t)
	other("remote", "remove", "origin")
	right, git := syncFixture(t)
	must(t, os.WriteFile(filepath.Join(right, "a"), []byte("incoming\n"), 0600))
	git("commit", "-am", "incoming")
	git("push", "origin", "HEAD")
	git("reset", "--hard", "HEAD~")
	git("update-ref", "refs/remotes/origin/test/main", "HEAD")
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: left}, {Path: right}}}))
	a.w, a.h, a.Width = 1240, 700, 320
	prepareStatusPainter(a)
	a.focused = true
	a.rebuild()
	a.GitFolder = a.workspace.folders[1].key
	a.git.requested = true
	waitRepoPanel(t, a)
	clickBranch(a)
	waitRepoPanel(t, a)
	a.GitControls = true
	press := func(i int) {
		t.Helper()
		clickAt(a, 5+(a.Width-11)*(2*i+1)/8, a.syncHeader()+gitHeaderHeight+10)
		waitSync(t, a)
		waitRepoPanel(t, a)
	}
	press(0)
	selectMergeRow(t, a, "Fetch origin")
	waitSync(t, a)
	waitRepoPanel(t, a)
	if a.selectedRepo().snapshot.Pull.Count != 1 || a.syncHeight() != syncRow+23 {
		t.Fatal("missing incoming count", a.notice, a.selectedRepo().snapshot.Pull)
	}
	clickAt(a, a.Width*3/4, a.syncHeader()+gitHeaderHeight+syncRow+8)
	waitSync(t, a)
	if !strings.Contains(strings.Join(menuNames(a), " "), "incoming") {
		t.Fatal("incoming preview", menuNames(a))
	}
	a.finishCommands(false)
	a.open(filepath.Join(a.GitFolder, "a"))
	a.typed("draft ")
	press(1)
	if snapshotFor(t, right).Pull.Count != 1 || !a.doc().dirty() {
		t.Fatal("draft not protected", a.notice)
	}
	a.doc().history(false)
	a.open(filepath.Join(a.workspace.folders[0].key, "a"))
	a.typed("unrelated ")
	press(1)
	if a.picker != nil || snapshotFor(t, right).Pull.Count != 0 || !a.doc().dirty() || contents(a.doc().root) != "unrelated base\n" {
		t.Fatal("pull", a.notice, menuNames(a))
	}
	git("commit", "--allow-empty", "-qm", "outgoing")
	a.git.requested = true
	waitRepoPanel(t, a)
	press(2)
	if !strings.Contains(strings.Join(menuNames(a), " "), "outgoing") || snapshotFor(t, right).Push.Count != 1 {
		t.Fatal("push review", menuNames(a), a.notice)
	}
	a.finishCommands(false)
	press(3)
	if !strings.Contains(strings.Join(menuNames(a), " "), "Manage Remotes") {
		t.Fatal(menuNames(a))
	}

	a.finishCommands(false)
	a.selectRepo(a.workspace.folders[0].key)
	waitRepoPanel(t, a)
	gear := a.syncGear()
	clickAt(a, gear.x+10, gear.y+12)
	if a.syncHeight() != 0 || !strings.Contains(strings.Join(menuNames(a), " "), "Manage Remotes") {
		t.Fatal("local only", menuNames(a))
	}
}
