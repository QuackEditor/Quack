package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Keep the graph (including its pending page) intact while the inspector
// owns the sidebar. Only the selected file is materialized in the editor.
type commitDetails struct {
	comparison          *historyRange
	id, message, byline string
	identity            *avatarAuthor
	parents             []string
	parent              int
	left, right         string
	paths               []string
	files               map[string]stagedFile
}

type commitInspector struct {
	commitDetails
	selected           int
	row                position
	note               string
	labelAt            time.Time
	cancel, cancelFile context.CancelFunc
	loading            <-chan inspectionResult
	preview            <-chan reviewData
	width              int
	lines              []string
	subjectLines       int
	path               string
	line               int
}

type inspectionResult struct {
	details commitDetails
	err     error
}

func (a *app) inspection() *commitInspector {
	if a.history != nil {
		return a.history.inspect
	}
	return nil
}

func (v *commitInspector) busy() bool { return v != nil && (v.loading != nil || v.preview != nil) }
func (v *commitInspector) stop() {
	if v != nil {
		v.cancel()
		if v.cancelFile != nil {
			v.cancelFile()
		}
	}
}

func readCommit(ctx context.Context, root, id string, parent int) (commitDetails, error) {
	c := commitDetails{id: id, parent: parent}
	// Graph parent numbers are drawing lanes. Resolve the real parent IDs,
	// including parents beyond the last downloaded page.
	out, err := gitRun(ctx, root, "", "show", "-s", "--no-show-signature", "--no-notes", "--no-color", "--format=%P%x00%an%x00%ae%x00%as%x00%B", id, "--")
	if err != nil {
		return c, err
	}
	parts := strings.SplitN(out, "\x00", 5)
	if len(parts) != 5 {
		return c, errors.New("Invalid Git commit")
	}
	c.parents, c.identity, c.message = strings.Fields(parts[0]), &avatarAuthor{parts[1], parts[2]}, parts[4]
	c.byline = authorName(c.identity.name, c.identity.email) + " · " + parts[3]
	c.right = id[:7]
	ids := []string{id}
	c.left = "Empty tree"
	if len(c.parents) > 0 {
		if parent < 0 || parent >= len(c.parents) {
			return c, errors.New("Parent unavailable")
		}
		c.left = c.parents[parent][:7]
		ids = []string{c.parents[parent], id}
	}
	err = c.loadChanges(ctx, root, ids)
	return c, err
}

func (c *commitDetails) loadChanges(ctx context.Context, root string, ids []string) error {
	args := []string{"diff-tree", "--root", "--no-commit-id", "-r", "--raw", "-z", "--no-abbrev", "--no-relative", "--find-renames", "--no-ext-diff", "--ignore-submodules=none"}
	args = append(args, ids...)
	out, err := gitCommand(ctx, root, append(args, "--")...).Output()
	if err != nil {
		return err
	}
	var g gitStatus
	if !g.readStaged(string(out)) {
		return errors.New("Invalid Git change list")
	}
	c.files = g.staged
	for name := range c.files {
		c.paths = append(c.paths, name)
	}
	slices.Sort(c.paths)
	return nil
}

func (a *app) inspectCommit(id string, parent int, path string, line int) {
	a.beginInspection(path, line, func(ctx context.Context, root string) (commitDetails, error) {
		return readCommit(ctx, root, id, parent)
	})
}

func (a *app) beginInspection(path string, line int, load func(context.Context, string) (commitDetails, error)) {
	h, full := a.history, !a.listInPanel()
	if h == nil {
		if a.graph == nil {
			return
		}
		// A commit from the panel only replaces the file tree above it.
		h = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, fromPanel: true}
		a.history = h
	}
	h.inspect.stop()
	a.closeRevision()
	a.closeHunk()
	a.endComparison()
	a.changes.stop()
	a.changes = diffTracker{}
	a.cancelScan()
	a.stopScroll()
	a.keys.resetFocus()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan inspectionResult, 1)
	h.inspect = &commitInspector{loading: ch, cancel: cancel, selected: -1, note: "Loading changes…", labelAt: gitProgressDeadline(), path: path, line: line}
	a.focus, a.paint = "tree", true
	if full {
		a.graphMoved = true
		a.keepSelected(h)
	}
	go func(root string) {
		defer cancel()
		c, err := load(ctx, root)
		ch <- inspectionResult{c, err}
	}(a.root)
}

