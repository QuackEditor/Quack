package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type historyRef struct {
	name   string // local name, or remote/name
	remote bool
	tag    bool
	track  string // new local name for a remote-only branch
}

// Most histories fit in the inline word. Wider rows use more words
// without changing the lane numbers assigned by the Git walk.
type historyPaths struct{ through, joins uint32 }

type historyCommit struct {
	historyPaths
	extra                      []historyPaths
	id, subject, author, email string
	file                       *fileVersion
	when                       int64
	refs                       []historyRef
	lane                       int
	parents                    []int
	place                      historyPlace
}

// Whether the current commit descends from a listed one. A search by path
// leaves out the commits in between, so it can't tell.
type historyPlace uint8

const (
	placeUnknown historyPlace = iota
	onHead
	offHead
)

func (c *historyCommit) paths(word int) historyPaths {
	if word == 0 {
		return c.historyPaths
	}
	if word <= len(c.extra) {
		return c.extra[word-1]
	}
	return historyPaths{}
}

// Keep each path in its column until it reaches its parent. When several
// paths share an ancestor, converge at that commit, not at an unrelated
// row in between. The pending columns survive page boundaries.
type historyGraph []string

func (g *historyGraph) column(id string) int {
	if i := slices.Index(*g, ""); i >= 0 {
		(*g)[i] = id
		return i
	}
	*g = append(*g, id)
	return len(*g) - 1
}

func (g *historyGraph) connect(c *historyCommit, parents string) {
	c.lane = slices.Index(*g, c.id)
	if c.lane < 0 {
		c.lane = g.column(c.id)
	}
	for i, id := range *g {
		if id == "" || i == c.lane {
			continue
		}
		paths := &c.historyPaths
		if i >= 32 {
			if c.extra == nil {
				c.extra = make([]historyPaths, (len(*g)-1)/32)
			}
			paths = &c.extra[i/32-1]
		}
		if id == c.id {
			(*g)[i] = ""
			paths.joins |= 1 << (i % 32)
		} else {
			paths.through |= 1 << (i % 32)
		}
	}
	(*g)[c.lane] = ""
	first := true
	for id := range strings.FieldsSeq(parents) {
		lane := c.lane
		if first {
			first = false
			(*g)[lane] = id
		} else if pending := slices.Index(*g, id); pending >= 0 {
			// A second child already leads to this side of the merge.
			lane = pending
		} else {
			lane = g.column(id)
		}
		c.parents = append(c.parents, lane)
	}
	// A wide merge can be followed by years of linear history. Drop
	// unused trailing slots without renumbering any pending paths.
	for len(*g) > 0 && (*g)[len(*g)-1] == "" {
		*g = (*g)[:len(*g)-1]
	}
}

type historyBatch struct {
	lanes   map[string]int
	rows    []historyCommit
	columns int
	done    bool
	err     error
}

type gitHistory struct {
	workspaceGraph *workspaceGraph
	server         *remoteServer
	timelineLayout
	originalBase      *fileVersion
	originalStats     chan originalComparison
	originalIdentical bool

	timelineRows             []historyCommit
	localResult              chan historyBatch
	localRefresh             bool
	hideLocal, hideGit       bool
	fromBlame, returnChanges bool
	fromPanel                bool        // an inspection or search opened from the panel
	graph                    *gitHistory // preserved while filtering
	pending                  *gitHistory // replaces this view once it has rows
	source                   *historySource
	query                    *input
	match                    matcher // the text that found these rows
	base                     *historyTarget
	inspect                  *commitInspector
	head, branch             string
	file, keep               string // keep is the commit to select after a refresh
	rows                     []historyCommit
	total                    int // -1 until the count or the last page arrives
	count                    <-chan int
	columns, selected        int
	row, col, restore        position
	cancel                   context.CancelFunc
	next                     chan struct{}
	result                   chan historyBatch
	loading, refresh         bool
	again                    bool // the same list, loaded again by a refresh
	labelAt                  time.Time
	countAt                  time.Time // when the header stops waiting for the first count
	err                      error
}

func (h *gitHistory) busy() bool {
	return h != nil && (h.originalStats != nil || h.localResult != nil || h.loading || h.pending != nil || h.count != nil || h.inspect.busy())
}

