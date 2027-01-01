package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

// A workspace graph is a read-only snapshot. Keep the chosen repository
// attached to the snapshot even if the user switches tabs during a request.
type workspaceGraph struct {
	repo   folderRepo
	repos  []folderRepo
	follow bool
}

func (a *app) openWorkspaceGraph() {
	if a.selectedRepo() != nil {
		a.openHistorySearch()
		return
	}
	a.workspaceRepos(func(repos []folderRepo) {
		if len(repos) == 0 {
			a.message("No available Git repositories")
			return
		}
		a.applyRepositories(repos)
		a.showRepoGraph(a.git.panel.workspaceGraph)
	})
}

// Only switch when the active file belongs to a different known root.
// A terminal, untitled tab or folder outside Git keeps the previous choice.
func (g *workspaceGraph) followFile(a *app) bool {
	if !g.follow || a.workspace == nil {
		return false
	}
	f, _ := a.folderFor(a.activeName())
	if f == nil || f.key == g.repo.key {
		return false
	}
	for i := range g.repos {
		if g.repos[i].key == f.key {
			g.repo = g.repos[i]
			return true
		}
	}
	return false
}

func (a *app) showRepoGraph(g workspaceGraph) {
	a.clearSearch()
	a.closeHistory()
	a.closeGitView()
	a.closeGraph()
	if !g.follow && g.repo.key != "" {
		a.GitFolder = g.repo.key
		a.checkpointSoon()
	}
	if len(g.repos) == 0 {
		g.repos = []folderRepo{g.repo}
	}
	a.applyRepositories(g.repos)
	a.history = startRepoGraph(g)
	a.history.fromPanel = a.prefs.GraphPanel
	a.focus = "tree"
	a.paint = true
}

func startRepoGraph(g workspaceGraph) *gitHistory {
	h, ctx, _ := newHistoryWalk("")
	h.workspaceGraph = &g
	h.head, h.branch = g.repo.status.head, g.repo.status.branch
	h.count, h.next = nil, nil
	close(h.source.ready)
	repo := g.repo
	go func() {
		b, err := readRepoGraph(ctx, repo)
		b.done, b.err = true, err
		select {
		case h.result <- b:
			postWake()
		case <-ctx.Done():
		}
	}()
	return h
}

func (a *app) workspaceCommit(g workspaceGraph, c historyCommit) {
	title := choice(iconBranch, g.repo.label(), nil).noted(g.repo.status.branch)
	var rows []menuAction
	if c.id != "" {
		title = choice(iconBranch, c.subject, nil).noted(c.author)
		rows = []menuAction{choice(iconFile, "View Commit Changes", func() { a.showWorkspacePatch(g.repo, "CommitPatch", c.id) }), a.copyID(c.id), choice(iconClipboard, "Copy Subject", func() { a.copyWithNotice(c.subject, "Copied commit subject", "commit subject") })}
	}
	if validMergeID(c.id) && g.repo.status.head != c.id && g.repo.snapshot.Operation == "" {
		rows = append(rows, choice(iconMerge, "Merge "+c.id[:7]+" into "+g.repo.status.branch+"…", func() { a.planWorkspaceMerge(g.repo, "", c.id, c.id[:7], true) }))
	}
	actions := []menuAction{choice(iconBranch, "Workspace Git Changes", a.workspaceChanges)}
	if g.repo.snapshot.Operation == "" {
		actions = append(actions, a.workspaceBranchMenu(g.repo))
	}
	if g.repo.snapshot.Operation == "" || g.repo.snapshot.Operation == "Merge" {
		actions = append(actions, a.mergeRepoAction(g.repo))
	}
	actions = append(actions, choice(iconBranch, "Refresh Graph", a.refreshRepoGraph))
	rows = append(rows, section("Repository", actions...)...)
	a.syncMenu(title, rows...)
}

func (s *remoteServer) gitData(ctx context.Context, op, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	reply, err := s.request(ctx, remotehost.Request{Op: "git", Git: remotehost.GitRequest{Operation: op, Name: name}})
	return reply.Git.Data, err
}

func readRepoGraph(ctx context.Context, repo folderRepo) (historyBatch, error) {
	var data []byte
	var err error
	if repo.server != nil {
		data, err = repo.server.gitData(ctx, "Graph", "")
	} else {
		var extra bool
		data, extra, err = readGitOutput(gitCommand(ctx, repo.root, remotehost.GraphArgs()...), maxDiffBytes)
		if extra {
			err = errPreviewLarge
		}
	}
	if err != nil {
		return historyBatch{}, err
	}
	b, err := parseRepoHistory(data, false)
	if err != nil {
		return b, err
	}
	var refs []gitRef
	for name, id := range repo.snapshot.Refs {
		refs = append(refs, gitRef{name: name, id: id})
	}
	if repo.server != nil {
		raw, _ := repo.server.gitData(ctx, "MergeRefs", "")
		for line := range strings.SplitSeq(string(raw), "\n") {
			f := strings.Split(line, "\x00")
			if len(f) == 4 && f[2] == "" {
				refs = append(refs, gitRef{name: f[1], id: firstText(f[3], f[0])})
			}
		}
	}
	slices.SortFunc(refs, func(a, b gitRef) int { return strings.Compare(a.name, b.name) })
	labels := groupHistoryRefs(refs)
	for i := range b.rows {
		b.rows[i].refs = labels[b.rows[i].id]
	}
	return b, nil
}

// The server uses the same NUL-delimited commit and file records as a
// single-folder walk. No display names or repository paths are parsed.
func parseRepoHistory(data []byte, file bool) (historyBatch, error) {
	var b historyBatch
	var graph historyGraph
	r := gitReader{data: string(data)}
	for len(r.data) > 0 {
		c, ok := r.commit()
		if !ok {
			return historyBatch{}, r.err
		}
		if file {
			r.fileChange(&c)
		} else {
			graph.connect(&c, r.field())
			b.columns = max(b.columns, len(graph), c.lane+1)
		}
		if r.err != nil {
			return historyBatch{}, r.err
		}
		b.rows = append(b.rows, c)
	}
	return b, nil
}

func (h *gitHistory) walkFolder(ctx context.Context, root, path string, server *remoteServer) {
	if server != nil {
		data, err := server.gitData(ctx, "Timeline", filepath.ToSlash(path))
		var b historyBatch
		if err == nil {
			b, err = parseRepoHistory(data, true)
		}
		b.err, b.done = err, true
		select {
		case h.result <- b:
			postWake()
		case <-ctx.Done():
		}
		return
	}
	// This window has no global HEAD. Resolve the file relative to the
	// worktree, including the prefix of a nested project.
	reader := &gitHistory{file: h.file, result: h.result}
	if root != "" && filepath.IsAbs(root) && !folderRestricted(root) {
		meta, err := gitCommand(ctx, root, "rev-parse", "--show-prefix", "HEAD").Output()
		if err == nil {
			prefix, id, ok := strings.Cut(string(meta), "\n")
			if ok {
				reader.head = strings.TrimSpace(id)
				path = prefix + path
			}
		}
	}
	reader.walk(ctx, root, path, nil, nil)
}

func (s *remoteServer) revisionData(ctx context.Context, root, blob string) ([]byte, error) {
	if s != nil {
		return s.gitData(ctx, "Blob", blob)
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("Repository unavailable")
	}
	return previewBlob(ctx, root, blob)
}