// The commit list doesn't reload while one of its commits is open.
func (a *app) endInspection() {
	h := a.history
	h.inspect.stop()
	h.inspect = nil
	if h.refresh {
		a.git.requested = true
	}
}

func (a *app) leaveInspection() {
	h := a.history
	if h.fromBlame {
		a.closeHistory()
		if h.returnChanges {
			a.toggleGitView()
		}
		a.focus = "code"
		if h.fromPanel && a.graphPanelOpen() {
			a.focus = "graph"
		}
		a.paint = true
		return
	}
	a.endInspection()
	a.closeRevision()
	a.stopScroll()
	a.paint = true
	a.focus = "tree"
	if h.file != "" && h.selected >= 0 && h.selected < len(h.rows) {
		a.chooseHistory(h.selected, -1, false)
	}
}

func (a *app) pollInspection(v *commitInspector) {
	select {
	case r := <-v.loading:
		v.loading = nil
		v.commitDetails = r.details
		a.paint = true
		if r.err != nil {
			v.note = r.err.Error()
			return
		}
		if len(v.paths) == 0 {
			v.note = "No files changed"
			return
		}
		i := slices.Index(v.paths, v.path)
		if i < 0 {
			v.line = 0
			i = 0
		}
		a.inspectFile(v, i)
	case r := <-v.preview:
		v.preview = nil
		a.paint = true
		if r.preview == nil {
			v.note = r.info
			return
		}
		p := r.preview
		if a.prefs.GitGutter {
			p.toggleSplit()
		}
		if v.line > 0 {
			line := clamp(v.line-1, 0, p.draft.root.lines()-1)
			p.right = p.split
			p.draft.set(point(p.draft.root.start(line)))
			row := p.rightRows.view(line)
			if !p.split {
				if i := p.leftRows.source(row); i < p.old.root.lines() {
					p.old.set(point(p.old.root.start(i)))
					row = i
				}
				for i := range p.hunks {
					h := &p.hunks[i]
					if line >= h.line && line < h.line+h.added {
						p.open = h
						row = h.old + h.removed + 1 + line - h.line
						break
					}
				}
			}
			p.row = position(max(0, row-4))
		}
		v.line = 0
		a.revision = p
		v.note = ""
	default:
	}
}

func (a *app) inspectFile(v *commitInspector, i int) {
	if i < 0 || i >= len(v.paths) {
		return
	}
	if v.cancelFile != nil {
		v.cancelFile()
	}
	if v.selected >= 0 {
		v.line = 0
	}
	a.closeRevision()
	a.stopScroll()
	a.paint = true
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ch := make(chan reviewData, 1)
	v.selected, v.preview, v.cancelFile, v.note = i, ch, cancel, "Loading diff…"
	v.labelAt = gitProgressDeadline()
	name := v.paths[i]
	f, left, right := v.files[name], v.left, v.right
	a.revealRow(a.sidebarList(), v.fileRow(i), 0)
	go func(root string) {
		defer cancel()
		d, err := stagedDelta(ctx, root, f)
		if err != nil {
			ch <- reviewData{info: strings.Split(err.Error(), " · ")[0]}
			return
		}
		p, err := snapshotComparison(f, d, name, left, right)
		if err != nil {
			ch <- reviewData{info: err.Error()}
			return
		}
		if f.oldMode != f.mode && f.oldMode != "000000" && f.mode != "000000" {
			p.problem = f.oldMode + " → " + f.mode
		}
		ch <- reviewData{preview: p}
	}(a.root)
}

func (v *commitInspector) fileRow(i int) int { return len(v.lines) + 2 + i }
func (a *app) inspectorKey(v *commitInspector, e event) {
	i := v.selected
	switch e.key {
	case "Return", "Keypad Enter":
		if a.revision != nil {
			a.focus = "code"
		}
		return
	case "Up":
		i--
	case "Down":
		i++
	case "Home":
		i = 0
	case "End":
		i = len(v.paths) - 1
	case "PageDown", "PageUp":
		i += e.pageDirection() * a.sidebarList().pageStep()
	default:
		return
	}
	if len(v.paths) > 0 && i != v.selected {
		a.inspectFile(v, clamp(i, 0, len(v.paths)-1))
	}
}

