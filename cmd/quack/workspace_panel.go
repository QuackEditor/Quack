package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Keep the workspace selection separate from a.git.gitStatus. The latter
// grants single-project commands access to a.root, which may be a manifest.
type repoPanel struct {
	workspaceGraph
	folders      []folderRepo
	byKey        map[string]*folderRepo // all workspace folders, before deduplicating repositories
	version      uint64                 // invalidate cached tab colors when folder statuses arrive
	localPending int
	saved        map[string]bool
	results      chan repoResult
	cancel       context.CancelFunc
}

type repoResult struct {
	index int
	repo  folderRepo
}

// Saving a file should not connect to unrelated SSH hosts or rescan
// every other checkout. Coalesce saves while a previous scan is in flight.
func (a *app) repoSaved(name string) {
	f, _ := a.folderFor(name)
	if f == nil {
		return
	}
	p := &a.git.panel
	if p.saved == nil {
		p.saved = map[string]bool{}
	}
	p.saved[f.key] = true
	// A parent .gitignore can also affect a subfolder opened as its own root.
	if r := p.byKey[f.key]; r != nil && r.snapshot.Root != "" && r.server == nil {
		for key, other := range p.byKey {
			if other.snapshot.Root == r.snapshot.Root {
				p.saved[key] = true
			}
		}
	}
}

func (p *repoPanel) stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.results, p.folders = nil, nil, nil
	p.localPending = 0
}

func (a *app) selectedRepo() *folderRepo {
	r := &a.git.panel.repo
	if r.root == "" || !a.workspaceGitEnabled() || a.restricted() {
		return nil
	}
	return r
}

func (a *app) statusGitState() *gitStatus {
	if r := a.selectedRepo(); r != nil {
		return &r.status
	}
	return &a.git.gitStatus
}

// Discover repositories without consuming the foreground command's scan
// slot. Never let an offline SSH host delay the first local result.
func (a *app) pollRepoPanel(now time.Time) {
	g := &a.git
	p := &g.panel
	if a.restricted() {
		if a.changesRepo() != nil {
			a.closeGitView()
		}
		p.stop()
		if p.byKey != nil {
			p.version++
		}
		p.saved, p.byKey = nil, nil
		p.workspaceGraph = workspaceGraph{}
		g.requested = false
		return
	}
	for p.results != nil {
		select {
		case v, ok := <-p.results:
			if !ok {
				a.applyRepositories(distinctRepos(p.folders))
				p.version++
				p.stop()
				break
			}
			p.folders[v.index] = v.repo
			a.paint = true
			if v.repo.server == nil {
				p.localPending--
			}
			// Publish available local roots together, in workspace order,
			// even when an earlier folder is waiting on SSH.
			if p.repo.root == "" && (p.localPending == 0 && a.GitFolder == "" || v.repo.key == a.GitFolder && v.repo.status.branch != "") {
				a.applyRepositories(distinctRepos(p.folders))
				p.version++
			}
		default:
			return
		}
	}
	if !g.requested && len(p.saved) == 0 || a.repoJob != nil || a.saving != nil {
		return
	}
	folders := a.repoSources()
	// An explicit refresh also discovers newly created repositories.
	p.folders = make([]folderRepo, len(folders))
	var jobs []folderRepo
	var indices []int
	// Keep the last snapshot visible while a folder refreshes. The
	// worker only sends values, so these pointers stay on the UI thread.
	previous := p.byKey
	p.byKey = make(map[string]*folderRepo, len(folders))
	for i, r := range folders {
		if old := previous[r.key]; old != nil && old.server == r.server && old.root == r.root {
			p.folders[i] = *old
		}
		p.byKey[r.key] = &p.folders[i]
	}
	// Start local checks first, but always use the source order for display.
	for _, remote := range []bool{false, true} {
		for i, r := range folders {
			if (r.server != nil) != remote {
				continue
			}
			if !g.requested && !p.saved[r.key] {
				continue
			}
			if !remote {
				p.localPending++
			}
			jobs = append(jobs, r)
			indices = append(indices, i)
		}
	}
	g.requested, g.started, p.saved = false, now, nil
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan repoResult, len(jobs))
	p.results, p.cancel = ch, cancel
	go func() {
		scanRepos(ctx, jobs, func(i int, repo folderRepo) {
			ch <- repoResult{indices[i], repo}
			postWake()
		})
		close(ch)
		postWake()
	}()
}

