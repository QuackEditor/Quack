package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Higher priority changes win the single dot on a folder.
type gitKind uint8

const (
	gitClean gitKind = iota
	gitIgnored
	gitUntracked
	gitAdded
	gitCopied
	gitRenamed
	gitModified
	gitDeleted
	gitConflict
)

// Both endpoints of the staged diff are immutable Git objects. Keep the
// source path too so unstaging a rename can restore both entries together.
type stagedFile struct {
	kind                               gitKind
	from, before, after, oldMode, mode string
}

type gitMark struct {
	work             gitKind
	index, indexMode string
	kind             gitKind
	staged, unstaged bool
	original         string // HEAD blob before a rename or copy
}

func (m gitMark) label() string {
	if m.staged && m.unstaged {
		return "Partly staged"
	}
	name := [...]string{"Clean", "Ignored", "Untracked", "Added", "Copied", "Renamed", "Modified", "Deleted", "Conflict"}[m.kind]
	if m.staged {
		return name + " · staged"
	}
	return name
}

func (k gitKind) badge() string {
	return [...]string{"", "", "U", "A", "C", "R", "M", "D", "!"}[k]
}

func (p *palette) gitColor(k gitKind) ink {
	switch k {
	case gitIgnored:
		return p.muted
	case gitUntracked, gitAdded:
		return p.gitNew
	case gitRenamed, gitCopied:
		return p.teal
	case gitModified:
		return p.gitChanged
	case gitDeleted, gitConflict:
		return p.red
	default:
		return p.dim
	}
}

type gitStatus struct {
	prefix    string                // native path from repository root, including the final separator
	staged    map[string]stagedFile // repository-relative, even in a subfolder
	conflicts bool
	workCount int
	branch    string
	head      string
	dirty     bool
	count     int
	base      gitMark // Git may collapse the entire opened subfolder.
	paths     map[string]gitMark
	folders   map[string]gitKind
	digest    [sha256.Size]byte

	untrackedDirs map[string]bool // roots of entirely untracked subtrees
}

// Names are already clean paths relative to the project root.
func gitParent(name string) string {
	if i := strings.LastIndexByte(name, filepath.Separator); i > 0 {
		return name[:i]
	}
	return ""
}

func (g *gitStatus) mark(name string) gitMark {
	if g.branch == "" {
		return gitMark{}
	}
	if m, ok := g.paths[name]; ok {
		return m
	}
	// Git can report a whole untracked or ignored directory as one entry.
	// Only inherit those entries, never the aggregate for a changed sibling.
	for dir := gitParent(name); dir != ""; dir = gitParent(dir) {
		if m := g.paths[dir]; m.kind == gitIgnored || m.kind == gitUntracked {
			return m
		}
	}
	return g.base
}

func (g *gitStatus) add(name string, m gitMark) {
	name = filepath.FromSlash(strings.TrimSuffix(name, "/"))
	if name == "" || name == "." {
		g.base = m
		g.dirty = g.dirty || m.kind == gitUntracked
		return
	}
	// A staged deletion may also have an untracked or ignored replacement.
	// Keep the change visible and count that path only once.
	if g.paths[name].kind > gitIgnored {
		if m.kind == gitIgnored {
			return
		}
	} else if m.kind > gitIgnored {
		g.count++
	}
	g.paths[name] = m
	if m.kind == gitIgnored {
		return
	}
	g.dirty = true
	for dir := gitParent(name); dir != ""; dir = gitParent(dir) {
		if g.folders[dir] >= m.kind {
			break
		}
		g.folders[dir] = m.kind
	}
}

func trackedKind(x, y byte) gitKind {
	switch {
	case x == 'D' || y == 'D':
		return gitDeleted
	case x == 'R' || y == 'R':
		return gitRenamed
	case x == 'C' || y == 'C':
		return gitCopied
	case x == 'A' || y == 'A':
		return gitAdded
	}
	return gitModified
}

