package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Git's incremental records identify both the original and the current
// line. Never use a draft line number to navigate a historical file.
type attribution struct {
	id, author, email, subject, path string
	when                             int64
	original                         int
}
type blameKey struct {
	name, path, head       string
	root                   *tree
	uncommitted, bom, file bool
}
type blameResult struct {
	first, end int
	rows       map[int]attribution
	data       []byte
	err        error
}
type blameHit struct {
	box
	entry attribution
}
type blameTracker struct {
	key blameKey
	blameResult
	hits        []blameHit
	due         time.Time
	firstWanted int
	pending     <-chan blameResult
	cancel      context.CancelFunc
}

func (b *blameTracker) stop() {
	if b.cancel != nil {
		b.cancel()
	}
	*b = blameTracker{}
}

func (a *app) blameKey() blameKey {
	d := a.session.doc()
	if (!a.prefs.LineBlame && !a.prefs.FileBlame) || a.remote != nil || a.git.branch == "" || d == nil || d.src == nil || d.src.ready != nil || d.binary() || d.root.len() > maxDiffBytes || a.review != nil || a.history != nil || a.comparison != nil {
		return blameKey{}
	}
	name := a.activeName()
	path := a.git.prefix + name
	m := a.git.mark(name)
	if m.kind == gitIgnored || m.kind == gitConflict {
		return blameKey{}
	}
	if f, ok := a.git.staged[path]; ok && f.kind == gitRenamed {
		path = f.from
	}
	return blameKey{name, path, a.git.head, d.root, m.kind == gitUntracked || m.kind == gitAdded || a.git.head == "(initial)", d.hasBOM(), a.prefs.FileBlame}
}