func (a *app) copyID(id string) revisionAction {
	return revisionAction{"Copy Commit ID", func() {
		if copyText(id) {
			a.message("Copied " + id[:7])
		} else {
			a.message("Could not copy commit ID")
		}
	}}
}

func (a *app) historyMenu(e event, i int, hit historyHit) {
	h := a.commits()
	if h == nil || h.stale() || i < 0 || i >= len(h.rows) {
		return
	}
	if h.file != "" {
		a.revisionMenu(e, i)
		return
	}
	h.selected, a.focus = i, a.commitFocus()
	c := h.rows[i]
	actions := []revisionAction{{"Checkout", func() {
		if a.commits() != h || h.stale() || i >= len(h.rows) || h.rows[i].id != c.id {
			a.message(errCheckoutMoved.Error())
			return
		}
		a.checkoutHistory(i, hit.ref, hit.ref < 0 && !hit.more)
	}}, a.copyID(c.id)}
	t := historyTarget{id: c.id}
	if hit.ref >= 0 && hit.ref < len(c.refs) {
		t.branch = c.refs[hit.ref].name
	}
	if hit.more {
		actions = append(actions, revisionAction{"Choose Branch to Compare", func() {
			names := make([]string, len(c.refs))
			for i, ref := range c.refs {
				names[i] = ref.name
			}
			a.choices("Compare branch", names, func(i int) {
				if a.commits() == h {
					a.showRevisionMenu(e, a.compareActions(h, historyTarget{id: c.id, branch: names[i]})...)
				}
			})
		}})
	} else {
		actions = append(actions, a.compareActions(h, t)...)
	}
	if s := a.syncUI.snap; s.Root != "" {
		name := t.branch
		if s.Refs["refs/heads/"+name] != c.id {
			name = ""
		}
		actions = append(actions, a.localActions(s, c.id, name)...)
	}
	a.showRevisionMenu(e, actions...)
}

func (a *app) drawInspector(v *commitInspector, s scrollList) {
	s.bound()
	a.fill(0, s.header, a.Width-1, s.inset, a.top)
	right := a.Width - 12
	a.text(12, s.header+19, "‹ Back", a.blue)
	if v.loading != nil {
		return
	}
	if v.comparison != nil && v.comparison.branches() {
		title := a.fitName(&a.small, v.comparison.mode()+" ▾", right-76)
		a.note(right-a.width(&a.small, title), s.header+16, title, a.blue)
	} else if v.id != "" {
		space := right - 76
		if len(v.parents) > 1 {
			space -= 96
		}
		a.text(76, s.header+19, a.fitName(&a.ui, v.id[:7], space), a.fg)
		if len(v.parents) > 1 {
			title := fmt.Sprintf("Parent %d ▾", v.parent+1)
			a.note(right-a.width(&a.small, title), s.header+16, title, a.blue)
		}
	}
	a.clip = box{0, s.top(), a.Width - 1, s.height}
	track := a.sidebarTrack(s)
	hover := a.sidebarHover()
	onTrack := hover && track.has(a.mx, a.my)
	if track.w > 0 {
		a.clip.w = track.x
	}
	a.shiftY = s.shift(a.scale)
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y >= s.top()+s.height {
			break
		}
		mid := y + s.stride/2
		switch {
		case i < len(v.lines):
			font := &a.ui
			if i < v.subjectLines {
				font = &a.strong
				// Tighten multi-line titles without moving the file hit areas.
				if v.subjectLines > 1 {
					if i == 0 {
						mid += 3
					} else if i == v.subjectLines-1 {
						mid -= 3
					}
				}
			}
			a.label(font, 12, mid+5, v.lines[i], a.fg)
		case i == len(v.lines):
			x := 11
			if who := v.identity; who != nil {
				x = a.drawAvatar(x, mid, s.stride, who.name, who.email, v.id)
				if hover && !onTrack && a.my >= max(y, s.top()) && a.my < y+s.stride {
					a.authorHint = authorLabel(who.name, who.email)
				}
			}
			a.note(x, mid+4, a.fitName(&a.small, v.byline, a.clip.w-x-11), a.dim)
		case i == len(v.lines)+1:
			a.fill(12, y, a.Width-24, 1, a.border)
			label := fmt.Sprintf("%d files changed", len(v.paths))
			if len(v.paths) == 1 {
				label = "1 file changed"
			}
			a.label(&a.caption, 12, mid+5, label, a.dim)
		default:
			n := i - v.fileRow(0)
			name := v.paths[n]
			file := v.files[name]
			if v.selected == n {
				a.fill(0, y, a.Width-1, s.stride, a.active)
				a.fill(0, y, 2, s.stride, a.blue)
			} else if hover && !onTrack && a.my >= y && a.my < y+s.stride {
				a.fill(0, y, a.Width-1, s.stride, a.hover)
			}
			a.fileIcon(12, mid, name)
			a.note(a.clip.w-23, mid+4, file.kind.badge(), a.gitColor(file.kind))
			if file.from != "" {
				name = file.from + " → " + name
			}
			a.label(&a.files, 36, mid+a.fileBaseline, a.fitName(&a.files, filepath.ToSlash(name), a.clip.w-68), a.fg)
		}
	}
	a.shiftY = scrollShift{}
	a.clip.w = a.Width - 1
	a.drawScrollbar(s, a.Width, a.drag == "sideScroll" || onTrack)
	a.full()
}