// Snapshot the tips once so the labels, graph and click targets refer to
// the same objects even if an external fetch updates a ref while scrolling.
func historyRefs(ctx context.Context, root string) (map[string][]historyRef, error) {
	list, err := readRefs(ctx, root)
	if err != nil {
		return nil, err
	}
	return groupHistoryRefs(list), nil
}

func groupHistoryRefs(list []gitRef) map[string][]historyRef {
	refs := make(map[string][]historyRef)
	local := make(map[string]string)
	for _, v := range list {
		var ref historyRef
		if name, ok := strings.CutPrefix(v.name, "refs/heads/"); ok {
			ref.name = name
			local[name] = v.id
		} else if name, ok := strings.CutPrefix(v.name, "refs/tags/"); ok {
			ref.name, ref.tag = name, true
		} else {
			ref.remote = true
			ref.name = strings.TrimPrefix(v.name, "refs/remotes/")
			_, short, found := strings.Cut(ref.name, "/")
			if !found || local[short] == v.id {
				continue
			}
			if local[short] == "" {
				ref.track = short
			}
		}
		refs[v.id] = append(refs[v.id], ref)
	}
	return refs
}

const historyPage = 200

// A Git log record starts with the same five NUL-separated fields for
// the graph, search and file history. Only EOF between records is clean.
func (r *gitReader) commit() (historyCommit, bool) {
	id := r.field()
	if r.err == io.EOF && id == "" {
		r.err = nil
		return historyCommit{}, false
	}
	when, _ := strconv.ParseInt(r.field(), 10, 64)
	c := historyCommit{id: id, when: when, author: r.field(), email: r.field(), subject: r.field()}
	if r.err == nil && len(id) < 7 {
		r.err = fmt.Errorf("Invalid Git history record")
	}
	return c, r.err == nil
}

func (s *historySource) revisions(ctx context.Context, head string) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-s.ready:
	}
	if s.err != nil {
		return "", s.err
	}
	var tips []string
	if head != "" && head != "(initial)" {
		tips = append(tips, head)
	}
	// Tags label rows but never introduce extra lanes for old releases.
	for id, list := range s.refs {
		if id != head && slices.ContainsFunc(list, func(r historyRef) bool { return !r.tag }) {
			tips = append(tips, id)
		}
	}
	if len(tips) == 0 {
		return "", nil
	}
	slices.Sort(tips)
	return strings.Join(tips, "\n") + "\n", nil
}

func (h *gitHistory) walk(ctx context.Context, root, path string, q *historyQuery, count chan<- int) {
	var lanes map[string]int
	if h.file != "" {
		lanes = make(map[string]int)
	}
	last, err := h.stream(ctx, root, path, q, count, lanes)
	if err == nil && len(lanes) > 0 {
		// Publish the file history before resolving the repository-wide colors.
		if len(last.rows) > 0 {
			select {
			case h.result <- last:
			case <-ctx.Done():
				return
			}
		}
		resolveTimelineLanes(ctx, root, h.head, lanes)
		last = historyBatch{lanes: lanes}
	}
	last.done, last.err = true, err
	select {
	case h.result <- last:
	case <-ctx.Done():
	}
}