func (a *app) tickBlame(now time.Time) {
	b := &a.blame
	key := a.blameKey()
	if key != b.key {
		editing := key.path == b.key.path && key.root != b.key.root && b.key.root != nil
		b.stop()
		if editing && key.file {
			b.due = now.Add(160 * time.Millisecond)
		}
		b.key = key
		a.paint = true
	}
	if key.root == nil {
		return
	}
	d := a.session.doc()
	first := d.root.prefix(d.main().Head).lines
	end := first + 1
	if a.prefs.FileBlame {
		s := a.editorList()
		start := s.index(s.top())
		first, end = a.sourceLine(start), a.sourceLine(start+s.pageRows()+2)+1
		if a.revision != nil {
			first, end = a.revision.rightRows.source(a.baseRow(start)), a.revision.rightRows.source(a.baseRow(start+s.pageRows()+2))+1
		}
	}
	count := key.root.lines()
	if key.root.at(key.root.len()-1) == '\n' {
		count--
	}
	first, end = max(0, first), min(end, count)
	if b.pending != nil {
		select {
		case result := <-b.pending:
			b.cancel()
			b.pending, b.cancel = nil, nil
			if key.file {
				// A failed prefetch must not erase already visible authors.
				b.err = result.err
				if result.err == nil {
					b.cachePages(result)
				} else {
					b.first, b.end = result.first, result.end
				}
			} else {
				b.blameResult = result
			}
			if result.err != nil {
				a.message("Git blame unavailable · " + result.err.Error())
			}
			a.paint = true
		default:
		}
	}
	if end <= first {
		b.due = time.Time{}
		return
	}
	if key.file {
		// Let one request finish while scrolling. The next tick uses the
		// latest viewport, without queuing intermediate scroll positions.
		if b.pending != nil || now.Before(b.due) {
			return
		}
		b.due = time.Time{}
		first, end = b.missingPages(first, end, count)
		if end <= first || b.err != nil && first == b.first && end == b.end {
			return
		}
	} else {
		if first >= b.first && end <= b.end {
			b.due = time.Time{}
			return
		}
		if b.pending != nil && first == b.firstWanted {
			return
		}
		if b.due.IsZero() || first != b.firstWanted {
			if b.cancel != nil {
				b.cancel()
				b.cancel, b.pending = nil, nil
			}
			b.firstWanted = first
			b.due = now.Add(160 * time.Millisecond)
			return
		}
		if now.Before(b.due) {
			return
		}
		b.due = time.Time{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	ch := make(chan blameResult, 1)
	b.cancel, b.pending = cancel, ch
	repo := gitRoot(a.root, a.git.prefix)
	data := b.data
	go func() {
		defer cancel()
		result := blameResult{first: first, end: end, data: data, rows: make(map[int]attribution)}
		result.err = result.read(ctx, repo, key)
		ch <- result
	}()
}

// A page amortizes Git's history walk across many scroll events. Start
// the next page while there is still room to scroll in either direction.
const blamePage = 512

func (b *blameTracker) missingPages(first, end, count int) (int, int) {
	margin := max(96, end-first)
	start := max(0, first-margin) / blamePage * blamePage
	limit := min(count, end+margin)
	for start < limit {
		if _, cached := b.rows[start]; !cached {
			stop := start + blamePage
			for stop < limit {
				if _, cached := b.rows[stop]; cached {
					break
				}
				stop += blamePage
			}
			return start, min(count, stop)
		}
		start += blamePage
	}
	return 0, 0
}

func (b *blameTracker) cachePages(r blameResult) {
	// Only complete pages enter this cache. Keep nearby pages for reversals
	// and prune whole pages on large files, never on a scroll event.
	if b.rows == nil {
		b.rows = r.rows
	} else {
		maps.Copy(b.rows, r.rows)
	}
	b.data = r.data
	if len(b.rows) > 8*blamePage {
		for line := range b.rows {
			if line < r.first-3*blamePage || line >= r.end+3*blamePage {
				delete(b.rows, line)
			}
		}
	}
}

func (r *blameResult) read(ctx context.Context, repo string, k blameKey) error {
	if k.uncommitted {
		for i := r.first; i < r.end; i++ {
			r.rows[i] = attribution{}
		}
		return nil
	}
	if r.data == nil {
		var buf bytes.Buffer
		buf.Grow(k.root.len())
		if err := k.root.fileTree(k.bom).stream(&buf); err != nil {
			return err
		}
		r.data = buf.Bytes()
	}
	cmd := gitCommand(ctx, repo, "-c", "core.quotePath=false", "blame", "--no-textconv", "--incremental", "--contents", "-", "-L", fmt.Sprintf("%d,%d", r.first+1, r.end), "--", filepath.ToSlash(k.path))
	cmd.Stdin = bytes.NewReader(r.data)
	var buf bytes.Buffer
	cmd.Stdout = limitedBuffer{&buf}
	if err := cmd.Run(); err != nil {
		return err
	}
	scan := bufio.NewScanner(&buf)
	scan.Buffer(nil, maxDiffBytes)
	meta := map[string]attribution{}
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 4 {
			return fmt.Errorf("invalid blame header")
		}
		id := fields[0]
		src, _ := strconv.Atoi(fields[1])
		dst, _ := strconv.Atoi(fields[2])
		n, _ := strconv.Atoi(fields[3])
		if len(id) < 7 || src < 1 || dst <= r.first || n <= 0 || dst-1+n > r.end {
			return fmt.Errorf("invalid blame range")
		}
		entry := meta[id]
		for scan.Scan() {
			name, value, _ := strings.Cut(scan.Text(), " ")
			switch name {
			case "author":
				entry.author = value
			case "author-mail":
				entry.email = strings.Trim(value, "<>")
			case "summary":
				entry.subject = value
			case "author-time":
				entry.when, _ = strconv.ParseInt(value, 10, 64)
			case "filename":
				if strings.HasPrefix(value, "\"") {
					if s, e := strconv.Unquote(value); e == nil {
						value = s
					}
				}
				entry.path = filepath.FromSlash(value)
			}
			if name == "filename" {
				break
			}
		}
		if strings.Trim(id, "0") != "" {
			entry.id = id
		}
		meta[id] = entry
		for i := 0; i < n; i++ {
			entry.original = src + i
			r.rows[dst-1+i] = entry
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if len(r.rows) != r.end-r.first {
		return fmt.Errorf("incomplete blame range")
	}
	return nil
}

// Use the commit itself, independent of the visible range or history lanes.
func (a *app) drawBlameHash(id string, edge, right, y, space int) int {
	if len(id) < 7 {
		return 0
	}
	short := id[:7]
	n, _ := strconv.ParseUint(short, 16, 28)
	color := a.laneColor(int(n))
	// Keep an author readable even when the gutter is too narrow for a hash.
	width := a.width(&a.small, short)
	column := width + 8
	if space < column+a.width(&a.small, "Author") {
		a.fill(edge+1, y, 3, a.lh, color)
		return 0
	}
	a.note(right-width, y+a.lh/2+4, short, color)
	return column
}

func (a *app) blameWidth(d *document) int {
	if !a.prefs.FileBlame || d == nil || d.root == nil || a.blame.key.root != d.root || d.readOnly {
		return 0
	}
	w := a.editorEdge() - a.editorLeft()
	if p := a.revision; p != nil && p.split && !p.stacked {
		w /= 2
	}
	return min(212, max(66, w/4))
}

const (
	blameGap = 24
	blamePad = 4
)

func (e attribution) authorAge() (string, string) {
	if e.id == "" {
		return "Uncommitted", ""
	}
	return authorName(e.author, e.email), historyAge(time.Now().Unix() - e.when)
}

func (e attribution) inlineLabel() string {
	label, age := e.authorAge()
	if age != "" {
		label += " · " + age + " · " + e.subject
	}
	return label
}

// Only the annotated line extends the horizontal range. Keep its last
// character on screen even when the subject is wider than the pane.
func (a *app) inlineBlameColumns(d *document, space int) int {
	if d.readOnly || d.root == nil || d.root != a.blame.key.root || d != a.doc() {
		return 0
	}
	line := d.root.prefix(d.main().Head).lines
	entry, ok := a.blame.rows[line]
	if !ok {
		return 0
	}
	if c := a.lsp; c != nil && c.diagnostics.doc == d && c.diagnostics.version == d.version && c.diagnostics.rows[line] != nil {
		return 0
	}
	end, _ := d.root.xy(d.root.end(line), d.indent.size())
	width := blameGap + a.width(&a.small, entry.inlineLabel()) + blamePad
	if entry.id != "" && a.prefs.GitAvatars != avatarOff {
		width += avatarSize + 5
	}
	return end + min((width+a.cw-1)/a.cw, space/a.cw-1)
}

func (a *app) registerBlameHit(bounds box, entry attribution) bool {
	if entry.id == "" {
		return false
	}
	a.blame.hits = append(a.blame.hits, blameHit{bounds, entry})
	return a.focused && a.drag == "" && bounds.has(a.mx, a.my) &&
		a.my >= a.editorList().top() && a.my < a.editorBottom()
}

func (a *app) drawBlame(d *document, line, y, edge, end, right int, inline bool) {
	b := &a.blame
	if d.readOnly || b.key.root != d.root {
		return
	}
	entry, ok := b.rows[line]
	if !ok {
		return
	}
	if width := a.blameWidth(d); width > 0 {
		label, age := entry.authorAge()
		x := edge + 7
		color := a.dim
		if a.registerBlameHit(box{x, y, width - 14, a.lh}, entry) {
			a.fill(edge, y, width, a.lh, a.hover)
			color = a.fg
		}
		a.rightLine(edge+width, y, a.lh, a.border)
		size := width - 14
		if age != "" {
			w := a.width(&a.small, age)
			size -= w + 6
			a.note(x+size+6, y+a.lh/2+4, age, a.dim)
		}
		textX := a.drawAvatar(x, y+a.lh/2, a.lh, entry.author, entry.email, entry.id)
		size -= a.drawBlameHash(entry.id, edge, x+size, y, size-(textX-x))
		if size > textX-x {
			a.note(textX, y+a.lh/2+4, a.fitName(&a.small, label, size-(textX-x)), color)
		}
	}
	if !inline {
		return
	}
	x := max(edge+a.documentGutter(d), end+blameGap)
	if x+36 >= right {
		return
	}
	textX := a.drawAvatar(x, y+a.lh/2, a.lh, entry.author, entry.email, entry.id)
	label := a.fitName(&a.small, entry.inlineLabel(), right-textX-blamePad)
	if label == "" {
		return
	}
	if !a.registerBlameHit(box{x, y, textX + a.width(&a.small, label) - x, a.lh}, entry) {
		a.note(textX, y+a.lh/2+4, label, a.dim)
		return
	}
	// Middle truncation can cut the name before the age and subject.
	name := authorName(entry.author, entry.email)
	if !strings.HasPrefix(label, name) {
		name, _, _ = strings.Cut(label, "…")
	}
	baseline := a.drawY(y + a.lh/2 + 4)
	pen := a.labelFrom(&a.small, textX, 0, baseline, name, a.fg)
	a.labelFrom(&a.small, textX, pen, baseline, label[len(name):], a.dim)
}

func (a *app) blameAt(x, y int) attribution {
	return a.blameHitAt(x, y).entry
}

func (a *app) blameHitAt(x, y int) blameHit {
	if len(a.blame.hits) == 0 || a.blame.key != a.blameKey() || y < a.editorList().top() || y >= a.editorBottom() {
		return blameHit{}
	}
	for _, hit := range a.blame.hits {
		if hit.has(x, y) {
			return hit
		}
	}
	return blameHit{}
}

func (a *app) openAttribution(entry attribution) {
	if entry.id == "" {
		return
	}
	a.clearSearch()
	work := a.gitView != nil
	a.closeGitView()
	// A blame link returns directly to the draft. It needs no graph walk.
	a.history = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, returnChanges: work}
	a.inspectCommit(entry.id, 0, entry.path, entry.original)
}
