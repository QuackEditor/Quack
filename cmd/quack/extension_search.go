package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The UI owns the request, never the work. Neither the editor's search nor
// a restored view can start, replace or consume a command's search.
type extensionQuery struct {
	call, run uint64
	view      *extensionView
	cancel    context.CancelFunc
}

type extensionResults[T any] struct {
	Items         []T  `json:"items"`
	Truncated     bool `json:"truncated"`
	SkippedDrafts *int `json:"skippedDrafts,omitempty"`
	size          int
}

// Leave room even for paths that expand sixfold during JSON escaping.
func (v *extensionResults[T]) add(item T, size int) bool {
	if len(v.Items) >= maxExtensionChoices || v.size+size > 512<<10 {
		v.Truncated = true
		return false
	}
	v.size += size
	v.Items = append(v.Items, item)
	return true
}

type extensionHit struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Excerpt string `json:"excerpt"`
}

type extensionTab struct {
	Path   string `json:"path"`
	Active bool   `json:"active"`
	Dirty  bool   `json:"dirty"`
	Pinned bool   `json:"pinned"`
	Loaded bool   `json:"loaded"`
}

type extensionChange struct {
	Path      string `json:"path"`
	Staged    bool   `json:"staged"`
	Unstaged  bool   `json:"unstaged"`
	Untracked bool   `json:"untracked"`
}

func extensionPath(name string) bool {
	return filepath.IsLocal(name) && utf8.ValidString(name) && !strings.ContainsAny(name, "\r\n\x00")
}

func (a *app) extensionTabs() extensionResults[extensionTab] {
	list := extensionResults[extensionTab]{Items: []extensionTab{}}
	for i, t := range a.Tabs {
		if t.Untitled || t.diff != nil || !extensionPath(t.Name) {
			continue
		}
		if !list.add(extensionTab{filepath.ToSlash(t.Name), a.Active == i, t.dirty(), t.Pinned, t.doc != nil}, len(t.Name)) {
			break
		}
	}
	return list
}

// Every dirty path suppresses its disk copy. Record skipped paths separately
// because a loaded, empty document also has a nil root.
func (a *app) extensionDraftsFor(folder, name string) (map[string]*tree, map[string]bool) {
	drafts := make(map[string]*tree)
	skipped := make(map[string]bool)
	for _, t := range a.Tabs {
		if t.Untitled || t.diff != nil || !t.dirty() || !extensionPath(t.Name) {
			continue
		}
		if name != "" && name != t.Name || folder != "" && !withinEntry(t.Name, folder) {
			continue
		}
		drafts[t.Name] = nil
		if t.doc == nil || t.doc.binary() {
			skipped[t.Name] = true
		} else {
			drafts[t.Name] = t.doc.root
		}
	}
	return drafts, skipped
}

type extensionScanOptions struct {
	Run                                  uint64
	Query, Folder, Path                  string
	Regex, IgnoreCase, WholeWord, Staged bool
}

func (c *extensionClient) scanFor(a *app, m extbridge.Message, op extensionScanOptions) {
	run, query := op.Run, op.Query
	r := c.runOf(a, m, run)
	if r == nil {
		return
	}
	if r.view != nil && r.view != a.extensions.view {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The view was closed"))
		return
	}
	if m.Method == "project.diagnostics" {
		list := a.extensionDiagnostics()
		c.background(m.ID, func() (any, error) { return list, nil })
		return
	}
	if m.Method == "documents.listTabs" {
		tabs := a.extensionTabs()
		c.background(m.ID, func() (any, error) { return tabs, nil })
		return
	}
	if c.query != nil {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Another extension scan is running"))
		return
	}
	if len(query) > 4096 || strings.ContainsAny(query, "\r\n\x00") || (query == "" && strings.HasPrefix(m.Method, "project.search")) {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Use a single line of up to 4096 bytes"))
		return
	}
	method := strings.TrimSuffix(m.Method, "Options")
	name := filepath.FromSlash(op.Path)
	folder := filepath.FromSlash(op.Folder)
	if folder == "." {
		folder = ""
	}
	if name != "" && (!extensionPath(name) || filepath.Clean(name) != name || name == ".") || folder != "" && (!extensionPath(folder) || filepath.Clean(folder) != folder) || method == "git.diffDrafts" && op.Staged {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Use a project path and request drafts only for unstaged changes"))
		return
	}
	opts := matchOptions{Regexp: op.Regex, IgnoreCase: op.IgnoreCase, WholeWord: op.WholeWord, Folder: folder}
	var drafts map[string]*tree
	var skipped map[string]bool
	if method == "project.searchDrafts" || method == "git.diffDrafts" {
		drafts, skipped = a.extensionDraftsFor(folder, name)
	}
	var outline outlineRequest
	if method == "documents.symbols" {
		if c.running(a, m, run) == nil {
			return
		}
		d := a.doc()
		if d == nil || d.binary() || d.readOnly || a.gitPreviewOpen() {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Open a text document first"))
			return
		}
		outline.kind, _ = d.languageFor(a.activeName())
		outline.root = d.root
		if cache := d.symbols; cache != nil && cache.version == d.version && cache.kind == outline.kind {
			outline.list = cache.list
			outline.cached = true
		}
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	q := &extensionQuery{m.ID, run, r.view, cancel}
	c.query = q
	root := a.root
	var jobs []folderQuery
	if strings.HasPrefix(method, "project.") && (a.workspace != nil || a.remote != nil) {
		jobs = []folderQuery{}
		if a.workspace != nil {
			jobs = append(jobs, a.folderQueries(drafts, nil, opts, method == "project.findFiles", true)...)
		} else if a.remote.server != nil {
			jobs = append(jobs, folderQuery{root: root, remote: a.remote, drafts: drafts, options: opts})
		}
	}
	go func() {
		var v any
		var err error
		switch method {
		case "documents.symbols":
			v, err = outline.run(ctx)
		case "git.diff", "git.diffDrafts":
			v, err = extensionPatch(ctx, root, name, op.Staged, drafts, skipped)
		default:
			v, err = extensionFolderSearch(ctx, jobs, root, method, query, drafts, len(skipped), opts)
		}
		// Encode off-thread. Release the slot before replying, so even an
		// immediate follow-up request sees the worker as idle.
		reply := extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Error: extbridge.AsError(err)}
		if err == nil && ctx.Err() == nil {
			reply.Data = extbridge.Data(v)
		}
		c.post(func(*app) {
			defer cancel()
			if c.query == q {
				c.query = nil
			}
			if ctx.Err() != nil {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The extension scan was cancelled or timed out"))
			} else if !c.send(reply) {
				c.stop()
			}
		})
	}()
}