// A graph or search waits at page boundaries. File history follows renames
// to the end and gets its count from that same walk.
func (h *gitHistory) stream(ctx context.Context, root, path string, q *historyQuery, count chan<- int, lanes map[string]int) (batch historyBatch, err error) {
	args := []string{"log", "--no-show-signature", "--no-notes", "--no-decorate", "--no-color", "-z"}
	format := "--format=%H%x00%ct%x00%aN%x00%aE%x00%s"
	var revisions string
	label := "Git history"
	if h.file != "" {
		if h.head == "" || h.head == "(initial)" {
			return batch, nil
		}
		label = "File history"
		args = append(args, "--follow", "--raw", "--numstat", "--no-abbrev", "--no-relative", format, h.head, "--", ":(top,literal)"+filepath.ToSlash(path))
	} else {
		revisions, err = h.source.revisions(ctx, h.head)
		if err != nil || revisions == "" {
			return batch, err
		}
		format += "%x00%P"
		if q != nil && q.text != "" {
			format += "%x00%B"
		}
		args = append(args, "--date-order", format, "--stdin")
		if q != nil && q.path != "" {
			args = append(args, "--full-history", "--", ":(top,literal)"+q.path)
		}
	}
	var cmd *exec.Cmd
	if h.server != nil && h.file == "" {
		cmd, err = h.server.graphCommand(ctx, revisions, q, false)
		if err != nil {
			return batch, err
		}
	} else {
		cmd = gitCommand(ctx, root, args...)
		if revisions != "" {
			cmd.Stdin = strings.NewReader(revisions)
		}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return batch, err
	}
	if err = cmd.Start(); err != nil {
		return batch, err
	}
	defer func() {
		out.Close()
		if e := cmd.Wait(); err == nil && e != nil {
			err = fmt.Errorf("%s: %w %s", label, e, strings.TrimSpace(stderr.String()))
		}
	}()
	r := gitReader{Reader: bufio.NewReader(out)}
	var graph historyGraph
	reach := map[string]bool{h.head: true}
	for ctx.Err() == nil {
		c, ok := r.commit()
		if !ok {
			return batch, r.err
		}
		if h.file != "" {
			r.fileChange(&c)
			lanes[c.id] = 0
		} else {
			parents := r.field()
			c.refs = h.source.refs[c.id]
			if q == nil || q.path == "" {
				// Parents always follow their children in date order.
				c.place = offHead
				if reach[c.id] {
					c.place = onHead
					delete(reach, c.id)
					for id := range strings.FieldsSeq(parents) {
						reach[id] = true
					}
				}
			}
			if q == nil {
				graph.connect(&c, parents)
				batch.columns = max(batch.columns, len(graph), c.lane+1)
			} else {
				var message string
				if q.text != "" {
					message = r.field()
				}
				if r.err == nil && !q.matches(c, message) {
					continue
				}
			}
		}
		if r.err != nil {
			return batch, r.err
		}
		batch.rows = append(batch.rows, c)
		if len(batch.rows) < historyPage {
			continue
		}
		if count != nil {
			// Short graphs already have an exact count at EOF.
			go func(done chan<- int) {
				var out string
				if h.server != nil {
					if cmd, e := h.server.graphCommand(ctx, revisions, nil, true); e == nil {
						if data, e := cmd.Output(); e == nil {
							out = strings.TrimSpace(string(data))
						}
					}
				} else {
					out, _ = gitRun(ctx, root, revisions, "rev-list", "--count", "--stdin")
				}
				n, _ := strconv.Atoi(out)
				done <- n
			}(count)
			count = nil
		}
		select {
		case h.result <- batch:
			batch = historyBatch{}
		case <-ctx.Done():
			return batch, ctx.Err()
		}
		if h.file == "" {
			select {
			case <-h.next:
			case <-ctx.Done():
				return batch, ctx.Err()
			}
		}
	}
	return batch, ctx.Err()
}

func (a *app) closeHistory() {
	a.dismissCommitHint()
	if h := a.history; h != nil {
		var panel *gitHistory
		if h.fromPanel && !h.fromBlame && a.prefs.GraphPanel {
			panel = h.root()
		}
		a.releaseHistory(h, panel)
		if a.focus == "historyQuery" {
			a.focus = "tree"
		}
		h.inspect.stop()
		if panel != nil {
			panel.query.set("")
			panel.pending, panel.inspect, panel.fromPanel = nil, nil, false
			panel.refresh = panel.refresh || h.refresh
			a.graph = panel
		}
		a.closeRevision()
		a.history = nil
		a.sideMotion = wheelMotion{}
		a.paint = true
	}
}

// Stop scrolling and release all walks except the one returning to the panel.
func (a *app) releaseHistory(h, panel *gitHistory) {
	if a.horizontal.pos == &h.col {
		a.horizontal = wheelMotion{}
	}
	if a.drag == "historyScroll" {
		a.drag = ""
	}
	h.stopExcept(panel)
}

func (a *app) toggleHistory() {
	a.clearSearch()
	if a.history != nil {
		a.exitHistory()
		return
	}
	a.closeGitView()
	a.focus = "tree"
	a.loadHistory("")
}

func (a *app) loadHistory(file string) {
	var restore position
	var hideLocal, hideGit bool
	if a.history != nil && a.history.file == file {
		hideLocal, hideGit = a.history.hideLocal, a.history.hideGit
		restore = a.history.row
	}
	a.closeHistory()
	if file == "" && a.git.branch == "" {
		return
	}
	a.history = a.startHistory(file)
	a.history.restore = restore
	a.history.hideLocal, a.history.hideGit = hideLocal, hideGit
	a.paint = true
}

