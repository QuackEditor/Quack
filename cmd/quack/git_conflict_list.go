package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Files that Git could not merge have a section of their own in the sidebar:
// above the branch panel, or at the top of Git Changes. Resolved files stay
// listed until the operation ends.
type conflictFile struct {
	name     string // relative to the repository, with native separators
	from     string // the original path of a file renamed on both sides
	note     string // for files that the merge view can't show
	blocks   int
	resolved bool
}

type conflictSection struct {
	files     []conflictFile
	root      string
	operation string
	row       position
}

// conflictRows marks the section among the sidebar panes.
const conflictRows = -2

const (
	conflictRowLimit = 7
	conflictPad      = 3
	conflictFooter   = 32
	maxConflictRead  = 4 << 20
)

func readConflictFiles(ctx context.Context, s syncSnapshot) ([]conflictFile, error) {
	entries, err := indexEntries(ctx, s.Root, true)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	groups := renameGroups(ctx, s, entries)
	drafts := map[string]*conflictDraft{}
	if r, err := loadSyncRecord(s.Root); err == nil && r != nil {
		for _, d := range r.Unfinished {
			drafts[d.Name] = d
		}
		if d := r.Conflict; d != nil {
			drafts[d.Name] = d
		}
	}
	seen := map[*renameConflict]bool{}
	var list []conflictFile
	for name, stages := range entries {
		f := conflictFile{name: name}
		if g := groups[name]; g != nil {
			if seen[g] {
				continue
			}
			seen[g] = true
			f.name, f.from, f.note = g.Left, g.Original, "renamed"
			list = append(list, f)
			continue
		}
		switch {
		case stages[2].id == "" || stages[3].id == "":
			f.note = "deleted"
			if stages[1].id == "" {
				f.note = "added"
			}
		case stages[2].mode == "160000" || stages[3].mode == "160000":
			f.note = "submodule"
		default:
			f.blocks, f.note = countConflicts(s.Root, name, drafts[name], stages)
		}
		list = append(list, f)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })
	return list, nil
}

// An unfinished result has the progress that the file on disk doesn't.
func countConflicts(root, name string, d *conflictDraft, stages conflictStages) (int, string) {
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConflictRead {
		return 0, ""
	}
	v, err := diskVersion(root, name)
	if err != nil {
		return 0, ""
	}
	if !v.text() {
		return 0, "binary"
	}
	if d != nil && d.Stage == "merge" && d.Signature == stages.signature() && d.Before.same(v) {
		v = d.Result
	}
	return len(mergeBlocks(string(v.Data), nil)), ""
}

// Files that are gone from the list have been resolved, here or with Git.
func (l *conflictSection) update(s syncSnapshot, files []conflictFile) bool {
	next := conflictSection{root: s.Root, operation: s.Operation, row: l.row}
	if s.Operation == "" || l.root != s.Root || l.operation != s.Operation {
		next.files = slices.Clone(files)
	} else {
		// Both lists are sorted by path. Keep newly resolved entries in
		// place without searching the entire new list for each old file.
		next.files = make([]conflictFile, 0, max(len(l.files), len(files)))
		for _, old := range l.files {
			for len(files) > 0 && files[0].name < old.name {
				next.files = append(next.files, files[0])
				files = files[1:]
			}
			if len(files) > 0 && files[0].name == old.name {
				continue
			}
			old.resolved, old.blocks = true, 0
			next.files = append(next.files, old)
		}
		next.files = append(next.files, files...)
	}
	if next.root == l.root && next.operation == l.operation && slices.Equal(next.files, l.files) {
		return false
	}
	*l = next
	return true
}

// Check off a file without waiting for Git, and find the next one to resolve.
// After the last one, start over.
func (l *conflictSection) resolve(name string) (next string) {
	at := slices.IndexFunc(l.files, func(f conflictFile) bool { return f.name == name })
	if at < 0 {
		return ""
	}
	l.files[at].resolved, l.files[at].blocks = true, 0
	for i := 1; i < len(l.files); i++ {
		if f := l.files[(at+i)%len(l.files)]; !f.resolved {
			return f.name
		}
	}
	return ""
}

