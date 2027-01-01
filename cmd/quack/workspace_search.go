package main

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Snapshot all names and immutable draft trees on the UI thread. A change to
// workspace membership or scope cancels the previous result stream.
type folderQuery struct {
	key, root string
	remote    *sshProject
	drafts    map[string]*tree
	recent    []string
	options   matchOptions
}

func (a *app) workspaceQueries(drafts map[string]*tree, recent []string) []folderQuery {
	return a.folderQueries(drafts, recent, a.options, a.quick, false)
}
func (a *app) folderQueries(drafts map[string]*tree, recent []string, options matchOptions, quick, extension bool) []folderQuery {
	var jobs []folderQuery
	for _, f := range a.workspace.folders {
		if extension && (f.restricted || f.ssh != nil && f.ssh.server == nil) {
			continue
		}
		opts := options
		if !quick && opts.Folder != "" {
			owner, rel := a.folderFor(opts.Folder)
			if owner != f {
				continue
			}
			opts.Folder = rel
			if rel == "." {
				opts.Folder = ""
			}
		}
		j := folderQuery{key: f.key, root: f.Path, remote: f.ssh, drafts: map[string]*tree{}, options: opts}
		if j.remote != nil && !a.WorkspaceSSH[f.Path] {
			continue
		}
		for name, d := range drafts {
			if owner, rel := a.folderFor(name); owner == f {
				j.drafts[rel] = d
			}
		}
		for _, name := range recent {
			if owner, rel := a.folderFor(name); owner == f {
				j.recent = append(j.recent, rel)
			}
		}
		jobs = append(jobs, j)
	}
	return jobs
}

func searchWorkspace(ctx context.Context, jobs []folderQuery, query string, quick, symbols bool, out chan<- result) {
	defer close(out)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	// Keep network waits from occupying the local workers.
	local, remote := make(chan struct{}, 3), make(chan struct{}, 3)
	merged := make(chan result, 128)
	for _, job := range jobs {
		wg.Go(func() {
			pool := local
			if job.remote != nil {
				pool = remote
			}
			select {
			case pool <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-pool }()
			rows := make(chan result, 32)
			switch {
			case symbols:
				go job.symbols(ctx, query, rows)
			case quick:
				go quickFileSearch(ctx, job.root, query, rows, job.remote, job.recent)
			default:
				go searchProject(ctx, job.root, query, job.drafts, rows, job.remote, job.options)
			}
			for row := range rows {
				if row.problem != "" {
					row.problem = job.key + " · " + row.problem
				} else {
					if !filepath.IsLocal(row.path) {
						continue
					}
					row.path = filepath.Join(job.key, row.path)
				}
				select {
				case merged <- row:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() { wg.Wait(); close(merged) }()
	n := 0
	for row := range merged {
		select {
		case out <- row:
		case <-ctx.Done():
			return
		}
		if row.problem == "" {
			n++
			if n >= maxResults {
				return
			}
		}
	}
}
func (j folderQuery) symbols(ctx context.Context, query string, out chan<- result) {
	defer close(out)
	query = strings.ToLower(strings.TrimSpace(query))
	s := lspSnapshot{dir: j.root, roots: j.drafts}
	if j.remote != nil {
		s.dir = ""
	}
	s.projectOutlines(ctx, func(label string, loc lspbridge.Location) bool {
		if query != "" && !subsequence(strings.ToLower(label), query) {
			return ctx.Err() == nil
		}
		select {
		case out <- result{path: loc.Name, preview: label, line: loc.Line + 1, pos: loc.Character}:
			return true
		case <-ctx.Done():
			return false
		}
	})
}
func (a *app) workspaceSymbols() {
	drafts := map[string]*tree{}
	for _, t := range a.Tabs {
		if !t.Untitled && t.diff == nil && t.doc != nil && !t.doc.binary() && t.doc.root.len() <= lspbridge.MaxDocument {
			drafts[t.Name] = t.doc.root
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.output = make(chan result, 128)
	go searchWorkspace(ctx, a.workspaceQueries(drafts, nil), a.search.text, true, true, a.output)
}