func (a *app) applyRepositories(repos []folderRepo) {
	defer a.refreshFolderChanges()
	p := &a.git.panel
	prev := p.repo
	p.workspaceGraph = workspaceGraph{repos: repos, follow: a.GitFolder == ""}
	if len(repos) > 0 {
		p.repo = repos[0]
		for _, r := range repos {
			if r.key == a.GitFolder || p.follow && r.root == prev.root {
				p.repo = r
				break
			}
		}
		p.followFile(a)
		// Refresh the actions with the new working tree state. The graph
		// itself only needs another walk if HEAD or its labels moved.
		for _, h := range []*gitHistory{a.history, a.graph} {
			if h == nil || h.workspaceGraph == nil {
				continue
			}
			old := &h.workspaceGraph.repo
			if old.root == p.repo.root && old.server == p.repo.server {
				h.refresh = h.refresh || !maps.Equal(old.snapshot.Refs, p.repo.snapshot.Refs)
				*h.workspaceGraph = p.workspaceGraph
			}
		}
	}
	a.paint = true
}

// Multiple workspace folders can share one entry in the repository picker.
func (a *app) selectFolderGraph(key string) {
	p := &a.git.panel
	folder := p.byKey[key]
	if folder == nil || folder.status.branch == "" {
		return
	}
	// A folder can finish scanning while the picker still awaits other hosts.
	if p.results != nil {
		a.applyRepositories(distinctRepos(p.folders))
	}
	for i := range p.repos {
		r := &p.repos[i]
		if r.repoID() == folder.repoID() {
			a.selectRepo(r.key)
			if a.GitFolder == r.key && !a.graphPanelOpen() {
				a.toggleBranchPanel()
			}
			return
		}
	}
}

// One selection drives the status bar, the branch panel and the full
// search. A manual selection is saved by stable folder key, not by index.
func (a *app) selectRepo(key string) {
	p := &a.git.panel
	if key != "" {
		i := slices.IndexFunc(p.repos, func(r folderRepo) bool { return r.key == key })
		if i < 0 || !a.repoAvailable(p.repos[i]) {
			a.message("Repository unavailable")
			return
		}
		p.repo = p.repos[i]
	}
	a.GitFolder = key
	p.follow = key == ""
	a.pollRepoGraph()
	a.checkpointSoon()
	a.paint = true
}

func (a *app) pickRepository() {
	p := &a.git.panel
	var rows []menuAction
	if a.workspace != nil {
		rows = append(rows, checkChoice(p.follow, "Follow Active File", func() { a.selectRepo("") }))
	}
	var roots []menuAction
	for _, r := range p.repos {
		icon := iconFolder
		if r.server != nil {
			icon = iconRemote
		}
		if r.root == p.repo.root {
			icon = iconCheck
		}
		name := r.label()
		if slices.ContainsFunc(p.repos, func(other folderRepo) bool { return other.root != r.root && other.label() == name }) {
			name += " · " + r.root
		}
		note := a.refAction(r.snapshot, iconBranch, "%s", nil, r.snapshot.current())
		if r.status.count > 0 {
			note.label += fmt.Sprintf("  ·  %d changed", r.status.count)
		}
		item := choice(icon, name, func() { a.selectRepo(r.key) }).notedRef(note)
		item.whole = item.text() + " " + r.root
		roots = append(roots, item)
	}
	rows = append(rows, section("Repositories", roots...)...)
	a.syncMenu(choice(iconFolder, repositoryPicker, nil), rows...)
}

func (a *app) pollRepoGraph() {
	p := &a.git.panel
	h, full := a.graph, false
	if a.history != nil && a.history.workspaceGraph != nil {
		h, full = a.history, true
	}
	if a.selectedRepo() == nil {
		if len(p.repos) == 0 && p.results == nil && !a.git.requested {
			if full {
				a.closeHistory()
			}
			if a.graph != nil && a.graph.workspaceGraph != nil {
				a.closeGraph()
			}
		}
		return
	}
	if p.followFile(a) || a.changesRepo() != nil && a.changesRepo().key != p.repo.key {
		a.refreshFolderChanges()
		a.paint = true
	}
	if !full && (!a.graphPanelOpen() || a.LeftSidebarHidden) {
		return
	}
	if h != nil && h.workspaceGraph != nil {
		prev := &h.workspaceGraph.repo
		if prev.root == p.repo.root && prev.server == p.repo.server && !h.refresh && !h.moved(p.repo.status) {
			return
		}
	}
	next := startRepoGraph(p.workspaceGraph)
	if h != nil {
		if h.workspaceGraph != nil && h.workspaceGraph.repo.root == p.repo.root {
			next.resume(h.root())
		}
		a.dismissCommitHint()
		a.releaseHistory(h, nil)
	}
	if full {
		next.fromPanel, next.query = h.fromPanel, h.query
		a.history = next
		if next.query.text != "" {
			a.updateHistoryQuery()
		}
	} else {
		a.graph = next
	}
	a.paint = true
}