func (l *conflictSection) left() int {
	n := 0
	for _, f := range l.files {
		if !f.resolved {
			n++
		}
	}
	return n
}

// Whether to keep reading the state of a merge or a similar operation.
func (a *app) followsConflicts() bool {
	return a.remote == nil && a.git.branch != "" && (a.git.conflicts || len(a.syncUI.conflicts.files) > 0 || a.syncUI.snap.Operation != "")
}

func (a *app) conflictsShown() bool {
	return a.followsConflicts() && a.settings == nil && a.sidebarResults() == nil &&
		(len(a.syncUI.conflicts.files) > 0 || a.syncUI.snap.Operation != "")
}

func (a *app) conflictHeight() int {
	if !a.conflictsShown() {
		return 0
	}
	h := gitHeaderHeight
	if n := len(a.syncUI.conflicts.files); n > 0 {
		row := a.searchRow()
		space := a.contentBottom() - row.y - row.h
		rows := clamp(space*2/5/a.sidebarStride(), 1, conflictRowLimit)
		h += min(n, rows)*a.sidebarStride() + 2*conflictPad
	}
	if a.syncUI.snap.Operation != "" {
		h += conflictFooter
	}
	return h
}

func (a *app) conflictsPanel() box {
	h := a.conflictHeight()
	if h == 0 {
		return box{}
	}
	row := a.searchRow()
	y := a.contentBottom() - a.graphPanelHeight() - h
	if a.gitView != nil {
		y = row.y + row.h
	}
	return box{0, y, a.Width, h}
}

func (a *app) conflictPane() sidebarPane {
	b, l := a.conflictsPanel(), &a.syncUI.conflicts
	if b.h == 0 {
		return sidebarPane{}
	}
	h := b.h - gitHeaderHeight
	if a.syncUI.snap.Operation != "" {
		h -= conflictFooter
	}
	s := scrollList{pos: &l.row, stride: a.sidebarStride(), header: b.y, inset: gitHeaderHeight, pad: conflictPad, height: h, count: len(l.files), motion: &a.sideMotion}
	return sidebarPane{s, conflictRows}
}

func (a *app) conflictMore() box {
	b := a.conflictsPanel()
	if b.h == 0 {
		return box{}
	}
	return box{a.Width - 28, b.y, 24, gitHeaderHeight}
}

// Continue and Abort, side by side.
func (a *app) conflictActions() (next, abort box) {
	b := a.conflictsPanel()
	if b.h == 0 || a.syncUI.snap.Operation == "" {
		return box{}, box{}
	}
	y, w := b.y+b.h-conflictFooter+4, a.Width-14
	side := min(w*2/5, a.width(&a.small, "Abort")+36)
	return box{7, y, w - side - 4, toolHeight + 1}, box{7 + w - side, y, side, toolHeight + 1}
}

