package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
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
	for i, id := range strings.Fields(parents) {
		lane := c.lane
		if i == 0 {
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
	rows    []historyCommit
	columns int
	done    bool
	err     error
}

type gitHistory struct {
	fromBlame, returnChanges bool
	fromPanel                bool        // an inspected commit that returns to the panel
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
	return h != nil && (h.loading || h.pending != nil || h.count != nil || h.inspect.busy())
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

// Backpressure keeps a single date-ordered walk alive without rereading
// earlier pages or buffering the entire history in the editor.
func streamHistory(ctx context.Context, root, head string, next <-chan struct{}, result chan<- historyBatch, count chan<- int, source *historySource, query string) (batch historyBatch, err error) {
	select {
	case <-ctx.Done():
		return batch, ctx.Err()
	case <-source.ready:
	}
	if source.err != nil {
		return batch, source.err
	}
	refs := source.refs
	var tips []string
	if head != "" && head != "(initial)" {
		tips = append(tips, head)
	}
	// A tag labels a commit but doesn't bring in one that no branch has. Old
	// release branches would add a lane for each of their tags.
	for id, list := range refs {
		if id != head && slices.ContainsFunc(list, func(r historyRef) bool { return !r.tag }) {
			tips = append(tips, id)
		}
	}
	if len(tips) == 0 {
		return batch, nil
	}
	slices.Sort(tips)
	revisions := strings.Join(tips, "\n") + "\n"
	q := parseHistoryQuery(query)
	format := "--format=%H%x00%P%x00%ct%x00%an%x00%ae%x00%s"
	if query != "" {
		format += "%x00%B"
	}
	args := []string{"log", "--date-order", "--no-show-signature", "--no-notes", "--no-decorate", "--no-color", "-z", format, "--stdin"}
	if q.path != "" {
		args = append(args, "--full-history", "--", ":(top,literal)"+q.path)
	}
	cmd := gitCommand(ctx, root, args...)
	cmd.Stdin = strings.NewReader(revisions)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return batch, err
	}
	if err = cmd.Start(); err != nil {
		return batch, err
	}
	r := bufio.NewReader(out)
	var graph historyGraph
	reach := map[string]bool{head: true}
	for ctx.Err() == nil {
		var fields [6]string
		for i := range fields {
			var s string
			s, err = r.ReadString(0)
			if err != nil {
				if err == io.EOF && i == 0 && s == "" {
					err = nil
				}
				break
			}
			fields[i] = s[:len(s)-1]
		}
		if err != nil || fields[0] == "" {
			break
		}
		if len(fields[0]) < 7 {
			err = fmt.Errorf("Invalid Git history record")
			break
		}
		c := historyCommit{id: fields[0], author: fields[3], email: fields[4], subject: fields[5], refs: refs[fields[0]]}
		c.when, _ = strconv.ParseInt(fields[2], 10, 64)
		if q.path == "" {
			// Parents always follow their children in this order.
			c.place = offHead
			if reach[c.id] {
				c.place = onHead
				delete(reach, c.id)
				for _, id := range strings.Fields(fields[1]) {
					reach[id] = true
				}
			}
		}
		if query != "" {
			message, e := r.ReadString(0)
			if e != nil {
				err = e
				break
			}
			if !q.matches(c, message) {
				continue
			}
		} else {
			graph.connect(&c, fields[1])
			batch.columns = max(batch.columns, len(graph), c.lane+1)
		}
		batch.rows = append(batch.rows, c)
		if len(batch.rows) == historyPage {
			// Short histories already have an exact count at EOF. For paged
			// histories count the same tips once without blocking scrolling.
			if count != nil {
				go func(done chan<- int) {
					out, _ := gitRun(ctx, root, revisions, "rev-list", "--count", "--stdin")
					n, _ := strconv.Atoi(out)
					done <- n
				}(count)
				count = nil
			}
			select {
			case result <- batch:
			case <-ctx.Done():
			}
			batch = historyBatch{}
			select {
			case <-next:
			case <-ctx.Done():
			}
		}
	}
	out.Close()
	if e := cmd.Wait(); e != nil {
		return batch, fmt.Errorf("Git history: %w %s", e, strings.TrimSpace(stderr.String()))
	}
	return batch, err
}

func (a *app) closeHistory() {
	a.dismissCommitHint()
	if h := a.history; h != nil {
		a.releaseHistory(h)
		if a.focus == "historyQuery" {
			a.focus = "tree"
		}
		h.inspect.stop()
		a.closeRevision()
		a.history = nil
		a.sideMotion = wheelMotion{}
		a.paint = true
	}
}

// Stop a list's Git processes and any scrolling that points into it.
func (a *app) releaseHistory(h *gitHistory) {
	if a.horizontal.pos == &h.col {
		a.horizontal = wheelMotion{}
	}
	if a.drag == "historyScroll" {
		a.drag = ""
	}
	h.stop()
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
	if a.history != nil && a.history.file == file {
		restore = a.history.row
	}
	a.closeHistory()
	if a.git.branch == "" {
		return
	}
	a.history = a.startHistory(file)
	a.history.restore = restore
	a.paint = true
}

func (a *app) startHistory(file string) *gitHistory {
	ctx, cancel := context.WithCancel(context.Background())
	count := make(chan int, 1)
	h := &gitHistory{
		query: &input{}, source: &historySource{ready: make(chan struct{})}, file: file, head: a.git.head, branch: a.git.branch, selected: -1,
		total: -1, count: count, labelAt: gitProgressDeadline(), countAt: gitProgressDeadline(),
		cancel: cancel, loading: true, next: make(chan struct{}, 1), result: make(chan historyBatch),
	}
	path := a.git.prefix + file
	if staged := a.git.staged[path]; staged.kind == gitRenamed && staged.from != "" {
		path = staged.from
	}
	go func(root string) {
		var last historyBatch
		var err error
		if file != "" {
			last, err = streamFileHistory(ctx, root, h.head, path, h.result)
		} else {
			h.source.refs, h.source.err = historyRefs(ctx, root)
			close(h.source.ready)
			last, err = streamHistory(ctx, root, h.head, h.next, h.result, count, h.source, "")
		}
		last.done, last.err = true, err
		select {
		case h.result <- last:
		case <-ctx.Done():
		}
	}(a.root)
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
func (h *gitHistory) stop() {
	views := []*gitHistory{h, h.graph, h.pending}
	if h.pending != nil {
		views = append(views, h.pending.graph)
	}
	for _, v := range views {
		if v != nil && v.cancel != nil {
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
	h.stop()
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
	next.returnChanges = h.returnChanges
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
	a.pollGraph()
	for _, h := range [...]*gitHistory{a.history, a.graph} {
		if h != nil {
			a.pollCommits(h)
		}
	}
}

func (a *app) pollCommits(h *gitHistory) {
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
		h.rows = append(h.rows, b.rows...)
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