// Porcelain v2 -z uses raw repository-relative names. A rename or copy
// consumes a second NUL-delimited path. Names can contain spaces and LF.
func parseGitStatus(data, prefix string) gitStatus {
	g := gitStatus{prefix: filepath.FromSlash(prefix), staged: make(map[string]stagedFile), paths: make(map[string]gitMark), folders: make(map[string]gitKind)}
	for data != "" {
		var record string
		record, data, _ = strings.Cut(data, "\x00")
		if len(record) < 2 {
			continue
		}
		var name string
		var m gitMark
		switch record[0] {
		case '#':
			if head, ok := strings.CutPrefix(record, "# branch.head "); ok {
				g.branch = head
			} else if id, ok := strings.CutPrefix(record, "# branch.oid "); ok {
				g.head = id
			}
			continue
		case '?', '!':
			name = record[2:]
			m.kind, m.work, m.unstaged = gitUntracked, gitUntracked, true
			if record[0] == '!' {
				m = gitMark{kind: gitIgnored}
			}
		case '1', '2', 'u':
			fields := 9
			if record[0] == '2' {
				fields = 10
			}
			if record[0] == 'u' {
				fields = 11
			}
			var parts [11]string
			if !splitGitFields(record, parts[:fields]) || len(parts[1]) != 2 {
				continue
			}
			name = parts[fields-1]
			if record[0] == 'u' {
				m.kind, m.work, m.unstaged = gitConflict, gitConflict, true
				g.conflicts = true
			} else {
				x, y := parts[1][0], parts[1][1]
				m = gitMark{kind: trackedKind(x, y), staged: x != '.', unstaged: y != '.'}
				m.index, m.indexMode = parts[7], parts[4]
				if m.unstaged {
					m.work = trackedKind('.', y)
				}
				if m.staged {
					g.staged[filepath.FromSlash(name)] = stagedFile{kind: trackedKind(x, '.'), before: parts[6], after: parts[7], oldMode: parts[3], mode: parts[4]}
				}
			}
			if record[0] == '2' {
				m.original = parts[6]
				var old string
				old, data, _ = strings.Cut(data, "\x00")
				if m.staged {
					key := filepath.FromSlash(name)
					f := g.staged[key]
					f.from = filepath.FromSlash(old)
					g.staged[key] = f
				}
				// A rename contributes one row at its destination. Only
				// show the old path if it left the open project.
				if m.kind == gitRenamed && !strings.HasPrefix(name, prefix) && strings.HasPrefix(old, prefix) {
					m.kind = gitDeleted
					g.add(old[len(prefix):], m)
				}
			}
		default:
			continue
		}
		if strings.HasPrefix(name, prefix) {
			g.add(name[len(prefix):], m)
		}
	}
	for _, m := range g.paths {
		if m.work > gitIgnored {
			g.workCount++
		}
	}
	if g.branch == "(detached)" {
		g.branch = "HEAD " + g.head[:min(7, len(g.head))]
	}
	return g
}

var errGitProgram = errors.New("Git rejected unsafe repository settings · review local Git configuration")

// Parse the same local and worktree configuration as Git, without
// following repository includes. Reject command settings even on reads.
// Silently stripping required filters could corrupt a checkout.
func gitHooks(ctx context.Context, root string) (string, error) {
	probe := backgroundCommand(ctx, "git", "--no-pager", "-c", "safe.bareRepository=explicit", "config", "--no-includes", "--show-scope", "--null", "--list")
	probe.Dir = root
	probe.WaitDelay = time.Second
	data, err := probe.Output()
	if err != nil {
		return "", err
	}
	hooks := os.DevNull
	for len(data) > 0 {
		scope, rest, ok := bytes.Cut(data, []byte{0})
		entry, tail, found := bytes.Cut(rest, []byte{0})
		if !ok || !found {
			return "", errors.New("invalid Git configuration response")
		}
		data = tail
		name, value, _ := bytes.Cut(entry, []byte{'\n'})
		key := strings.ToLower(string(name))
		switch string(scope) {
		case "system", "global", "command":
			// Only explicit absolute user hook directories can replace
			// the default. Never run a repository's .git/hooks.
			if key == "core.hookspath" {
				hooks = os.DevNull
				if filepath.IsAbs(string(value)) {
					hooks = string(value)
				}
			}
		case "local", "worktree":
			if gitProgramSetting(key) {
				return "", errGitProgram
			}
		default:
			return "", errors.New("unknown Git configuration scope")
		}
	}
	return hooks, nil
}