func (a *app) conflictAt(x, y int) int {
	p := a.conflictPane()
	s := p.scrollList
	if s.pos == nil || x < 0 || x >= a.Width-splitGrab || y < s.top()+s.pad || y >= s.top()+s.height || a.sidebarTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

func (a *app) overConflicts(x, y int) bool {
	next, abort := a.conflictActions()
	return a.conflictAt(x, y) >= 0 || a.conflictMore().has(x, y) || next.has(x, y) || abort.has(x, y)
}

func (a *app) pressConflicts(e event) bool {
	b := a.conflictsPanel()
	if b.h == 0 || !b.has(e.x, e.y) {
		return false
	}
	a.paint = true
	if e.button != 1 {
		return true
	}
	if s := a.conflictPane().scrollList; a.sidebarTrack(s).has(e.x, e.y) {
		return false // the sidebar's scrollbars share their code
	}
	next, abort := a.conflictActions()
	switch {
	case a.conflictMore().has(e.x, e.y):
		a.whenSynced(func() { a.recoverMenu(a.syncUI.snap) })
	case next.has(e.x, e.y):
		a.whenSynced(func() { a.endOperation(false) })
	case abort.has(e.x, e.y):
		a.whenSynced(func() { a.endOperation(true) })
	default:
		if i := a.conflictAt(e.x, e.y); i >= 0 {
			f := a.syncUI.conflicts.files[i]
			if e.clicks == 2 && !f.resolved {
				a.keepMerge(f.name)
				break
			}
			a.syncUI.keep = ""
			a.openConflictRow(f)
			if e.clicks == 2 {
				a.keepPreview()
			}
		}
	}
	return true
}

func (a *app) openConflictRow(f conflictFile) {
	if f.resolved {
		if name, ok := strings.CutPrefix(f.name, a.git.prefix); ok {
			a.open(name)
		}
		return
	}
	a.openConflictFile(f.name)
}

func (a *app) openConflictFile(name string) {
	if c := a.syncUI.editor; c != nil && c.record.Conflict.Name == name {
		a.focus = "code"
		return
	}
	a.loadConflict(name, func() bool { return true })
}

func (a *app) loadConflict(name string, wanted func() bool) {
	a.whenSynced(func() {
		s := a.syncUI.snap
		if s.Root == "" || !wanted() {
			return
		}
		a.syncTask("Reading versions", func(ctx context.Context) (func(), error) {
			m, err := indexEntries(ctx, s.Root, true)
			if err != nil {
				return nil, err
			}
			if g := renameGroups(ctx, s, m)[name]; g != nil {
				return func() { a.chooseRename(s, g, m) }, nil
			}
			stages, ok := m[name]
			if !ok {
				return func() {
					a.syncUI.next = time.Time{}
					if i := a.findMergeTab(name); i >= 0 {
						a.removeTab(i, true)
					}
					a.message(name + " is already resolved")
				}, nil
			}
			d, err := readConflict(ctx, s, name, stages)
			return func() {
				if wanted() {
					a.openConflict(s, d)
				}
			}, err
		})
	})
}

// Finish or cancel the operation that caused the conflicts.
func (a *app) endOperation(abort bool) {
	s := a.syncUI.snap
	if s.Operation == "" || !a.leaveMerge() {
		return
	}
	r, ok := a.recoveryRecord(s)
	if !ok {
		return
	}
	if abort {
		a.syncConfirm(abortChoice(s), func() { a.finishIntegration(s, r, stepAbort) })
		return
	}
	if n := a.syncUI.conflicts.left(); n > 0 {
		a.message("Resolve " + plural(n, "file") + " before continuing")
		return
	}
	a.finishIntegration(s, r, stepContinue)
}

// A silent refresh can be running. Let it finish instead of ignoring a click.
func (a *app) whenSynced(fn func()) {
	if a.syncUI.busy == nil {
		fn()
		return
	}
	a.syncUI.then = fn
}

func (a *app) drawConflicts() {
	b := a.conflictsPanel()
	if b.h == 0 {
		return
	}
	u, p := &a.syncUI, a.conflictPane()
	l, s := &u.conflicts, p.scrollList
	left, total := l.left(), len(l.files)
	hover := a.sidebarHover()
	a.clip = b
	a.fillBox(b, a.pane)
	a.fill(0, b.y, b.w, gitHeaderHeight, a.top)
	mid := b.y + gitHeaderHeight/2
	tint := a.red
	if left == 0 {
		tint = a.gitNew
	}
	a.icon(iconMerge, 19, mid, tint)
	title, count := "Conflicts", strconv.Itoa(left)
	switch {
	case total == 0:
		title, count = u.snap.Operation+" in progress", ""
	case left == 0:
		title, count = "Conflicts resolved", ""
	case u.snap.Operation != "":
		title = u.snap.Operation + " conflicts"
	}
	if left > 0 && left < total {
		count += " of " + strconv.Itoa(total) + " left"
	}
	more := a.conflictMore()
	end := a.note(34, mid+4, a.fitName(&a.small, title, more.x-34-a.width(&a.small, count)-14), a.fg)
	a.note(end+10, mid+4, count, tint)
	a.toolIcon(more, iconDown, hover && more.has(a.mx, a.my), false)
	a.topLine(0, b.y, b.w, a.thumb)

	s.bound()
	if total > 0 {
		a.clip = box{0, s.top(), b.w, s.height}
		if track := a.sidebarTrack(s); track.w > 0 {
			a.clip.w = track.x
		}
		a.shiftY = s.shift(a.scale)
		over := -1
		if hover {
			over = a.conflictAt(a.mx, a.my)
		}
		for i := s.index(s.top() - 1); i < s.count; i++ {
			y := s.origin() + i*s.stride
			if y > s.top()+s.height {
				break
			}
			a.drawConflictRow(l.files[i], y, s.stride, i == over)
		}
		a.shiftY = scrollShift{}
		a.clip = b
		a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == p.scrollMode() || hover && a.sidebarTrack(s).has(a.mx, a.my))
	}
	if next, abort := a.conflictActions(); next.w > 0 {
		kind := primaryAction
		if left > 0 {
			kind = disabledAction
		}
		op := strings.ToLower(u.snap.Operation)
		a.panelButton(next, iconCheck, kind, false, "Continue "+op, "Continue")
		a.panelButton(abort, iconClose, plainAction, false, "Abort")
	}
	a.full()
}