func extensionSearch(ctx context.Context, root, method, query string, drafts map[string]*tree, skipped int, opts ...matchOptions) (any, error) {
	return extensionFolderSearch(ctx, nil, root, method, query, drafts, skipped, opts...)
}
func extensionFolderSearch(ctx context.Context, jobs []folderQuery, root, method, query string, drafts map[string]*tree, skipped int, opts ...matchOptions) (any, error) {
	if method == "git.changes" {
		return extensionGitChanges(ctx, root)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	files := extensionResults[string]{Items: []string{}}
	hits := extensionResults[extensionHit]{Items: []extensionHit{}, SkippedDrafts: &skipped}
	paths := method == "project.findFiles"
	out := make(chan result, 32)
	if jobs != nil {
		go searchWorkspace(ctx, jobs, query, paths, false, out)
	} else if paths {
		go quickSearch(ctx, root, query, out, nil)
	} else {
		if len(opts) > 0 && opts[0].Folder != "" {
			dir, err := os.OpenRoot(root)
			if err != nil {
				return nil, err
			}
			info, err := dir.Stat(opts[0].Folder)
			dir.Close()
			if err != nil || !info.IsDir() {
				return nil, extbridge.Errorf(extbridge.InvalidArgument, "Choose a folder inside this project")
			}
		}
		go searchProject(ctx, root, query, drafts, out, nil, opts...)
	}
	var problem string
	for row := range out {
		if ctx.Err() != nil {
			continue // wait for the worker and its child process to exit
		}
		if row.problem != "" {
			problem = row.problem
			stop()
			continue
		}
		if !extensionPath(row.path) {
			continue
		}
		name := filepath.ToSlash(row.path)
		if paths {
			if !files.add(name, len(name)) {
				stop()
			}
		} else if !hits.add(extensionHit{name, row.line - 1, row.preview}, len(name)+len(row.preview)) {
			stop()
		}
	}
	if problem != "" {
		return nil, extbridge.Errorf(extbridge.Failed, problem)
	}
	if paths {
		return files, nil
	}
	return hits, nil
}

// Limit the input too. The UI status includes ignored paths and, for nested
// projects, the index of the entire repository. Neither belongs in this reply.
func extensionGitChanges(ctx context.Context, root string) (any, error) {
	prefix, err := gitCommand(ctx, root, "rev-parse", "--show-prefix").Output()
	if err != nil {
		return nil, extbridge.Errorf(extbridge.NotFound, "This project has no Git repository")
	}
	cmd := gitCommand(ctx, root, "status", "--porcelain=v2", "-z", "--renames", "--untracked-files=all", "--", ".")
	cancelGitChildren(cmd)
	var output programOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	data := string(output.text)
	if output.extra {
		data = data[:strings.LastIndexByte(data, 0)+1]
	}
	g := parseGitStatus(data, strings.TrimSuffix(string(prefix), "\n"))
	changes := extensionResults[extensionChange]{Items: []extensionChange{}, Truncated: output.extra}
	for _, name := range sortedPaths(g.paths) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		mark := g.paths[name]
		if mark.kind == gitIgnored || !extensionPath(name) {
			continue
		}
		_, staged := g.staged[g.prefix+name]
		if !changes.add(extensionChange{filepath.ToSlash(name), staged || mark.staged, mark.unstaged, mark.kind == gitUntracked}, len(name)) {
			break
		}
	}
	return changes, nil
}