func gitProgramSetting(key string) bool {
	section, _, _ := strings.Cut(key, ".")
	option := key[strings.LastIndexByte(key, '.')+1:]
	switch section {
	case "filter", "gpg", "credential", "difftool", "mergetool", "include", "includeif", "protocol", "interactive":
		return true
	case "http":
		// Match both [http] and URL-specific [http "..."] settings.
		if strings.HasPrefix(option, "ssl") || strings.HasPrefix(option, "proxy") {
			return true
		}
		switch option {
		case "pinnedpubkey", "extraheader", "cookiefile", "savecookies", "followredirects":
			return true
		}
	case "remote":
		switch option {
		case "uploadpack", "receivepack", "vcs", "proxy", "proxyauthmethod", "proxycommand":
			return true
		}
	case "merge", "diff":
		switch option {
		case "driver", "command", "textconv", "external", "tool", "guitool":
			return true
		}
	}
	switch key {
	case "core.hookspath", "core.sshcommand", "core.gitproxy", "core.askpass", "core.editor", "core.pager", "core.alternaterefscommand", "sequence.editor", "commit.gpgsign", "tag.gpgsign", "tag.forcesignannotated", "uploadpack.packobjectshook", "tar.tar.gz.command", "ssh.variant":
		return true
	}
	return false
}

func gitCommand(ctx context.Context, root string, args ...string) *exec.Cmd {
	hooks, err := gitHooks(ctx, root)
	options := []string{"--no-optional-locks", "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + hooks,
		"-c", "submodule.recurse=false", "-c", "diff.ignoreSubmodules=dirty", "-c", "protocol.ext.allow=never"}
	cmd := backgroundCommand(ctx, "git", append(options, args...)...)
	cmd.Dir = root
	if cmd.Err == nil {
		cmd.Err = err
	}
	cmd.WaitDelay = time.Second
	if ctx.Value(gitJobKey{}) != nil {
		stopGitJob(cmd)
	}
	return cmd
}

