package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A selection refers to rows on the two sides of one specific comparison.
// Never infer a deletion from the next line in the working file.
type gitSelection struct{ added, removed map[int]bool }

func newGitSelection() *gitSelection {
	return &gitSelection{make(map[int]bool), make(map[int]bool)}
}

func gitBlock(h *gitHunk) *gitSelection {
	s := newGitSelection()
	for i := 0; i < h.added; i++ {
		s.added[h.line+i] = true
	}
	for i := 0; i < h.removed; i++ {
		s.removed[h.old+i] = true
	}
	return s
}

type gitDelta struct {
	before, after []string
	hunks         []gitHunk
}

func gitLines(b []byte) ([]string, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("Binary change · use the file action")
	}
	if bytes.Count(b, []byte{'\n'}) > maxDiffHunks {
		return nil, errPreviewLarge
	}
	lines := strings.SplitAfter(string(b), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

func blobLines(ctx context.Context, root, oid string) ([]string, error) {
	if strings.Trim(oid, "0") == "" {
		return nil, nil
	}
	var buf bytes.Buffer
	cmd := gitCommand(ctx, root, "cat-file", "blob", oid)
	cmd.Stdout = limitedBuffer{&buf}
	if err := cmd.Run(); err != nil {
		if errors.Is(err, errPreviewLarge) || buf.Len() >= maxDiffBytes {
			return nil, errPreviewLarge
		}
		return nil, err
	}
	return gitLines(buf.Bytes())
}

func stagedVersions(ctx context.Context, root string, f stagedFile) (gitDelta, error) {
	var d gitDelta
	var err error
	if f.oldMode == "160000" || f.mode == "160000" {
		return d, errors.New("Submodule change · use the file action")
	}
	d.before, err = blobLines(ctx, root, f.before)
	if err != nil {
		return d, err
	}
	d.after, err = blobLines(ctx, root, f.after)
	return d, err
}

func stagedDelta(ctx context.Context, root string, f stagedFile) (gitDelta, error) {
	d, err := stagedVersions(ctx, root, f)
	if err != nil {
		return d, err
	}
	if len(d.before) == 0 || len(d.after) == 0 {
		if len(d.before)+len(d.after) > 0 {
			d.hunks = []gitHunk{{removed: len(d.before), added: len(d.after)}}
		}
	} else if f.before != f.after {
		cmd := gitCommand(ctx, root, "diff", "--exit-code", "--no-color", "--no-ext-diff", "--no-textconv", "--unified=0", "--inter-hunk-context=0", f.before, f.after)
		d.hunks = diffKey{}.patch(cmd).hunks
		if len(d.hunks) == 0 {
			return d, errors.New("No text diff available")
		}
	}
	return d, nil
}

// Replace the entire range Git grouped under one @@ heading. Context
// matches on both sides. Use the original blobs to retain exact bytes even
// for lines that were shortened for display.
func (d gitDelta) replaceChunk(h gitHunk, reverse bool) (string, error) {
	base, source := d.before, d.after
	start, end := h.old, h.old+h.removed
	from, to := h.line, h.line+h.added
	if reverse {
		base, source = source, base
		start, end, from, to = from, to, start, end
	}
	if start < 0 || end < start || end > len(base) || from < 0 || to < from || to > len(source) {
		return "", errChangeMoved
	}
	return strings.Join(base[:start], "") + strings.Join(source[from:to], "") + strings.Join(base[end:], ""), nil
}

// Rebuild just the index version. Context always comes from the original
// blob, including its exact line endings and any unterminated final line.
func (d gitDelta) selected(sel *gitSelection, reverse bool) (string, error) {
	var out strings.Builder
	// The BOM belongs to the file, not to its first line. Follow the side
	// that provides the new first line, and never leave a BOM further down.
	before, old := cutBOM(d.before)
	after, bom := cutBOM(d.after)
	if len(after) == 0 || !d.newStart(sel, reverse) {
		bom = old
	}
	empty := true
	emit := func(line string) {
		empty = false
		// If the former final line is retained ahead of an added line,
		// keep the two lines separate even in an unterminated file.
		if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	changed := false
	at := 0
	for _, h := range d.hunks {
		if h.old < at || h.old+h.removed > len(d.before) || h.line+h.added > len(d.after) {
			return "", errChangeMoved
		}
		for _, s := range before[at:h.old] {
			emit(s)
		}
		// Keep the relative positions of retained rows even if the two
		// sides have different lengths. Only explicitly picked rows change.
		for i := 0; i < max(h.added, h.removed); i++ {
			if i < h.removed {
				picked := sel.removed[h.old+i]
				changed = changed || picked
				if picked == reverse {
					emit(before[h.old+i])
				}
			}
			if i < h.added {
				picked := sel.added[h.line+i]
				changed = changed || picked
				if picked != reverse {
					emit(after[h.line+i])
				}
			}
		}
		at = h.old + h.removed
	}
	if !changed {
		return "", errors.New("Select changed lines first")
	}
	for _, s := range before[at:] {
		emit(s)
	}
	if empty {
		return "", nil
	}
	return bom + out.String(), nil
}

func cutBOM(lines []string) ([]string, string) {
	if len(lines) == 0 || !strings.HasPrefix(lines[0], utf8BOM) {
		return lines, ""
	}
	lines = slices.Clone(lines)
	lines[0] = lines[0][len(utf8BOM):]
	return lines, utf8BOM
}

// Report whether the result starts like the after side.
func (d gitDelta) newStart(sel *gitSelection, reverse bool) bool {
	if len(d.hunks) == 0 {
		return false
	}
	h := d.hunks[0]
	if h.removed > 0 && h.old == 0 && sel.removed[0] == reverse {
		return false // the old first line stays on top
	}
	if h.added > 0 && h.line == 0 {
		return sel.added[0] != reverse
	}
	return h.removed > 0 && h.old == 0
}

type stageRequest struct {
	status    gitStatus
	item      entry
	selection *gitSelection // picked lines in a file comparison
	chunk     *gitHunk      // complete @@ range from the overview, including context
	workID    string        // Git's full working blob ID from the patch
	expected  []gitHunk     // source ranges used by the split selection
	tab       *tab
	snapshot  *tree
	disk      os.FileInfo
}

func gitRun(ctx context.Context, root, stdin string, args ...string) (string, error) {
	return runGit(gitCommand(ctx, root, args...), stdin)
}

func runGit(cmd *exec.Cmd, stdin string) (string, error) {
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	// Git succeeded, but a process started by a hook still holds its output.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil {
		msg := string(out)
		if e, ok := err.(*exec.ExitError); ok && len(e.Stderr) > 0 {
			msg = string(e.Stderr)
		}
		if msg = strings.Join(strings.Fields(msg), " "); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Return the ID git add would give the working file. Automatic conversion
// keeps CRLF if the index already has it, but hash-object ignores the index.
// Diff takes it into account, and prints no ID if the content is unchanged.
func cleanID(ctx context.Context, root, name, index, text string) (string, error) {
	name = filepath.ToSlash(name)
	if strings.Trim(index, "0") == "" {
		return gitRun(ctx, root, text, "hash-object", "--path="+name, "--stdin")
	}
	out, err := gitRun(ctx, root, "", "--literal-pathspecs", "diff", "--full-index", "--no-ext-diff", "--no-textconv", "--no-color", "--unified=0", "--", name)
	if err != nil {
		return "", err
	}
	header, _, _ := strings.Cut(out, "\n@@")
	_, ids, _ := strings.Cut(header, "\nindex ")
	_, after, _ := strings.Cut(ids, "..")
	if f := strings.Fields(after); len(f) > 0 {
		return f[0], nil
	}
	return index, nil
}

// Work in the same representation as Git's index. Validate CRLF conversion
// with Git itself. A custom filter that rewrites arbitrary lines cannot be
// mapped safely back to an editor selection.
func cleanLines(ctx context.Context, root, name, index, expected string, b []byte) ([]string, error) {
	text := string(b)
	oid, err := cleanID(ctx, root, name, index, text)
	if err != nil {
		return nil, err
	}
	if expected != "" && oid != expected {
		return nil, errChangeMoved
	}
	for _, candidate := range []string{text, strings.ReplaceAll(text, "\r\n", "\n")} {
		got, err := gitRun(ctx, root, candidate, "hash-object", "--stdin")
		if err != nil {
			return nil, err
		}
		if got == oid {
			return gitLines([]byte(candidate))
		}
	}
	return nil, errors.New("Git filter rewrites this file · stage the whole file")
}

func (r stageRequest) workDelta(ctx context.Context, root string) (gitDelta, string, error) {
	var d gitDelta
	name := r.item.name
	path := filepath.Join(root, name)
	m := r.status.paths[name]
	mode := m.indexMode
	var err error
	d.before, err = blobLines(ctx, root, m.index)
	if err != nil {
		return d, "", err
	}
	if m.work != gitDeleted {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || !sameFile(r.disk, info) {
			return d, "", errChangeMoved
		}
		file, err := os.Open(path)
		if err != nil {
			return d, "", err
		}
		b, err := readBounded(file)
		file.Close()
		if err != nil {
			return d, "", err
		}
		d.after, err = cleanLines(ctx, root, name, m.index, r.workID, b)
		if err != nil {
			return d, "", err
		}
		if mode == "" || mode == "000000" {
			mode = "100644"
			if info.Mode()&0111 != 0 {
				mode = "100755"
			}
		}
	}
	if r.chunk != nil {
		return d, mode, nil
	}
	if len(d.before) == 0 || len(d.after) == 0 {
		d.hunks = []gitHunk{{removed: len(d.before), added: len(d.after)}}
	} else {
		d.hunks = diffKey{name: name, index: true}.compare(ctx, root).hunks
	}
	return d, mode, nil
}

func gitRoot(root, prefix string) string {
	for p := strings.TrimSuffix(prefix, string(filepath.Separator)); p != ""; p = gitParent(p) {
		root = filepath.Dir(root)
	}
	return root
}

func (r stageRequest) run(ctx context.Context, root string) error {
	g := r.status
	name := r.item.name
	unstage := r.item.staged
	f := g.staged[name]
	repo := gitRoot(root, g.prefix)
	if r.workID != "" {
		// Pin the file across both checks. cleanLines also verifies its contents
		// against the patch that was on screen when the button was pressed.
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() {
			return errChangeMoved
		}
		r.disk = info
	}
	check := func() error {
		now := readGitStatus(ctx, root, gitStatus{})
		if now.branch == "" || now.head != g.head || now.prefix != g.prefix || now.branch != g.branch || !maps.Equal(now.staged, g.staged) {
			return errChangeMoved
		}
		if !unstage {
			file := now.paths[name]
			// A first save of a previously clean file creates its status
			// row. The unchanged HEAD and staged set above pin its base.
			if g.paths[name].kind == gitClean && file.work == gitModified && !file.staged {
				r.status.paths = now.paths
			} else if file.index != g.paths[name].index || file.kind == gitIgnored || file.kind == gitConflict {
				return errChangeMoved
			}
			if r.disk != nil {
				info, err := os.Stat(filepath.Join(root, name))
				if err != nil || !sameFile(r.disk, info) {
					return errChangeMoved
				}
			}
			if (file.work == gitDeleted) != (g.paths[name].work == gitDeleted) {
				return errChangeMoved
			}
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if r.selection == nil && r.chunk == nil {
		if unstage {
			args := []string{"--literal-pathspecs", "reset", "-q", "--", name}
			if f.kind == gitRenamed {
				args = append(args, f.from)
			}
			_, err := gitRun(ctx, repo, "", args...)
			return err
		}
		// Never turn a stale file row into a recursive add of a directory.
		if info, err := os.Lstat(filepath.Join(root, name)); err == nil && info.IsDir() {
			return errChangeMoved
		}
		_, err := gitRun(ctx, root, "", "--literal-pathspecs", "add", "--", name)
		return err
	}
	var d gitDelta
	var mode string
	var err error
	if unstage {
		if r.chunk != nil {
			d, err = stagedVersions(ctx, repo, f)
		} else {
			d, err = stagedDelta(ctx, repo, f)
		}
		mode = f.mode
		if mode == "000000" {
			mode = f.oldMode
		}
	} else {
		d, mode, err = r.workDelta(ctx, root)
	}
	if err != nil {
		return err
	}
	if mode != "100644" && mode != "100755" {
		return errors.New("Use the whole file action for this file type")
	}
	if r.expected != nil && !slices.EqualFunc(r.expected, d.hunks, func(a, b gitHunk) bool {
		a.offset, b.offset = 0, 0
		return a == b
	}) {
		return errChangeMoved
	}
	var data string
	if r.chunk != nil {
		data, err = d.replaceChunk(*r.chunk, unstage)
	} else {
		data, err = d.selected(r.selection, unstage)
	}
	if err != nil {
		return err
	}
	indexName := name
	if !unstage {
		indexName = g.prefix + name
	}
	remove := len(data) == 0 && (unstage && f.kind == gitAdded || !unstage && g.paths[r.item.name].work == gitDeleted)
	args := []string{"--literal-pathspecs", "update-index"}
	if remove {
		args = append(args, "--force-remove", "--", indexName)
	} else {
		hash, err := gitRun(ctx, repo, data, "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		args = append(args, "--add", "--cacheinfo", mode, hash, filepath.ToSlash(indexName))
	}
	if err = check(); err != nil {
		return err
	}
	_, err = gitRun(ctx, repo, "", args...)
	return err
}

type gitResult struct {
	message string
	err     error
	commit  bool
}

// Marks commands that can change the repository, so that cancelling them
// lets Git clean up.
type gitJobKey struct{}

// Hooks and filters can take any amount of time. Offer Cancel instead of a
// time limit, but not so early that a double-click on Commit hits it.
const gitCancelDelay = 2 * time.Second

func (a *app) canCancelGit() bool {
	return a.gitJob != nil && a.gitCancel != nil && a.gitCancelAt.IsZero()
}

func (a *app) cancelGit() {
	if a.canCancelGit() {
		a.gitCancel()
		a.gitCancel = nil
		a.paint = true
	}
}

func (a *app) runGitJob(message string, commit bool, work func(context.Context, string) error) {
	done := make(chan gitResult, 1)
	a.gitJob = done
	a.paint = true
	checkout := a.checkout != nil
	if checkout {
		a.checkoutLabelAt = gitProgressDeadline()
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), gitJobKey{}, true))
	a.gitCancel, a.gitCancelAt = cancel, time.Now().Add(gitCancelDelay)
	go func(root string) {
		defer cancel()
		s, err := syncRead(ctx, root, syncSnapshot{})
		if err == nil {
			project := ""
			if checkout {
				project = root
			}
			err = withRepo(ctx, s, project, func() error {
				if checkout {
					if rec, e := loadSyncRecord(s.Root); e != nil {
						return e
					} else if rec != nil || s.Operation != "" {
						return errors.New("Finish pending Git work before checkout")
					}
				}
				return work(ctx, root)
			})
		}
		if errors.Is(err, errHooksCancelled) {
			message, err = "Committed · remaining hooks cancelled", nil
		} else if err != nil && ctx.Err() != nil {
			err = errors.New("Git operation cancelled")
			if checkout {
				err = errors.New("Checkout cancelled · some files may already be switched")
			}
		}
		done <- gitResult{message, err, commit}
	}(a.root)
}

func (a *app) pollGitJob() {
	select {
	case result := <-a.gitJob:
		a.gitJob, a.gitCancel, a.gitCancelAt = nil, nil, time.Time{}
		a.git.requested = true
		if a.checkout != nil {
			a.finishCheckout(result.err)
			if a.checkout != nil {
				return
			}
		}
		if errors.Is(result.err, errAmendPushed) {
			a.ifPublished(true, "Amend it anyway", func() {
				if a.amending() {
					a.amend.Pushed = true
					a.submitCommit()
				}
			})
			return
		}
		if result.err != nil {
			a.notify(iconWarning, result.err.Error())
			return
		}
		if result.commit && a.commit.text == a.commit.submitted {
			a.setMessage(a.amend.Draft)
			a.amend = amendState{}
			if a.focus == "commit" {
				a.focus = "tree"
			}
		}
		a.notify(iconCheck, result.message)
	default:
		if !a.gitCancelAt.IsZero() && !time.Now().Before(a.gitCancelAt) {
			a.gitCancelAt = time.Time{}
			a.paint = true
		}
	}
}

func (a *app) startStage(r *stageRequest) {
	if a.syncUI.busy != nil && a.syncUI.label != "" {
		a.message("Wait for Git sync to finish")
		return
	}
	if a.gitJob != nil || a.saving != nil || a.moving != nil || a.pendingStage != nil {
		a.message("Wait for the current operation to finish")
		return
	}
	// Overview hunks refer to saved content. Leave any unsaved draft alone.
	if !r.item.staged && r.chunk == nil {
		for _, t := range a.Tabs {
			if t.Untitled || t.Name != r.item.name {
				continue
			}
			if t.dirty() {
				if err := a.loadTab(t); err != nil {
					a.message(err.Error())
					return
				}
				r.tab, r.snapshot = t, t.doc.root
				a.pendingStage = r
				a.dialog, a.focus, a.closeFocus = "stage", "dialog", closeSave
				a.paint = true
				return
			}
			if t.doc != nil && !t.missing && r.status.paths[r.item.name].work != gitDeleted {
				r.disk = t.doc.disk
			}
		}
	}
	a.applyStage(r)
}

func (a *app) applyStage(r *stageRequest) {
	msg := "Staged"
	if r.item.staged {
		msg = "Unstaged"
	}
	if r.chunk != nil {
		msg += " hunk"
	} else if r.selection != nil {
		msg += " selection"
	}
	a.runGitJob(msg, false, r.run)
}

func (a *app) confirmStage(save bool) {
	r := a.pendingStage
	a.pendingStage = nil
	a.dialog, a.focus = "", "tree"
	if r == nil || !save {
		return
	}
	if r.tab.doc == nil || r.tab.doc.root != r.snapshot || r.tab.Name != r.item.name || !r.tab.dirty() {
		a.message(errChangeMoved.Error())
		return
	}
	if a.saveForGit(r.tab, nil) {
		a.saving.stage = r
	}
}

var errHooksCancelled = errors.New("hooks cancelled after commit")

func checkStaged(ctx context.Context, root string, expected gitStatus) error {
	now := readGitStatus(ctx, root, gitStatus{})
	if now.branch == "" || now.branch != expected.branch || now.head != expected.head || now.conflicts || !maps.Equal(now.staged, expected.staged) {
		return errors.New("Staging area changed · review before committing")
	}
	return nil
}

func commitStaged(ctx context.Context, root string, expected gitStatus, message string, amend bool) error {
	if err := checkStaged(ctx, root, expected); err != nil {
		return err
	}
	if len(expected.staged) == 0 && !amend || strings.TrimSpace(message) == "" {
		return errors.New("Stage changes and enter a commit message")
	}
	args := []string{"commit", "-F", "-"}
	if amend {
		args = append(args, "--amend")
	}
	_, err := gitRun(ctx, root, message, args...)
	if err != nil && ctx.Err() != nil {
		// A post-commit hook runs after the commit exists.
		if head, e := gitRun(context.Background(), root, "", "rev-parse", "--verify", "HEAD"); e == nil && head != expected.head {
			return errHooksCancelled
		}
	}
	if err != nil {
		return fmt.Errorf("Commit failed · %w", err)
	}
	return nil
}