func newHistoryWalk(file string) (*gitHistory, context.Context, chan<- int) {
	ctx, cancel := context.WithCancel(context.Background())
	count := make(chan int, 1)
	h := &gitHistory{
		query: &input{}, source: &historySource{ready: make(chan struct{})}, file: file, selected: -1,
		total: -1, count: count, labelAt: gitProgressDeadline(), countAt: gitProgressDeadline(),
		cancel: cancel, loading: true, next: make(chan struct{}, 1), result: make(chan historyBatch),
	}
	return h, ctx, count
}

func (a *app) startHistory(file string) *gitHistory {
	h, ctx, count := newHistoryWalk(file)
	h.head, h.branch = a.git.head, a.git.branch
	path := a.git.prefix + file
	if staged := a.git.staged[path]; staged.kind == gitRenamed && staged.from != "" {
		path = staged.from
	}
	root, rel, remote, _ := a.fileTarget(file)
	restricted := a.restricted()
	folderWalk := a.workspace != nil || remote != nil || restricted
	if remote != nil && !restricted {
		h.server = remote.server
	}
	if a.workspace != nil {
		path = rel
	}
	dir := ""
	if file != "" && a.prefs.timelineEligible(rel, remote != nil) {
		dir = a.timelineDir(file)
	}
	go func(root string) {
		if file != "" {
			rows, err := loadTimeline(ctx, root, remote, dir, rel)
			for _, row := range rows {
				row.file.path = file
			}
			if err != nil || len(rows) > 0 {
				select {
				case h.result <- historyBatch{rows: rows, err: err}:
				case <-ctx.Done():
					return
				}
			}
			if folderWalk {
				if restricted {
					root = ""
				}
				h.walkFolder(ctx, root, path, h.server)
				return
			}
			h.walk(ctx, root, path, nil, nil)
			return
		}
		h.source.refs, h.source.err = historyRefs(ctx, root)
		close(h.source.ready)
		h.walk(ctx, root, "", nil, count)
	}(root)
	return h
}

// Leave the previous rows up while a search or refresh loads. Clear them
// only if nothing arrives within this pause.
const historyHold = 200 * time.Millisecond

// A stale row can still be selected, but not opened or changed.
func (h *gitHistory) stale() bool { return h.refresh || h.pending != nil }

func (h *gitHistory) moved(status gitStatus) bool {
	latest := h.root()
	return latest.head != status.head || latest.branch != status.branch
}

// A pending search usually filters the graph it is about to replace.
func (h *gitHistory) stopExcept(keep *gitHistory) {
	views := []*gitHistory{h, h.graph, h.pending}
	if h.pending != nil {
		views = append(views, h.pending.graph)
	}
	for _, v := range views {
		if v != nil && v != keep && v.cancel != nil {
			v.cancel()
		}
	}
}

// Return the newest unfiltered list, even if it hasn't been shown yet.
func (h *gitHistory) root() *gitHistory {
	if h.pending != nil {
		h = h.pending
	}
	if h.graph != nil {
		return h.graph
	}
	return h
}

// Git refreshes whenever the window regains focus. Load the commits again
// without moving the keyboard focus, query, selection or scroll position.
func (a *app) refreshHistory(h *gitHistory) {
	if h.file != "" || a.git.branch == "" {
		a.loadHistory(h.file)
		return
	}
	root, again := h.root(), h.pending == nil || h.pending.again
	h.stopExcept(nil)
	next := a.startHistory("")
	next.query, next.base, next.again = h.query, h.base, true
	next.total = root.total // until the new count arrives, so the header stays put
	next.resume(root)
	next.labelAt = time.Now().Add(historyHold)
	if strings.TrimSpace(h.query.text) != "" {
		next = a.searchHistory(next)
		next.again = again
	}
	h.pending, h.refresh = next, false
}

func (a *app) showHistory(h, next *gitHistory) {
	if next == h {
		return
	}
	a.dismissCommitHint()
	if a.sideMotion.pos == &h.row {
		a.sideMotion = wheelMotion{}
	}
	if a.horizontal.pos == &h.col {
		a.horizontal = wheelMotion{}
	}
	if next.again {
		next.col = h.col
	}
	next.base, next.refresh = h.base, next.refresh || h.refresh
	next.inspect = h.inspect // open above the panel
	next.returnChanges, next.fromPanel = h.returnChanges, h.fromPanel
	h.pending = nil
	if h == a.graph {
		a.graph = next
	} else {
		a.history = next
	}
	a.paint = true
}