// Stop Git as soon as the reply budget is spent, even with a huge diff.
func readGitOutput(cmd *exec.Cmd, limit int) ([]byte, bool, error) {
	cancelGitChildren(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err = cmd.Start(); err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	extra := len(data) > limit
	if extra || err != nil {
		_ = cmd.Cancel()
	}
	done := cmd.Wait()
	if err != nil {
		return nil, false, err
	}
	if extra {
		return data[:limit], true, nil
	}
	return data, false, done
}

func previewBlob(ctx context.Context, root, oid string) ([]byte, error) {
	data, extra, err := readGitOutput(gitCommand(ctx, root, "cat-file", "blob", oid), maxDiffBytes)
	if extra {
		return nil, errPreviewLarge
	}
	return data, err
}

// Status lists individual untracked files for Git Changes. Its folder dots
// alone can't distinguish a new directory from a tracked one with a new file.
func readUntrackedDirs(ctx context.Context, root string) map[string]bool {
	data, err := gitCommand(ctx, root, "ls-files", "-z", "--others", "--directory", "--exclude-standard", "--", ".").Output()
	if err != nil {
		return nil
	}
	dirs := make(map[string]bool)
	for name := range bytes.SplitSeq(data, []byte{0}) {
		if dir, ok := bytes.CutSuffix(name, []byte{'/'}); ok {
			dirs[filepath.FromSlash(string(dir))] = true
		}
	}
	return dirs
}

func (g *gitStatus) untrackedDir(name string) bool {
	if g.folders[name] != gitUntracked {
		return g.mark(name).kind == gitUntracked
	}
	for dir := name; dir != ""; dir = gitParent(dir) {
		if g.untrackedDirs[dir] {
			return true
		}
	}
	return g.untrackedDirs["."] // The project itself can be untracked.
}

func readGitStatus(ctx context.Context, root string, previous gitStatus) gitStatus {
	prefix, err := gitCommand(ctx, root, "rev-parse", "--show-prefix").Output()
	if err != nil {
		return gitStatus{}
	}
	data, err := gitCommand(ctx, root, "status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind", "--renames", "--ignore-submodules=dirty", "--untracked-files=all", "--ignored=matching", "--", ".").Output()
	if err != nil {
		return gitStatus{}
	}
	// A path-limited status omits staged files elsewhere and can split
	// renames at the folder boundary. Read only the extra index data
	// needed for nested projects.
	sub := strings.TrimSuffix(string(prefix), "\n")
	var all []byte
	if sub != "" {
		all, err = gitCommand(ctx, root, "diff", "--cached", "--raw", "-z", "--no-abbrev", "--no-relative", "--find-renames", "--no-ext-diff", "--ignore-submodules=dirty").Output()
		if err != nil {
			return gitStatus{}
		}
	}
	digest := sha256.Sum256(append(data, all...))
	if previous.digest == digest {
		return previous
	}
	g := parseGitStatus(string(data), sub)
	for _, kind := range g.folders {
		if kind == gitUntracked {
			g.untrackedDirs = readUntrackedDirs(ctx, root)
			break
		}
	}
	if sub != "" {
		if !g.readStaged(string(all)) {
			return gitStatus{}
		}
		g.count = len(g.staged)
		for name, m := range g.paths {
			if _, exists := g.staged[g.prefix+name]; m.unstaged && !exists {
				g.count++
			}
		}
		g.dirty = g.count > 0
	}
	g.digest = digest
	return g
}

// The UI owns the last complete snapshot. Coalesce requests during a scan
// and discard an outdated result if a save or rename overtook it.
type gitTracker struct {
	gitStatus
	watch     *gitWatch
	rows      []entry
	requested bool
	periodic  bool
	started   time.Time
	next      time.Time
	result    chan gitStatus
	preload   *gitHistory // owned by the worker until result arrives
	cancel    context.CancelFunc
}

func (g *gitTracker) stop() {
	if g.preload != nil {
		g.preload.cancel()
	}
	if g.cancel != nil {
		g.cancel()
	}
	g.watch.close()
}

func (a *app) pollGit(now time.Time) {
	if a.workspace != nil {
		a.git.requested = false
		return
	}
	if a.remote != nil {
		return
	}
	g := &a.git
	if g.result != nil {
		select {
		case status := <-g.result:
			if g.cancel != nil {
				g.cancel()
			}
			g.cancel, g.result = nil, nil
			if h := g.preload; h != nil {
				g.preload = nil
				if g.requested || status.branch == "" || !a.prefs.GraphPanel || a.LeftSidebarHidden || a.panelHistory() != nil {
					h.cancel()
				} else {
					a.graph = h
					if r := a.returning; r != nil && r.Graph != nil {
						h.keep, h.restore, h.col = r.Graph.Selected, r.Graph.Row, r.Graph.Col
					}
				}
			}
			if !g.requested {
				if g.digest != status.digest {
					if g.head != status.head || g.branch != status.branch {
						a.syncUI.next = time.Time{}
					}
					if g.conflicts || status.conflicts || a.syncUI.snap.Operation != "" {
						a.syncUI.next = time.Time{}
					}
					g.gitStatus, g.rows = status, nil
					a.refreshReview()
					a.recheckProblems()
					a.paint = true
					if a.gitView != nil && status.branch == "" {
						a.closeGitView()
					}
					if g.periodic || a.gitView != nil {
						// Pick up paths created or removed outside the editor.
						a.rebuild()
					}
				} else if r := a.review; !g.periodic && r != nil && r.page != nil && !r.item.staged {
					// Refresh and refocus can bring new contents for the same modified paths.
					a.refreshReview()
				}
				a.checkAmend()
				if h := a.history; h != nil {
					moved := h.moved(status)
					if !h.refresh && !moved {
						// Already up to date.
					} else if h.file != "" && !moved {
						h.refresh = false
					} else if h.inspect != nil && a.commits() != h {
						h.refresh = true // endInspection asks again
					} else {
						a.refreshHistory(h)
					}
				}
				if g := a.graph; g != nil && g.moved(status) {
					g.refresh = true
				}
				g.next = time.Time{}
				if status.branch != "" {
					// Limit background work on large or slow checkouts.
					g.next = now.Add(max(5*time.Second, 10*now.Sub(g.started)))
				}
			}
		default:
			return
		}
	}
	if !g.requested && (!a.focused || a.settings != nil || g.next.IsZero() || now.Before(g.next)) {
		return
	}
	if !g.requested && g.watch.quiet(now) {
		g.next = now.Add(5 * time.Second)
		return
	}
	g.started, g.periodic, g.requested = now, !g.requested, false
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	result := make(chan gitStatus, 1)
	g.cancel, g.result = cancel, result
	root, previous := a.root, g.gitStatus
	if g.periodic && g.watch == nil {
		g.watch = newGitWatch()
	}
	watch := g.watch
	periodic := g.periodic
	go func() {
		if periodic && watch != nil {
			watch.arm(ctx, root, previous.prefix)
		}
		result <- readGitStatus(ctx, root, previous)
	}()
}