// Wrap at word boundaries, falling back to whole display units for long tokens.
func (a *app) commitLine(line string, room int, face *face) (string, string) {
	space := -1
	room *= 64
	for i := 0; i < len(line); {
		n, w := nextUnit(line[i:]), a.cw*64
		if a.win != nil {
			n, w = a.labelUnit(face, line[i:])
		}
		if line[i] == ' ' {
			space = i
		}
		if room < w && i > 0 {
			if space > 0 {
				return line[:space], strings.TrimLeft(line[space:], " ")
			}
			return line[:i], line[i:]
		}
		room -= w
		i += n
	}
	return line, ""
}

func (a *app) inspectorList(v *commitInspector, s scrollList) scrollList {
	if v.width != a.Width && v.message != "" {
		v.width = a.Width
		v.lines = nil
		font := &a.strong
		for i, line := range strings.Split(v.message, "\n") {
			for {
				part, rest := a.commitLine(line, a.Width-42, font)
				v.lines = append(v.lines, part)
				if rest == "" {
					break
				}
				line = rest
			}
			if i == 0 {
				v.subjectLines = len(v.lines)
				font = &a.ui
			}
		}
	}
	s.pos, s.count = &v.row, v.fileRow(len(v.paths))
	s.stride, s.inset = max(24, a.fieldLine()+1), 28
	s.height -= s.inset
	return s
}

func (a *app) inspectorPress(e event, s scrollList, v *commitInspector) {
	if e.button == 3 && v.id != "" {
		a.showRevisionMenu(e, a.copyID(v.id))
		return
	}
	if e.button != 1 {
		return
	}
	if e.y < s.top() {
		if e.x < 72 {
			a.leaveInspection()
			return
		}
		if v.comparison != nil && v.comparison.branches() {
			a.comparisonPicker(v)
			return
		}
		if len(v.parents) > 1 && e.x >= a.Width-100 {
			labels := make([]string, len(v.parents))
			for i, id := range v.parents {
				labels[i] = fmt.Sprintf("Parent %d · %s", i+1, id[:7])
			}
			a.choices("Compare with parent", labels, func(i int) {
				if a.inspection() == v {
					a.inspectCommit(v.id, i, "", 0)
				}
			})
		} else if v.id != "" {
			a.copyID(v.id).run()
		}
		return
	}
	i := s.index(e.y) - v.fileRow(0)
	if i >= 0 && i < len(v.paths) {
		a.focus = "tree"
		if i != v.selected {
			a.inspectFile(v, i)
		}
	}
}
