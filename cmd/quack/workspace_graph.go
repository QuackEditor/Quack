package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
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
	h, ctx, count := newHistoryWalk("")
	h.workspaceGraph = &g
	repo := g.repo
	h.head, h.branch, h.server = repo.status.head, repo.status.branch, repo.server
	go func() {
		h.source.refs, h.source.err = repoHistoryRefs(ctx, repo)
		close(h.source.ready)
		h.walk(ctx, repo.root, "", nil, count)
	}()
	return h
}

// Use the graph's hit targets and submenus, but keep Git operations on
// the selected folder and its helper, never the workspace manifest.
func (m graphMenu) workspaceActions(repo folderRepo, index int) []menuAction {
	a, c := m.a, m.c
	target := historyTarget{id: c.id}
	ref, label, name := "", c.id, shortRef(c.id)
	var list, copies []menuAction
	if index >= 0 {
		r := c.refs[index]
		ref, label, name = r.full(), r.full(), r.name
		target.branch = name
		if (!r.branch() || name != m.h.branch) && repo.snapshot.Operation == "" {
			label, args := "Checkout %s", []string{ref}
			if r.track != "" {
				label, args = "Checkout %s as %s", []string{ref, plain(r.track)}
			}
			list = section("checkout", m.act(iconCheckout, label, func() {
				if m.valid() {
					a.workspaceGitRead(repo, remotehost.GitRequest{}, true, func(fresh folderRepo, _ remotehost.GitReply) {
						if fresh.status.head != repo.status.head || fresh.status.branch != repo.status.branch {
							a.message(errCheckoutMoved.Error())
							return
						}
						a.switchWorkspaceRef(fresh, r, c.id)
					})
				}
			}, args...))
		}
		copies = m.refCopies(r, m.s.Refs[ref] == c.id)
	} else {
		list = section("view", choice(iconGitDiff, "View Commit Changes", func() { a.showWorkspacePatch(repo, "CommitPatch", c.id) }))
		list = append(list, m.commitRefs()...)
		copies = append(copies, a.copyID(c.id), choice(iconClipboard, "Copy Subject", func() {
			a.copyWithNotice(c.subject, "Copied commit subject", "commit subject")
		}), choice(iconClipboard, "Copy Message", func() { a.copyWorkspaceCommit(repo, c.id, "CommitMessage") }))
		if len(c.parents) < 2 {
			copies = append(copies, choice(iconClipboard, "Copy as Patch", func() { a.copyWorkspaceCommit(repo, c.id, "FormatPatch") }))
		}
		if _, github := m.s.github(""); github != "" && repo.server == nil {
			copies = append(copies, choice(iconExternal, "Open on GitHub", func() { a.openOnGitHub(m.s, c.id) }))
		}
	}
	if validMergeID(c.id) && m.away() && repo.snapshot.Operation == "" {
		list = append(list, section("change", m.act(iconMerge, "Merge %s into %s", func() {
			a.planWorkspaceMerge(repo, ref, c.id, name, true)
		}, label, m.s.current()))...)
	}
	list = append(list, m.compare(target, label)...)
	list = append(list, section("copy", copies...)...)
	if index >= 0 {
		return append(list, m.toCommit())
	}
	actions := []menuAction{choice(iconBranch, "Workspace Git Changes", a.workspaceChanges)}
	if repo.snapshot.Operation == "" {
		actions = append(actions, a.workspaceBranchMenu(repo))
	}
	if repo.snapshot.Operation == "" || repo.snapshot.Operation == "Merge" {
		actions = append(actions, a.mergeRepoAction(repo))
	}
	actions = append(actions, choice(iconBranch, "Refresh Graph", a.refreshRepoGraph))
	return append(list, section("Repository", actions...)...)
}

func (a *app) copyWorkspaceCommit(repo folderRepo, id, op string) {
	a.workspaceGitRead(repo, remotehost.GitRequest{Operation: op, Name: id}, false, func(_ folderRepo, result remotehost.GitReply) {
		text, what := string(result.Data), "patch"
		if op == "CommitMessage" {
			text, what = strings.TrimSuffix(text, "\n"), "commit message"
		} else if !strings.Contains(text, "\ndiff --git ") {
			a.message("This commit changes no files")
			return
		}
		a.copyWithNotice(text, "Copied "+what+" for "+shortRef(id), what)
	})
}

func (s *remoteServer) gitData(ctx context.Context, op, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	reply, err := s.request(ctx, remotehost.Request{Op: "git", Git: remotehost.GitRequest{Operation: op, Name: name}})
	return reply.Git.Data, err
}

// Use one SSH pipe for the walk. Backpressure at historyPage boundaries
// pauses Git without retaining the rest of the output in either process.
func (s *remoteServer) graphCommand(ctx context.Context, tips string, q *historyQuery, count bool) (*exec.Cmd, error) {
	req := remotehost.Request{Op: "graph", Root: s.project.root, Protocol: remotehost.Protocol, InputSize: len(tips)}
	req.Git.Operation = "Graph"
	if count {
		req.Git.Operation = "GraphCount"
	} else if q != nil {
		req.Git.Name = q.path
		if q.text != "" {
			req.Git.Mode = "message"
		}
	}
	header, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	cmd := s.project.sshCommand(ctx, s.command)
	cmd.Stdin = io.MultiReader(bytes.NewReader(append(header, '\n')), strings.NewReader(tips))
	return cmd, nil
}

func repoHistoryRefs(ctx context.Context, repo folderRepo) (map[string][]historyRef, error) {
	var refs []gitRef
	for name, id := range repo.snapshot.Refs {
		refs = append(refs, gitRef{name: name, id: id})
	}
	if repo.server != nil {
		raw, err := repo.server.gitData(ctx, "MergeRefs", "")
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			f := strings.Split(line, "\x00")
			if len(f) == 4 && f[2] == "" {
				refs = append(refs, gitRef{name: f[1], id: firstText(f[3], f[0])})
			}
		}
	}
	slices.SortFunc(refs, func(a, b gitRef) int { return strings.Compare(a.name, b.name) })
	return groupHistoryRefs(refs), nil
}

// The server uses the same NUL-delimited commit and file records as a
// single-folder walk. No display names or repository paths are parsed.
func parseRepoTimeline(data []byte) (historyBatch, error) {
	var b historyBatch
	r := gitReader{data: string(data)}
	for len(r.data) > 0 {
		c, ok := r.commit()
		if !ok {
			return historyBatch{}, r.err
		}
		r.fileChange(&c)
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
			b, err = parseRepoTimeline(data)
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