// A raised button in the sidebar's Git panels. When it gets narrow, use a
// shorter label, then drop the icon.
func (a *app) panelButton(b box, icon symbol, kind actionKind, menu bool, labels ...string) {
	ink := a.actionFace(b, inlineRadius, kind, a.overSidebar(b), false)
	mid := b.y + b.h/2
	const arrow = 13
	room, lead := b.w-8, mergeButtonIcon
	if menu {
		room -= arrow
	}
	label := ""
	for _, name := range labels {
		if a.width(&a.small, name)+lead <= room {
			label = name
			break
		}
	}
	if label == "" {
		label, lead = a.fitName(&a.small, labels[len(labels)-1], room), 0
	}
	w := lead + a.width(&a.small, label)
	if menu {
		w += arrow
	}
	x := b.x + (b.w-w)/2
	if lead > 0 {
		a.icon(icon, x+6, mid, ink)
	}
	a.note(x+lead, mid+4, label, ink)
	if menu {
		a.icon(iconDown, x+w-4, mid, ink)
	}
}

// What a row says at its right edge. Without a label it has an icon.
func (a *app) conflictLabel(f conflictFile) (string, ink) {
	switch {
	case f.resolved:
		return "", a.gitNew
	case f.note == "deleted":
		return "D", a.red // as in the file tree
	case f.note != "":
		return f.note, a.gitChanged
	}
	if c := a.syncUI.editor; c != nil && c.view != nil && c.record.Conflict.Name == f.name {
		f.blocks = len(c.view.regions)
	}
	if f.blocks > 0 {
		return strconv.Itoa(f.blocks), a.red
	}
	return "", a.gitNew
}

func (a *app) drawConflictRow(f conflictFile, y, h int, over bool) {
	mid := y + h/2
	c := a.syncUI.editor
	if c != nil && c.record.Conflict.Name == f.name {
		a.fill(0, y, a.Width, h, a.active)
		a.fill(0, y, 2, h, a.blue)
	} else if over {
		a.fill(0, y, a.Width, h, a.hover)
	}
	right := a.Width - 12
	name, ink := filepath.Base(f.name), a.fg
	label, tint := a.conflictLabel(f)
	switch {
	case f.resolved:
		right -= 12
		a.icon(iconCheck, right+6, mid, tint)
		ink = a.dim
	case label == "":
		// No markers are left, but Git still waits for the file.
		right -= 12
		a.icon(iconDot, right+6, mid, tint)
	default:
		right -= a.width(&a.small, label)
		a.note(right, mid+4, label, tint)
	}
	right -= 8
	a.fileIcon(12, mid, f.name)
	x := 36
	name = a.fitName(&a.files, name, right-x)
	x = a.label(&a.files, x, mid+a.fileBaseline, name, ink) + 8
	folder := filepath.Dir(f.name)
	if f.from != "" {
		folder = "from " + filepath.Base(f.from)
	} else if folder == "." {
		folder = ""
	}
	if folder != "" && right-x > 24 {
		a.note(x, mid+4, a.fitLabel(&a.small, folder, right-x, ellipsisStart), a.muted)
	}
}