const repoCaretWidth = 48
const repositoryPicker = "Select Git Repository"

func (a *app) repoReserve() int {
	if a.workspace != nil && a.selectedRepo() != nil {
		return repoCaretWidth + 7
	}
	return 0
}

func (a *app) drawStatusRepo(r *folderRepo, x, mid, room int) int {
	name := ""
	if room >= 32 {
		label := r.label()
		if f := a.workspace.byKey[r.key]; f != nil {
			label = f.shortName()
		}
		name = a.fitName(&a.small, label, min(180, room))
	}
	b := box{x, mid - statusHeight/2, repoCaretWidth + a.width(&a.small, name), statusHeight}
	a.status.repo = b
	fg, glyph := a.drawStatusButton(b, a.picking(repositoryPicker))
	icon := iconFolder
	if r.server != nil {
		icon = iconRemote
	}
	a.icon(icon, x+13, mid, glyph)
	a.note(x+26, mid+4, name, fg)
	a.icon(iconDown, x+b.w-10, mid, glyph)
	a.leftLine(x+b.w+3, mid-6, 12, a.border)
	return x + b.w + 7
}

func (a *app) repoActionMenu(r folderRepo) {
	var actions []menuAction
	if r.snapshot.Operation == "" {
		actions = append(actions, a.workspaceBranchMenu(r))
		if len(r.snapshot.Remotes) > 0 {
			for _, op := range []string{"Fetch", "Pull", "Push"} {
				actions = append(actions, choice(iconRemote, op+"…", func() { a.reviewRepoTransfer(r, op) }))
			}
		}
	}
	if r.snapshot.Operation == "" || r.snapshot.Operation == "Merge" {
		actions = append(actions, a.mergeRepoAction(r))
	}
	actions = append(actions, choice(iconGitDiff, "Show Changes", func() { a.showRepoChanges(r) }), choice(iconBranch, "Refresh Graph", a.refreshRepoGraph))
	actions = append(actions, section("Workspace", choice(iconGitDiff, "All Git Changes", a.workspaceChanges))...)
	a.syncMenu(choice(iconBranch, r.label()+" · "+r.status.branch, nil), actions...)
}

func (a *app) refreshRepoGraph() {
	a.git.requested = true
	if h := a.commits(); h != nil && h.workspaceGraph != nil {
		h.refresh = true
	}
}

func (a *app) reviewRepoTransfer(r folderRepo, op string) {
	if !a.repoAvailable(r) {
		a.message("Repository unavailable")
		return
	}
	if r.snapshot.Operation != "" {
		a.message("Finish the pending Git operation first")
		return
	}
	target := strings.Join(r.snapshot.Remotes, ", ")
	switch op {
	case "Push":
		target = r.snapshot.Push.name()
	case "Pull":
		target = r.snapshot.Pull.name()
	}
	title := choice(iconBranch, r.label()+" · "+r.status.branch, nil)
	a.syncMenu(title, cancelChoice(), choice(iconRemote, op, func() {
		a.runRepositories([]repositoryAction{{repo: r, op: op}})
	}).noted(target))
}

func (a *app) showRepoChanges(r folderRepo) {
	if !a.repoAvailable(r) {
		a.message("Repository unavailable")
		return
	}
	if a.workspace != nil {
		a.ensureFolderChanges(r)
		unstaged := entry{dir: true}
		a.revealGit(unstaged)
		a.openReview(unstaged)
		return
	}
	title := choice(iconGitDiff, r.label()+" · "+r.status.branch, nil)
	var rows, staged, changes []menuAction
	for _, name := range sortedPaths(r.status.paths) {
		m := r.status.paths[name]
		if m.kind <= gitIgnored {
			continue
		}
		item := choice(iconFile, name, func() { a.workspaceGitFile(r, name, m) }).noted(m.label())
		item.filePrefix = true
		if m.staged && !m.unstaged {
			staged = append(staged, item)
		} else {
			changes = append(changes, item)
		}
	}
	if r.snapshot.Operation == "Merge" {
		rows = append(rows, a.mergeRepoAction(r))
	} else if r.snapshot.Operation == "" && len(r.status.staged) > 0 {
		rows = append(rows, choice(iconCheck, "Commit Staged Changes…", func() {
			a.syncInput(title, "Commit message", "", func(message string) {
				if strings.TrimSpace(message) == "" {
					a.message("Enter a commit message")
					return
				}
				a.reviewRepositories([]repositoryAction{{repo: r, op: "Commit", message: message}}, nil)
			})
		}).noted(plural(len(r.status.staged), "file")))
	}
	if len(staged)+len(changes) == 0 {
		rows = append(rows, choice(iconCheck, "No changes", nil))
	}
	rows = append(rows, section("Changes", changes...)...)
	rows = append(rows, section("Staged", staged...)...)
	rows = append(rows, section("Workspace", choice(iconGitDiff, "All Git Changes", a.workspaceChanges))...)
	a.syncMenu(title, rows...)
}

