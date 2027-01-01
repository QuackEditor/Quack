package main

import (
	"context"
	"errors"
	"path/filepath"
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
	a.workspaceRepos(func(repos []folderRepo) {
		if len(repos) == 0 {
			a.message("No available Git repositories")
			return
		}
		a.showRepoGraph(workspaceGraph{repos: repos, repo: repos[0], follow: true}.active(a))
	})
}

func (g workspaceGraph) active(a *app) workspaceGraph {
	if g.follow && a.workspace != nil {
		if f, _ := a.folderFor(a.activeName()); f != nil {
			for _, r := range g.repos {
				if r.key == f.key {
					g.repo = r
					break
				}
			}
		}
	}
	return g
}

func (a *app) showRepoGraph(g workspaceGraph) {
	a.clearSearch()
	a.closeHistory()
	a.closeGitView()
	h, ctx, _ := newHistoryWalk("")
	h.workspaceGraph = &g
	h.head, h.branch = g.repo.status.head, g.repo.label()+" · "+g.repo.status.branch
	h.count, h.next = nil, nil
	close(h.source.ready)
	a.history = h
	a.focus = "tree"
	a.paint = true
	go func() {
		b, err := readRepoGraph(ctx, g.repo)
		b.done, b.err = true, err
		select {
		case h.result <- b:
			postWake()
		case <-ctx.Done():
		}
	}()
}

func (a *app) repoSelector() box {
	if a.history == nil || a.history.workspaceGraph == nil || a.sidebarResults() != nil {
		return box{}
	}
	return a.gitHeaderButton(a.commitPane().header)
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
	actions = append(actions, choice(iconBranch, "Refresh Graph", func() {
		a.workspaceRepos(func(repos []folderRepo) {
			for _, repo := range repos {
				if repo.root == g.repo.root {
					g.repo, g.repos = repo, repos
					a.showRepoGraph(g.active(a))
					return
				}
			}
			a.message("Repository is unavailable")
		})
	}))
	rows = append(rows, section("Repository", actions...)...)
	if len(g.repos) > 1 {
		rows = append(rows, checkChoice(g.follow, "Follow Active File", func() { g.follow = !g.follow; a.showRepoGraph(g.active(a)) }))
		for _, repo := range g.repos {
			rows = append(rows, checkChoice(g.repo.root == repo.root, repo.label(), func() { g.follow = false; g.repo = repo; a.showRepoGraph(g) }).noted(repo.status.branch))
		}
	}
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
	return parseRepoHistory(data, false)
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
