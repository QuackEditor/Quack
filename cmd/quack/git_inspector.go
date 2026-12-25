package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Keep the graph (including its pending page) intact while the inspector
// owns the sidebar. Only the selected file is materialized in the editor.
type commitDetails struct {
	comparison          *historyRange
	id, message, byline string
	identity            *avatarAuthor
	when                int64
	parents             []string
	parent              int
	left, right         string
	paths               []string
	files               map[string]stagedFile
	ids                 []string // the two sides, or one without a parent
}

type commitInspector struct {
	commitDetails
	ref                commitRef
	overview           *commitOverview
	restoring          *tab     // the kept tab the comparison loads for
	scroll             position // where a restored comparison starts
	idle               bool     // stay without a file once the commit loads
	selected           int
	keep               bool // keep the comparison in a tab once it loads
	row                position
	note               string
	labelAt            time.Time
	cancel, cancelFile context.CancelFunc
	loading            <-chan inspectionResult
	preview            <-chan reviewData
	width              int
	lines              []string
	starts             []int // where each line begins in the message
	picked             messageSelection
	subjectLines       int
	messageRows        int // list rows reserved for the tighter message lines
	copiedUntil        time.Time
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

func (v *commitInspector) busy() bool {
	return v != nil && (v.loading != nil || v.preview != nil || v.selected < 0 && v.overview.busy())
}
func (v *commitInspector) stop() {
	if v != nil {
		v.cancel()
		if v.cancelFile != nil {
			v.cancelFile()
		}
		v.overview.release(false)
	}
}

func readCommit(ctx context.Context, root, id string, parent int) (commitDetails, error) {
	c := commitDetails{id: id, parent: parent}
	// Graph parent numbers are drawing lanes. Resolve the real parent IDs,
	// including parents beyond the last downloaded page.
	out, err := gitRun(ctx, root, "", "show", "-s", "--no-show-signature", "--no-notes", "--no-color", "--format=%P%x00%an%x00%ae%x00%ct%x00%B", id, "--")
	if err != nil {
		return c, err
	}
	parts := strings.SplitN(out, "\x00", 5)
	if len(parts) != 5 {
		return c, errors.New("Invalid Git commit")
	}
	c.parents, c.identity, c.message = strings.Fields(parts[0]), &avatarAuthor{parts[1], parts[2]}, parts[4]
	c.byline = authorName(c.identity.name, c.identity.email)
	if c.when, err = strconv.ParseInt(parts[3], 10, 64); err != nil {
		return c, errors.New("Invalid Git commit")
	}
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

func diffTree(output ...string) []string {
	return append([]string{"diff-tree", "--root", "--no-commit-id", "-r", "--no-abbrev", "--no-relative", "--find-renames", "--no-ext-diff", "--ignore-submodules=none"}, output...)
}

func (c *commitDetails) loadChanges(ctx context.Context, root string, ids []string) error {
	c.ids = ids
	args := append(diffTree("--raw", "-z"), ids...)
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
	a.replaceInspection(path, line, commitRef{ID: id, Parent: parent})
}

func (a *app) beginInspection(path string, line int, ref commitRef) {
	h, full := a.history, !a.listInPanel()
	if h == nil {
		if a.graph == nil {
			return
		}
		// A commit from the panel only replaces the file tree above it.
		h = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, fromPanel: true}
		a.history = h
	}
	a.leaveMerge()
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
	h.inspect = &commitInspector{ref: ref, loading: ch, cancel: cancel, selected: -1, note: "Loading changes…", labelAt: gitProgressDeadline(), path: path, line: line}
	a.hold.wait(h.inspect.labelAt)
	a.focus, a.paint = "tree", true
	if full {
		a.graphMoved = true
		a.keepSelected(h)
	}
	go func(root string) {
		defer cancel()
		c, err := ref.load(ctx, root)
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
	h, ref := a.history, commitRef{}
	if v := a.inspection(); v != nil {
		ref = v.ref
	}
	stashed := func(t *tab) bool { return t.diff.ref.same(ref) }
	if h.fromBlame {
		a.closeHistory()
		a.dropStashed(stashed)
		if h.returnChanges {
			a.toggleGitView()
		}
		a.restoreKept()
		a.focus = "code"
		if h.fromPanel && a.graphPanelOpen() {
			a.focus = "graph"
		}
		a.paint = true
		return
	}
	a.endInspection()
	a.closeRevision()
	a.dropStashed(stashed)
	a.stopScroll()
	a.paint = true
	a.focus = "tree"
	if h.file != "" && h.selected >= 0 && h.selected < len(h.rows) {
		a.chooseHistory(h.selected, -1, false)
	}
	a.restoreKept()
}

func (a *app) pollInspection(v *commitInspector) {
	a.pollOverview(v.overview)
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
		if t := v.restoring; t != nil && !t.diff.whole() {
			a.restoreFile(v, t, i)
			return
		}
		v.restoring = nil
		if r := v.comparison; i < 0 && !v.idle && r != nil && r.base.file != nil {
			i = 0 // nothing to give an overview of
		}
		if i < 0 || v.idle {
			v.line = 0
			a.showOverview(v)
			if v.keep {
				a.keepDiff()
			}
			return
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
		if v.scroll > 0 {
			p.showDraft(v.scroll)
			v.scroll = 0
		}
		if t := v.restoring; t != nil {
			v.restoring = nil
			t.diff.revisionPreview, t.diff.details = p, v.commitDetails
		}
		a.revision = p
		a.bindEditor()
		v.note = ""
		if v.keep {
			a.keepDiff()
		}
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
		v.line, v.scroll = 0, 0
	}
	v.keep, v.idle, v.restoring = false, false, nil
	a.closeRevision()
	a.stopScroll()
	a.paint = true
	_, commit := v.diffLabel()
	var kept *tab
	if n := a.keptTab(v, v.paths[i]); n >= 0 && commit != "" && v.line == 0 {
		kept = a.Tabs[n]
	}
	a.dropStashed(func(t *tab) bool { return t != kept && !t.diff.whole() })
	if kept != nil {
		if n := slices.Index(a.Tabs, kept); n >= 0 {
			v.selected, v.preview, v.cancelFile, v.note = i, nil, nil, ""
			a.selectKept(n)
			if t := a.Tabs[n]; t.diff.revisionPreview == nil {
				a.loadKept(v, t, i)
				return
			}
			a.showKept(a.Tabs[n])
			a.revealRow(a.sidebarList(), v.fileRow(i), 0)
			return
		}
	}
	a.loadFile(v, i)
}

func (a *app) loadFile(v *commitInspector, i int) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ch := make(chan reviewData, 1)
	v.selected, v.preview, v.cancelFile, v.note = i, ch, cancel, "Loading diff…"
	v.labelAt = gitProgressDeadline()
	a.hold.wait(v.labelAt)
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

// Close the comparison but not the commit, with no file selected.
func (a *app) closeInspectedFile(v *commitInspector) {
	if v.cancelFile != nil {
		v.cancelFile()
	}
	a.closeRevision()
	a.stopScroll()
	v.selected, v.preview, v.cancelFile, v.keep, v.line = -1, nil, nil, false, 0
	v.restoring, v.scroll, v.idle = nil, 0, true
	if v.loading == nil {
		a.showOverview(v)
	}
	a.focus, a.paint = "tree", true
}

func (v *commitInspector) filesLabel() string {
	if len(v.paths) == 1 {
		return "1 file changed"
	}
	return fmt.Sprintf("%d files changed", len(v.paths))
}

// Up and down arrows at the right of the row above the files.
func (a *app) fileSteps(v *commitInspector, s scrollList) box {
	right := a.Width - 1
	if track := a.sidebarTrack(s); track.w > 0 {
		right = track.x
	}
	const width = 56
	if v.loading != nil || len(v.paths) < 2 || right-width < 12+a.width(&a.caption, v.filesLabel())+4 {
		return box{}
	}
	return box{right - width, s.origin() + (v.messageRows+1)*s.stride + 1, width, s.stride - 1}
}

// The heading above the files returns from one of them to the overview.
func (a *app) overFilesLabel(x, y int) bool {
	v := a.inspection()
	if v == nil || v.loading != nil || v.selected < 0 || a.sidebarCovered() || x < 0 {
		return false
	}
	s := a.sidebarList()
	top := s.origin() + (v.messageRows+1)*s.stride
	return y >= max(top, s.top()) && y < min(top+s.stride, s.top()+s.height) && x < 16+a.width(&a.caption, v.filesLabel())
}

func (a *app) overFileSteps(x, y int) bool {
	v := a.inspection()
	if v == nil || a.sidebarCovered() || x >= a.Width-splitGrab {
		return false
	}
	s := a.sidebarList()
	return y >= s.top() && y < s.top()+s.height && a.fileSteps(v, s).has(x, y)
}

func (v *commitInspector) fileRow(i int) int { return v.messageRows + 2 + i }
func (a *app) inspectorKey(v *commitInspector, e event) {
	i := v.selected
	switch e.key {
	case "Return", "Keypad Enter":
		if a.revision != nil || a.overview() != nil {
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

func (a *app) copyID(id string) menuAction {
	return menuAction{icon: iconClipboard, label: "Copy Commit ID", run: func() {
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
	actions := []menuAction{{icon: iconCheckout, label: "Checkout", run: func() {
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
		actions = append(actions, menuAction{icon: iconCompare, label: "Choose Branch to Compare", run: func() {
			s := a.syncUI.snap
			refs := make([]string, len(c.refs))
			for i, ref := range c.refs {
				refs[i] = ref.full()
			}
			a.syncMenu(choice(iconCompare, "Compare branch", nil), a.refMenu(s, refs, nil, func(i int) {
				if a.commits() == h {
					a.showRevisionMenu(e, a.compareActions(h, historyTarget{id: c.id, branch: c.refs[i].name})...)
				}
			})...)
		}})
	} else {
		actions = append(actions, a.compareActions(h, t)...)
	}
	if s := a.syncUI.snap; s.Root != "" {
		name := t.branch
		if s.Refs["refs/heads/"+name] != c.id {
			name = ""
		}
		actions = append(actions, a.integrateActions(s, c, hit)...)
		actions = append(actions, a.tagActions(s, c, hit)...)
		actions = append(actions, a.localActions(s, c.id, name)...)
	}
	a.showRevisionMenu(e, actions...)
}

const (
	commitMessageStep = 18
	commitSubjectStep = 21
	inspectorBack     = 72 // where Back ends
	commitHashX       = 80
)

func (a *app) commitHashSpace(v *commitInspector) int {
	space := a.Width - 12 - commitHashX - hoverCopyWidth - 4
	if len(v.parents) > 1 {
		space -= 96
	}
	return space
}

// Show the whole hash if it fits. Otherwise keep its start, which is what
// people use, with an ellipsis if there is room for more than the short form.
func (a *app) commitHashLabel(v *commitInspector) string {
	space := a.commitHashSpace(v)
	if id := a.fitLabel(&a.small, v.id, space, ellipsisEnd); len(id) >= 7+len("…") {
		return id
	}
	return a.fitName(&a.small, v.id[:7], space)
}

// The heading lines up with the one over the comparison beside it. Its
// buttons fill it down to the line below.
func (a *app) inspectorButton(x, w, header int) box { return box{x, header, w, revisionBar - 1} }

// The hash and its copy icon are one button.
func (a *app) commitHashButton(v *commitInspector, header int) box {
	if v.loading != nil || v.id == "" || v.comparison != nil && v.comparison.branches() {
		return box{}
	}
	id := a.commitHashLabel(v)
	return a.inspectorButton(inspectorBack, commitHashX-inspectorBack+a.width(&a.small, id)+2+hoverCopyWidth, header)
}

// A merge picks a parent and a branch comparison picks its mode.
func (a *app) inspectorMenu(v *commitInspector, header int) (box, string) {
	label, left := "", inspectorBack
	switch {
	case v.loading != nil:
	case v.comparison != nil && v.comparison.branches():
		label = v.comparison.mode()
	case v.id != "" && len(v.parents) > 1:
		label, left = fmt.Sprintf("Parent %d", v.parent+1), a.Width-100
	}
	if label == "" {
		return box{}, ""
	}
	w := min(a.width(&a.small, label)+chevronWidth+20, a.Width-1-left)
	return a.inspectorButton(a.Width-1-w, w, header), label
}

// Whether the pointer is over something to press in the heading of a commit.
func (a *app) overInspectorHeading(x, y int) bool {
	v := a.inspection()
	if v == nil || a.sidebarCovered() || x < 0 || x >= a.Width-splitGrab {
		return false
	}
	s, _ := a.sidebarPanes()
	menu, _ := a.inspectorMenu(v, s.header)
	return a.inspectorButton(0, inspectorBack, s.header).has(x, y) || menu.has(x, y) || a.commitHashButton(v, s.header).has(x, y)
}

// Match the commit card: the hash takes its lane's color, and the copy icon
// shows on hover.
func (a *app) drawCommitHash(v *commitInspector, b box, over bool) {
	if over {
		a.fillBox(b, a.toolHover())
	}
	id := a.commitHashLabel(v)
	a.note(commitHashX, b.y+revisionBar/2+4, id, a.hashColor(v.id))
	icon, color := iconDuplicate, a.toolInk(over, false)
	if !v.copiedUntil.IsZero() {
		icon, color = iconCheck, a.green
	} else if !over {
		return
	}
	a.icon(icon, b.x+b.w-hoverCopyWidth/2, b.y+revisionBar/2, color)
}

func (a *app) copyCommitHash(v *commitInspector) {
	if !copyText(v.id) {
		a.message("Could not copy commit ID")
		return
	}
	v.copiedUntil = time.Now().Add(time.Second)
	a.paint = true
}

func (a *app) tickInspector(v *commitInspector, now time.Time) {
	if v == nil {
		return
	}
	a.tickMessage(&v.picked, now)
	if !v.copiedUntil.IsZero() && !now.Before(v.copiedUntil) {
		v.copiedUntil = time.Time{}
		a.paint = true
	}
}

type bylineLayout struct {
	name, stamp     string
	x               int
	buttonX, stampX int
	dateX           int // the author's side of the row ends here
}

// Keep the author beside the avatar and the date at the right, as in the
// commit card. A narrow sidebar gives up the name before the date.
func (a *app) bylineLayout(v *commitInspector, s scrollList) bylineLayout {
	right := a.Width - 12
	if track := a.sidebarTrack(s); track.w > 0 {
		right = track.x - 11
	}
	l := bylineLayout{x: 11, dateX: a.Width}
	if v.identity != nil && v.id != "" && a.prefs.GitAvatars != avatarOff {
		l.x += clamp(s.stride-4, 10, avatarSize)&^1 + 5
	}
	l.buttonX = l.x
	room := 0
	if v.fieldText(authorField) != "" {
		room = fieldCopyWidth
	}
	if v.when != 0 {
		date := localDateTime(v.when)
		fit := func(room int) int {
			l.stamp = a.fitName(&a.small, date, room)
			l.stampX = right - a.width(&a.small, l.stamp)
			return l.stampX - hintClockWidth - 8
		}
		space := right - l.x - hintClockWidth
		end := fit(space)
		if end-l.x < 24+room {
			// The button takes the start of the date only while it shows.
			// Keep its place on the author's side, so it can be reached.
			l.dateX = l.x + room
			copied := v.picked.field == authorField && !v.picked.copied.IsZero()
			if room > 0 && (copied || a.sidebarHover() && a.mx < l.dateX && a.overByline(a.mx, a.my)) {
				fit(space - room)
			}
			return l
		}
		l.dateX = l.stampX - hintClockWidth
		right = end
	}
	l.name = a.fitName(&a.small, v.byline, right-l.x-room)
	l.buttonX = l.x + a.width(&a.small, l.name) + 2
	return l
}

func (a *app) drawCommitByline(v *commitInspector, s scrollList, mid int) {
	l := a.bylineLayout(v, s)
	m := &v.picked
	part := func(x int, label, text string, start int, color ink) {
		if a.showsSelection(m) && m.hi() > start && m.lo() < start+len(text) {
			lo, hi := max(0, m.lo()-start), min(len(text), m.hi()-start)
			left := a.width(&a.small, label[:fittedOffset(label, text, lo, false)])
			right := a.width(&a.small, label[:fittedOffset(label, text, hi, true)])
			a.fill(x+left, mid-9, right-left, 18, a.selection)
		}
		a.note(x, mid+4, label, color)
	}
	name, date := v.bylineStarts()
	if l.stamp != "" {
		part(l.stampX, l.stamp, localDateTime(v.when), date, a.muted)
		a.clock(l.stampX-hintClockWidth+7, mid, m.field == dateField && !m.copied.IsZero())
	}
	if l.name != "" {
		part(l.x, l.name, v.byline, name, a.dim)
	}
}

func (a *app) drawInspector(v *commitInspector, s scrollList) {
	s.bound()
	a.fill(0, s.header, a.Width-1, revisionBar, a.top)
	a.fill(0, s.header+revisionBar-1, a.Width-1, 1, a.border)
	button := func(b box) bool {
		over := b.has(a.mx, a.my) && a.sidebarHover()
		if over {
			a.fillBox(b, a.toolHover())
		}
		return over
	}
	mid := s.header + revisionBar/2
	tint := a.toolInk(button(a.inspectorButton(0, inspectorBack, s.header)), false)
	a.icon(iconBack, 18, mid, tint)
	a.note(32, mid+4, "Back", tint)
	if b := a.commitHashButton(v, s.header); b.w > 0 {
		a.drawCommitHash(v, b, b.has(a.mx, a.my) && a.sidebarHover())
	}
	if b, label := a.inspectorMenu(v, s.header); b.w > 0 {
		a.toolText(b, label, true, a.toolInk(button(b), false))
	}
	if v.loading != nil {
		return
	}
	a.clip = box{0, s.top(), a.Width - 1, s.height}
	track := a.sidebarTrack(s)
	hover := a.rowHover() && a.my >= s.top() && a.my < s.top()+s.height
	onTrack := hover && track.has(a.mx, a.my)
	if track.w > 0 {
		a.clip.w = track.x
	}
	a.shiftY = s.shift(a.scale)
	for i, line := range v.lines {
		face, color := a.messageFace(v, i), a.dim
		if i < v.subjectLines {
			color = a.fg
		}
		baseline := s.origin() + v.messageLine(i)
		if baseline > s.top()-commitMessageStep && baseline < s.top()+s.height+commitMessageStep {
			a.drawMessageSelection(v, i, s.origin()+v.messageTop(i))
			a.label(face, 12, baseline, line, color)
		}
	}
	for i := max(v.messageRows, s.index(s.top()-1)); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y >= s.top()+s.height {
			break
		}
		mid := y + s.stride/2
		switch {
		case i == v.messageRows:
			if who := v.identity; who != nil {
				a.drawAvatar(11, mid, s.stride, who.name, who.email, v.id)
			}
			a.drawCommitByline(v, s, mid)
		case i == v.messageRows+1:
			a.fill(12, y, a.Width-24, 1, a.border)
			color := a.dim
			if v.selected < 0 || hover && !onTrack && a.overFilesLabel(a.mx, a.my) {
				color = a.fg
			}
			a.label(&a.caption, 12, mid+5, v.filesLabel(), color)
			if steps := a.fileSteps(v, s); steps.w > 0 {
				for i, symbol := range []symbol{iconUp, iconDown} {
					b := box{steps.x + i*steps.w/2, steps.y, steps.w / 2, steps.h}
					a.toolIcon(b, symbol, hover && b.has(a.mx, a.my), false)
				}
			}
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
	a.drawFieldButtons(v, s)
	a.shiftY = scrollShift{}
	a.clip.w = a.Width - 1
	a.drawScrollbar(s, a.Width, a.drag == "sideScroll" || onTrack)
	a.full()
}

// The baseline of a message line. The subject is a little larger.
func (v *commitInspector) messageLine(i int) int {
	return 18 + i*commitMessageStep + min(i, v.subjectLines)*(commitSubjectStep-commitMessageStep)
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
		v.lines, v.starts = nil, nil
		start := 0
		for i, line := range strings.Split(v.message, "\n") {
			face := &a.small
			if i == 0 {
				face = &a.ui
			}
			for {
				part, rest := a.commitLine(line, a.Width-50, face)
				v.lines, v.starts = append(v.lines, part), append(v.starts, start)
				if rest == "" {
					start += len(line) + 1
					break
				}
				start += len(line) - len(rest)
				line = rest
			}
			if i == 0 {
				v.subjectLines = len(v.lines)
			}
		}
	}
	s.stride, s.inset = max(24, a.fieldLine()+1), revisionBar
	v.messageRows = 0
	if len(v.lines) > 0 {
		v.messageRows = (v.messageLine(len(v.lines)) - 10 + s.stride - 1) / s.stride
	}
	s.pos, s.count = &v.row, v.fileRow(len(v.paths))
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
		if e.x < inspectorBack {
			a.leaveInspection()
			return
		}
		menu, _ := a.inspectorMenu(v, s.header)
		if !menu.has(e.x, e.y) {
			if a.commitHashButton(v, s.header).has(e.x, e.y) {
				a.copyCommitHash(v)
			}
			return
		}
		if v.comparison != nil && v.comparison.branches() {
			a.comparisonPicker(v)
		} else {
			list := make([]menuAction, len(v.parents))
			for i, id := range v.parents {
				i := i
				list[i] = a.refAction(a.syncUI.snap, iconCommit, "Parent %s · %s", func() {
					if a.inspection() == v {
						a.inspectCommit(v.id, i, "", 0)
					}
				}, plain(strconv.Itoa(i+1)), id)
			}
			a.syncMenu(choice(iconCompare, "Compare with parent", nil), list...)
		}
		return
	}
	if a.overFileSteps(e.x, e.y) {
		a.focus = "tree"
		b := a.fileSteps(v, s)
		a.stepChangedFile(e.x < b.x+b.w/2)
		return
	}
	if a.overFilesLabel(e.x, e.y) {
		a.returnToOverview(v)
		a.focus = "tree"
		return
	}
	if f := a.fieldButtonAt(e.x, e.y); f != noField {
		a.focus = "tree" // keep a habitual Ctrl+C from replacing the copy
		a.copyField(v, f)
		return
	}
	if a.overMessage(e.x, e.y) || a.overByline(e.x, e.y) {
		a.pressMessage(v, e)
		return
	}
	i := s.index(e.y) - v.fileRow(0)
	if i >= 0 && i < len(v.paths) {
		a.focus = "tree"
		if i != v.selected {
			a.inspectFile(v, i)
		}
		if e.clicks == 2 {
			a.keepDiff()
		}
	}
}