func (h *gitHistory) resume(old *gitHistory) {
	// The previous refresh may still be waiting for its first page.
	h.restore, h.keep = max(old.row, old.restore), old.keep
	if old.selected >= 0 && old.selected < len(old.rows) {
		h.keep = old.rows[old.selected].id
	}
}

// Select the commit from before a refresh. It can be on a later page, or
// gone after a rebase. Otherwise start from HEAD or the first result.
func (h *gitHistory) selectLoaded(first int, done bool) {
	find := func(id string, first int) {
		for i := first; i < len(h.rows); i++ {
			if h.rows[i].id == id {
				h.selected = i
				return
			}
		}
	}
	if h.keep != "" {
		find(h.keep, first)
		if h.selected >= 0 || !done {
			return
		}
		first = 0
	}
	if h.graph == nil {
		find(h.head, first)
	} else if len(h.rows) > 0 {
		h.selected = 0
	}
}

func (a *app) pollHistory() {
	a.pollTimeline()
	a.pollGraph()
	for _, h := range [...]*gitHistory{a.history, a.graph} {
		if h != nil {
			a.pollCommits(h)
		}
	}
}

func (a *app) pollCommits(h *gitHistory) {
	select {
	case counts := <-h.originalStats:
		h.originalStats = nil
		h.originalBase.plus, h.originalBase.minus = counts.plus, counts.minus
		h.originalIdentical = counts.identical
		if counts.identical {
			h.filterTimeline()
		}
		a.paint = true
	default:
	}
	// A search for the next page can still be walking a long history.
	// Never make opening a result wait for that unrelated work.
	if h.inspect != nil {
		a.pollInspection(h.inspect)
	}
	if p := h.pending; p != nil {
		// The user can keep scrolling and selecting in the old rows.
		if p.again && (p.graph == nil) == (h.graph == nil) {
			p.resume(h)
		}
		if a.readHistory(p) {
			a.showHistory(h, p)
		}
		return
	}
	select {
	case n := <-h.count:
		h.count = nil
		if n > 0 {
			h.total = n
			a.paint = true
		}
	default:
	}
	if h.loading && !a.readHistory(h) {
		return
	}
	if a.commits() == h && h.file == "" && h.next != nil && !a.sidebarCovered() {
		s := a.commitPane().scrollList
		if s.index(s.top()+s.height)+24 >= len(h.rows) {
			h.loading = true
			h.labelAt = gitProgressDeadline()
			h.next <- struct{}{}
		}
	}
}

func (a *app) readHistory(h *gitHistory) bool {
	select {
	case b := <-h.result:
		h.loading = h.file != "" && !b.done
		first := len(h.rows)
		if h.file != "" {
			h.timelineRows = append(h.timelineRows, b.rows...)
			if b.lanes != nil {
				for i := range h.timelineRows {
					c := &h.timelineRows[i]
					c.lane = b.lanes[c.id]
				}
			}
			a.linkOriginal(h)
			h.filterTimeline()
			if b.err != nil && !b.done {
				a.notify(iconWarning, b.err.Error())
			}
		} else {
			h.rows = append(h.rows, b.rows...)
		}
		if h.file == "" && h.selected < 0 {
			h.selectLoaded(first, b.done)
		}
		if h.restore > 0 {
			h.row = h.restore
			if b.done || int(h.restore) < len(h.rows) {
				h.restore = 0
			}
		}
		h.columns = max(h.columns, b.columns)
		a.paint = true
		if b.done {
			h.cancel()
			h.err = b.err
			h.next = nil
			h.count = nil
			if b.err != nil {
				a.notify(iconWarning, b.err.Error())
			} else {
				h.total = len(h.rows)
			}
		}
		return true
	default:
		return false
	}
}

func historyAge(seconds int64) string {
	for _, u := range []struct {
		n      int64
		suffix string
	}{
		{365 * 86400, "y"}, {30 * 86400, "mo"}, {7 * 86400, "w"}, {86400, "d"}, {3600, "h"}, {60, "m"},
	} {
		if seconds >= u.n {
			return strconv.FormatInt(seconds/u.n, 10) + u.suffix
		}
	}
	return "now"
}
