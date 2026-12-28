package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Locations are zero based. A deletion sits between lines, possibly
// before the very first line or beyond the last (unterminated) line.
type gitHunk struct {
	line, added  int
	old, removed int
	offset       int // first row in the packed tree of removed text
}

type gitDiff struct {
	hunks       []gitHunk
	endingMarks []gitHunk // display only, never stage or restore as text hunks
	endings     string    // no hunks, but line endings differ
	before      *tree
	baseDoc     *document
}

func (g *gitDiff) at(line int) *gitHunk {
	i := sort.Search(len(g.hunks), func(i int) bool {
		h := &g.hunks[i]
		return h.line+max(1, h.added) > line
	})
	if i < len(g.hunks) && g.hunks[i].line <= line {
		return &g.hunks[i]
	}
	return nil
}

func gitRange(s string) (int, int, bool) {
	start, count, ok := strings.Cut(s, ",")
	if !ok {
		count = "1"
	}
	n, err := strconv.Atoi(start)
	c, err2 := strconv.Atoi(count)
	if c > 0 {
		n--
	}
	return n, c, err == nil && err2 == nil && n >= 0 && c >= 0
}

// Only retain the old rows. The live document already supplies the new
// side, including syntax highlighting, selection and cursor positions.
func readHunks(r io.Reader) (gitDiff, bool) {
	var g gitDiff
	var old []byte
	rows, remaining := 0, 0
	scan := bufio.NewScanner(r)
	scan.Buffer(nil, maxDiffBytes+2)
	for scan.Scan() {
		b := scan.Bytes()
		if remaining > 0 && len(b) > 0 && b[0] == '-' {
			if len(old)+len(b) > maxDiffBytes {
				return gitDiff{}, false
			}
			text := b[1:]
			if h := g.hunks[len(g.hunks)-1]; h.old == 0 && remaining == h.removed {
				text = text[bomSize(text):]
			}
			old = append(old, text...)
			old = append(old, '\n')
			rows++
			remaining--
		} else if bytes.HasPrefix(b, []byte("@@ -")) {
			left, rest, ok := strings.Cut(string(b[4:]), " +")
			right, _, end := strings.Cut(rest, " @@")
			start, removed, oldOK := gitRange(left)
			line, added, newOK := gitRange(right)
			if !ok || !end || !oldOK || !newOK || remaining != 0 || len(g.hunks) >= maxDiffHunks {
				return gitDiff{}, false
			}
			g.hunks = append(g.hunks, gitHunk{line, added, start, removed, rows})
			remaining = removed
		}
	}
	if scan.Err() != nil || remaining != 0 {
		return gitDiff{}, false
	}
	if len(old) > 0 {
		g.before = leaf(region(inserted(old), 0, len(old)))
	}
	return g, true
}

// Bound draft comparisons and retained patches. Saved files can be much
// larger because Git reads them directly and we only keep removed rows.
const (
	maxDiffBytes = 32 << 20
	maxDiffHunks = 250000
)

type diffKey struct {
	name, base string
	snapshot   *tree
	draft, bom bool
	index      bool
	split      bool
}

func (a *app) diffKey() diffKey {
	d := a.doc()
	if a.revision != nil && a.revision.working {
		d = a.session.doc()
	}
	if d == nil || d.binary() || a.git.branch == "" || d.src != nil && d.src.ready != nil {
		return diffKey{}
	}
	name := a.activeName()
	m := a.git.mark(name)
	if m.kind == gitIgnored || m.kind == gitClean && !d.modified() {
		return diffKey{}
	}
	key := diffKey{name: name, snapshot: d.root, bom: d.hasBOM()}
	if a.gitView != nil {
		key.split = !a.prefs.GitGutter && d.root.len() <= maxDiffBytes && m.kind != gitConflict && m.indexMode != "160000" && (m.unstaged || d.dirty())
		if m.kind == gitUntracked || m.staged && m.kind == gitDeleted && m.work != gitDeleted {
			return key
		}
		key.base = m.index
		if key.base == "" {
			// A clean file has the same blob in HEAD. Naming the commit gives
			// the key a new base when the file changes outside the editor.
			key.base = a.git.head + ":./" + filepath.ToSlash(name)
		}
		key.draft = d.modified()
		if key.draft && d.root.len() > maxDiffBytes {
			return diffKey{}
		}
		key.index = true
		return key
	}
	if m.kind == gitAdded || m.kind == gitUntracked {
		return key
	}
	key.draft = d.modified()
	if key.draft && d.root.len() > maxDiffBytes {
		return diffKey{}
	}
	key.base = m.original
	if key.base == "" {
		key.base = a.git.head + ":./" + filepath.ToSlash(name)
	}
	return key
}