func (a *app) repoControlsVisible() bool {
	return a.selectedRepo() != nil && a.gitView == nil && !a.sidebarCovered() &&
		(a.history != nil && a.history.workspaceGraph != nil || a.graphPanelOpen())
}

func (a *app) repoControls(r folderRepo, top int, button func(box, symbol, string, bool, func())) {
	n := 2
	sync := r.snapshot.Operation == "" && len(r.snapshot.Remotes) > 0
	if sync && a.Width >= 215 {
		n = 4
	}
	at := func(i int) box {
		x := 5 + (a.Width-11)*i/n
		return box{x, top + 4, 5 + (a.Width-11)*(i+1)/n - x, toolHeight + 1}
	}
	if sync {
		button(at(0), iconDownload, "Fetch", false, func() { a.reviewRepoTransfer(r, "Fetch") })
		if n == 4 {
			button(at(1), iconArrowDown, "Pull", false, func() { a.reviewRepoTransfer(r, "Pull") })
			button(at(2), iconArrowUp, "Push", false, func() { a.reviewRepoTransfer(r, "Push") })
		}
	} else if r.snapshot.Operation == "Merge" {
		button(at(0), iconMerge, "Resume", false, func() { a.resumeWorkspaceMerge(r, "") })
	} else {
		button(at(0), iconGitDiff, "Changes", false, func() { a.showRepoChanges(r) })
	}
	button(at(n-1), iconBranch, "More", true, func() { a.repoActionMenu(r) })
}

func (a *app) pickStatusBranch() {
	if r := a.selectedRepo(); r != nil {
		a.workspaceBranchMenu(*r).run()
		return
	}
	a.pickBranch()
}

// Return the folder label that fits beside the branch, leaving room for SSH hosts.
func (a *app) drawFolderBranch(f *workspaceFolder, left, mid, available, height int, bg ink, over bool) string {
	name := f.shortName()
	r := a.git.panel.byKey[f.key]
	if r == nil || r.status.branch == "" || a.restricted() || f.restricted {
		return name
	}
	if f.ssh != nil {
		available -= available / 3
	}
	const gap = 7
	font := a.graphFont()
	// Keep at least half the available space for long folder names.
	space := available - min(a.width(&a.files, name), available/2) - gap
	branch := a.fitName(font, r.status.branch, space-2*historyBadgePad)
	if branch == "" || branch == "…" {
		return name
	}
	w := a.width(font, branch) + 2*historyBadgePad
	name = a.fitName(&a.files, name, available-gap-w)
	x := left + a.width(&a.files, name) + gap
	h := min(height, a.graphPx(18))
	f.branchBadge = box{x, mid - h/2, w, h}
	tint := a.laneColor(0)
	a.historyBadge(x, mid, w, h, bg, tint, over && f.branchBadge.has(a.mx, a.my))
	a.graphNote(x+historyBadgePad, mid+a.graphPx(4), branch, tint)
	return name
}

func (a *app) folderBranchHit(item entry, x, y int) bool {
	if a.workspace == nil || !item.dir || item.depth != 0 || a.gitView != nil {
		return false
	}
	f := a.workspace.byKey[item.name]
	return f != nil && f.branchBadge.has(x, y)
}

func (a *app) overFolderBranch(x, y int) bool {
	if a.session == nil || a.workspace == nil || x >= a.Width || !a.rowHover() || a.history != nil || a.gitView != nil || a.sidebarCovered() || a.viewShown() || a.naming != nil {
		return false
	}
	p, _ := a.sidebarPanes()
	if y < p.top() || y >= p.top()+p.height {
		return false
	}
	i, _, _ := a.treeHit(p, y)
	return i >= 0 && i < len(a.entries) && a.folderBranchHit(a.entries[i], x, y)
}
