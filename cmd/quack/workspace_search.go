package main

import (
	"bytes"
	"context"
	"io"
	"os"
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
	offline   bool
	cached    map[string]string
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
		if f.ssh != nil && (f.failure == "Offline" || f.ssh.sftp.Load()) {
			a.snapshotOffline(&j)
		}
		jobs = append(jobs, j)
	}
	return jobs
}

// Only use files already retained by the editor. Never send a search to
// a disconnected host or populate its cache by walking the project.
func (a *app) snapshotOffline(j *folderQuery) {
	j.offline = true
	j.cached = map[string]string{}
	if j.drafts == nil {
		j.drafts = map[string]*tree{}
	}
	for _, t := range a.Tabs {
		if t.diff != nil || t.Untitled || t.page != nil {
			continue
		}
		name := t.Name
		if a.workspace != nil {
			owner, rel := a.folderFor(name)
			if owner == nil || owner.key != j.key {
				continue
			}
			name = rel
		}
		if t.doc != nil {
			j.cached[name] = ""
			if !t.doc.binary() {
				j.drafts[name] = t.doc.root
			}
		} else if t.offline != "" {
			j.cached[name] = ""
			if !t.Binary && !t.dirty() && t.Size <= 8<<20 {
				j.cached[name] = t.offline
			}
		}
	}
}

func (j folderQuery) searchOffline(ctx context.Context, query string, quick, symbols bool, out chan<- result) {
	label := "Offline · open files only"
	if j.remote != nil && j.remote.sftp.Load() {
		label = "SFTP · open files only"
	}
	select {
	case out <- result{problem: label}:
	case <-ctx.Done():
		close(out)
		return
	}
	for _, name := range sortedPaths(j.cached) {
		if ctx.Err() != nil {
			close(out)
			return
		}
		if quick && !symbols {
			if subsequence(strings.ToLower(name), strings.ToLower(query)) {
				select {
				case out <- result{path: name, pos: -1}:
				case <-ctx.Done():
					close(out)
					return
				}
			}
			continue
		}
		path := j.cached[name]
		if path == "" || !j.options.scoped(name) {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
		f.Close()
		if err == nil && len(b) <= 8<<20 && !binarySample(b, false) {
			j.drafts[name] = (*tree)(nil).replace(0, 0, string(b[bomSize(b):]))
		}
	}
	switch {
	case symbols:
		j.symbols(ctx, query, out)
	case quick:
		close(out)
	default:
		searchSources(ctx, j.root, query, j.drafts, out, j.remote, true, j.options)
	}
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
			case job.offline:
				go job.searchOffline(ctx, query, quick, symbols, rows)
			case symbols:
				go job.symbols(ctx, query, rows)
			case quick:
				go quickFileSearch(ctx, job.root, query, rows, job.remote, job.recent)
			default:
				go searchProject(ctx, job.root, query, job.drafts, rows, job.remote, job.options)
			}
			for row := range rows {
				if row.problem != "" {
					if job.key != "" {
						row.problem = job.key + " · " + row.problem
					}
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
	emit := func(label string, loc lspbridge.Location) bool {
		if query != "" && !subsequence(strings.ToLower(label), query) {
			return ctx.Err() == nil
		}
		select {
		case out <- result{path: loc.Name, preview: label, line: loc.Line + 1, pos: loc.Character}:
			return true
		case <-ctx.Done():
			return false
		}
	}
	s.projectOutlines(ctx, emit)
	if j.offline || j.remote == nil || ctx.Err() != nil {
		return
	}
	// Filter on the host so the desktop only receives candidate lines.
	// Apply the same language-specific declarations as the local outline.
	const candidates = `^[ \t]*(?:#{1,6}[ \t]+|(?:[A-Za-z_$@*][A-Za-z0-9_$@*]*[ \t]+){0,6}(?:def|class|type|interface|enum|func|fn|sub|module|function|record|namespace|trait|struct|union|mod|fun|let|const|var)\b|[A-Za-z_$][A-Za-z0-9_$* ]*\()`
	err := j.remote.search(ctx, candidates, func(v sshReply) bool {
		if _, ok := j.drafts[v.Name]; ok || v.Line < 1 {
			return true
		}
		line := bytes.TrimSpace(v.Preview)
		kind := syntaxFor(v.Name)
		for _, rule := range symbolRules(kind) {
			match := rule.FindSubmatchIndex(line)
			if match == nil {
				continue
			}
			label := string(line[match[2]:match[3]])
			switch label {
			case "if", "while", "for", "switch", "catch", "with", "return":
				return true
			}
			col := bytes.Index(v.Preview, line) + match[2]
			return emit(label, lspbridge.Location{Name: v.Name, Line: v.Line - 1, Character: lspbridge.UTF16Len(string(v.Preview[:col]))})
		}
		return ctx.Err() == nil
	}, matchOptions{Regexp: true})
	if err != nil && ctx.Err() == nil {
		select {
		case out <- result{problem: "Offline · open files only"}:
		case <-ctx.Done():
		}
	}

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
	jobs := []folderQuery{{remote: a.remote, drafts: drafts}}
	if a.workspace != nil {
		jobs = a.folderQueries(drafts, nil, matchOptions{}, true, false)
	} else if a.searchOffline() {
		a.snapshotOffline(&jobs[0])
	}
	var replies chan lspbridge.Reply
	if c := a.lsp; c != nil && c.prefix == a.languagePrefix() && c.server == a.activeRemoteServer() && a.lspAvailable() {
		if s, err := a.lspSnapshot(lspbridge.WorkspaceSymbol, 0, ""); err == nil {
			s.query.Query = strings.TrimSpace(a.search.text)
			replies = make(chan lspbridge.Reply, 1)
			go func() { reply, _ := s.run(ctx, c); replies <- reply }()
		}
	}
	go collectWorkspaceSymbols(ctx, jobs, a.search.text, replies, a.output)
}

// An already-running language server may know symbols absent from the
// lightweight outlines. Never start one just to search another folder.
func collectWorkspaceSymbols(ctx context.Context, jobs []folderQuery, query string, replies <-chan lspbridge.Reply, out chan<- result) {
	defer close(out)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	rows := make(chan result, 128)
	go searchWorkspace(ctx, jobs, query, true, true, rows)
	seen := map[lspbridge.Location]bool{}
	add := func(v result) bool {
		if v.problem == "" {
			key := lspbridge.Location{Name: v.path, Line: v.line - 1, Character: v.pos}
			if seen[key] {
				return true
			}
			seen[key] = true
		}
		select {
		case out <- v:
			return len(seen) < maxResults
		case <-ctx.Done():
			return false
		}
	}
	for rows != nil || replies != nil {
		select {
		case <-ctx.Done():
			return
		case row, ok := <-rows:
			if !ok {
				rows = nil
				continue
			}
			if !add(row) {
				return
			}
		case reply := <-replies:
			replies = nil
			for _, symbol := range reply.Symbols {
				loc := symbol.Location
				if !add(result{path: loc.Name, line: loc.Line + 1, pos: loc.Character, preview: symbol.Label}) {
					return
				}
			}
		}
	}
}

func (a *app) searchOffline() bool {
	return a.remote != nil && (a.remote.sftp.Load() || a.remote.watch != nil && a.remote.watch.delay > 0)
}