func (k diffKey) compare(ctx context.Context, root string) gitDiff {
	args := []string{"--literal-pathspecs", "diff", "--exit-code", "--no-ext-diff", "--no-textconv", "--no-color", "--ignore-cr-at-eol", "--unified=0", "--inter-hunk-context=0"}
	if !k.draft {
		if !k.index {
			args = append(args, k.base)
		}
		args = append(args, "--", filepath.ToSlash(k.name))
		g := k.patch(gitCommand(ctx, root, args...))
		if k.index && len(g.hunks) == 0 {
			// Git still lists a file as modified if only its line endings differ.
			i := slices.Index(args, "--ignore-cr-at-eol")
			g.endingMarks = k.patch(gitCommand(ctx, root, slices.Delete(args, i, i+1)...)).hunks
			if len(g.endingMarks) > 0 {
				g.endings = "Line endings differ"
			}
		}
		return g
	}

	// Only the committed blob goes to a private temporary file. Send the
	// immutable buffer over stdin, never touching the worktree or index.
	base, err := os.CreateTemp("", "quack-head-*")
	if err != nil {
		return gitDiff{}
	}
	defer os.Remove(base.Name())
	show := gitCommand(ctx, root, "cat-file", "blob", k.base)
	out, err := show.StdoutPipe()
	if err != nil || show.Start() != nil {
		base.Close()
		return gitDiff{}
	}
	n, err := io.Copy(base, io.LimitReader(out, maxDiffBytes+1))
	out.Close()
	closeErr := base.Close()
	if show.Wait() != nil || err != nil || closeErr != nil || n > maxDiffBytes {
		return gitDiff{}
	}
	cmd := gitCommand(ctx, root, append(args, "--no-index", "--", base.Name(), "-")...)
	return k.patch(cmd)
}

func (k diffKey) patch(cmd *exec.Cmd) gitDiff {
	var in io.WriteCloser
	var err error
	if k.draft {
		in, err = cmd.StdinPipe()
		if err != nil {
			return gitDiff{}
		}
	}
	patch, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return gitDiff{}
	}
	var done chan error
	if k.draft {
		done = make(chan error, 1)
		go func() {
			err := k.snapshot.fileTree(k.bom).stream(in)
			in.Close()
			done <- err
		}()
	}
	g, ok := readHunks(patch)
	patch.Close()
	cmd.Wait()
	// With --exit-code, 1 means a successful comparison with differences.
	if k.draft && <-done != nil || !ok || cmd.ProcessState.ExitCode() != 1 {
		return gitDiff{}
	}
	return g
}

type diffTracker struct {
	diffKey
	gitDiff
	open   *gitHunk
	pick   diffPick
	row    position
	due    time.Time
	cancel context.CancelFunc
	result chan gitDiff
}

func (g *diffTracker) stop() {
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
		g.result = nil
	}
}

func (a *app) pollDiff(now time.Time) {
	if a.revision != nil && !a.revision.working {
		a.pollRevision(now)
		return
	}
	if a.comparison != nil {
		if a.comparisonCurrent(a.comparison) {
			return
		}
		a.endComparison()
		a.message("Draft changed · Refresh Comparison")
	}
	g := &a.changes
	key := a.diffKey()
	if p := a.revision; p != nil && p.working && (!key.split || p.draft != a.session.doc() || key.name != g.name) {
		a.closeRevision()
	}
	if key == g.diffKey && key.split && a.revision == nil && g.result == nil && g.due.IsZero() && g.baseDoc != nil {
		// Reactivating the same tab closes its panes without changing the
		// source identity. Reuse the completed comparison in that case.
		a.installWorking(g.baseDoc)
		return
	}
	if key != g.diffKey {
		g.stop()
		a.closeHunk()
		a.paint = a.paint || len(g.hunks) > 0
		// Keep stable markers visible between keystrokes, but never offer
		// the previous patch for a different file or line layout.
		var keep gitDiff
		if key.base != "" && key.base == g.base && key.name == g.name && key.snapshot.lines() == g.snapshot.lines() && g.split == key.split {
			keep = g.gitDiff
			keep.endingMarks = nil
			keep.endings = ""
		} else if key.split && key.base == g.base && key.name == g.name {
			keep.baseDoc = g.baseDoc
		}
		*g = diffTracker{diffKey: key, gitDiff: keep}
		if key.name == "" {
			return
		}
		if key.base == "" {
			t := key.snapshot
			if t.len() > 0 {
				count := t.lines()
				if t.at(t.len()-1) == '\n' {
					count--
				}
				g.hunks = []gitHunk{{added: count}}
				a.paint = true
			}
			if key.split {
				g.baseDoc, _ = revisionDocument(nil)
				a.installWorking(g.baseDoc)
			}
			return
		}
		g.due = now
		if a.session.doc().dirty() {
			g.due = now.Add(150 * time.Millisecond)
		}
	}
	if !g.due.IsZero() && !now.Before(g.due) {
		g.due = time.Time{}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		result := make(chan gitDiff, 1)
		g.cancel, g.result = cancel, result
		root := a.root
		old := g.baseDoc
		go func() {
			diff := key.compare(ctx, root)
			if key.split || diff.endings != "" && key.snapshot.len() <= maxDiffBytes {
				if old == nil {
					old, _ = readRevision(ctx, root, key.base)
				}
				diff.baseDoc = old
				if diff.endings != "" && old != nil {
					diff.endings = endingSummary(old.src.memory, key.snapshot.read(0, key.snapshot.len()))
				}
			}
			result <- diff
		}()
	}
	select {
	case changes := <-g.result:
		g.stop()
		// A marker may have been clicked during the typing debounce.
		if h := g.open; h != nil {
			if next := changes.at(h.line); next != nil && *next == *h {
				g.open = next
			} else {
				a.closeHunk()
			}
		}
		g.gitDiff = changes
		if key.split {
			if changes.baseDoc != nil && (len(changes.hunks) > 0 || changes.endings != "") {
				a.installWorking(changes.baseDoc)
			} else {
				g.baseDoc = nil
				if a.revision != nil {
					a.closeRevision()
				}
			}
		}
		a.paint = true
	default:
	}
}
