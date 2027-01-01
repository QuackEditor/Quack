package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"
)

// The historical document never enters the session. The real tab retains
// its draft, undo stack, and ordinary editor position while browsing.
type revisionPreview struct {
	server                *remoteServer
	historical            bool
	scrollMarks           mapMarks
	wrap                  *wrapLayout
	commit                historyCommit
	returnTo              *tab
	caret                 int       // draft line to locate on the first comparison
	old, draft            *document // right side can also be a read-only snapshot
	picked                *gitSelection
	working               bool // compare the index with a live draft in Git Changes
	leftTitle, rightTitle string
	leftPath, rightPath   string
	snapshot              *tree
	split, right          bool
	row                   position
	hunks                 []gitHunk
	comparedLines         int
	*revisionAlignment
	open    *gitHunk
	cancel  context.CancelFunc
	result  <-chan revisionResult
	due     time.Time
	labelAt time.Time
	restore bool
	problem string
}

type revisionResult struct {
	next  *document
	old   *document
	hunks []gitHunk
	err   error
}

func (a *app) paneName(d *document) string {
	if p := a.revision; p != nil {
		if d == p.old {
			return p.leftPath
		}
		if d == p.draft {
			return p.rightPath
		}
	}
	return a.activeName()
}

func (a *app) closeRevision() {
	if p := a.revision; p != nil {
		if p.cancel != nil {
			p.cancel()
		}
		a.cancelScan()
		a.stopScroll()
		a.target = nil
		a.drag = ""
		a.keys.resetFocus()
		if p.working && p.draft != nil {
			p.draft.row = p.draftPosition()
		}
		a.revision = nil
		a.bindEditor()
		if a.dialog == "restoreRevision" || a.findFocused() || a.gotoOpen() {
			a.dialog, a.focus = "", "code"
		}
		a.paint = true
	}
}

// An explicit exit returns to the tab that was active before browsing.
// Switching tabs or refreshing history must never redirect focus.
func (a *app) exitHistory() {
	if a.syncUI.editor != nil {
		a.closePreview()
		return
	}
	if a.inspection() != nil {
		a.leaveInspection()
		return
	}
	if a.revision != nil && a.revision.working {
		a.closeGitView()
		return
	}
	if a.review != nil {
		a.closeReview()
		a.focus = "tree"
		return
	}
	a.exitHistoryList()
}

// Closing the sidebar list is independent of which editor preview has focus.
func (a *app) exitHistoryList() {
	p := a.revision
	a.closeHistory()
	a.focus = "code"
	if p != nil && p.returnTo != nil {
		if i := slices.Index(a.Tabs, p.returnTo); i >= 0 {
			a.activate(i)
		}
	}
}

func (a *app) previewRevision(c historyCommit, restore bool) {
	a.openRevision(c, restore, false)
}
func (a *app) openRevision(c historyCommit, restore, historical bool) {
	name := a.history.file
	if c.file == nil || c.file.blob == "" && (!historical || c.file.before == "") {
		a.closeRevision()
		a.message("No regular file at this revision")
		return
	}
	var prior *tab
	if a.activeName() != name || a.session.doc() == nil {
		prior = a.current()
		count := len(a.Tabs)
		a.openMode(name, false)
		if len(a.Tabs) > count {
			a.current().Preview = true
		}
	}
	d := a.session.doc()
	if d == nil || a.activeName() != name {
		return
	}
	if !historical && (d.binary() || d.root.len() > maxDiffBytes) {
		a.message("Choose a text file up to 32 MiB")
		return
	}
	a.blurFind()
	if a.gotoOpen() {
		a.dialogAction(dismissPanel)
	}
	a.closeHunk()
	a.endComparison()
	a.changes.stop()
	a.changes = diffTracker{}
	p := &revisionPreview{server: a.history.server, historical: historical, commit: c, draft: d, row: d.row, restore: restore, returnTo: prior, labelAt: gitProgressDeadline(),
		split: !a.prefs.GitGutter, leftPath: c.file.path, rightPath: name, leftTitle: c.id[:7] + " · Read-only", rightTitle: "Current draft"}
	if d.src.ready == nil {
		p.caret = d.root.prefix(d.main().Head).lines
	}
	if c.file.local {
		p.leftTitle = time.Unix(c.when, 0).Format("02 Jan 15:04:05") + " · Read-only"
	}
	if historical {
		p.rightTitle, p.rightPath = p.leftTitle, c.file.path
		p.leftTitle = "Previous version"
		if c.file.beforeCommit != "" {
			p.leftTitle = c.file.beforeCommit[:7] + " · Read-only"
		} else if c.file.before == "" {
			p.leftTitle = "Empty file"
		}
		if c.file.event == timelineDelete {
			p.rightTitle = "Deleted"
		}
		if c.file.from != "" {
			p.leftPath = c.file.from
		}
	}
	if prev := a.revision; prev != nil {
		p.split = prev.split
		p.row = prev.draftPosition()
		p.returnTo = prev.returnTo
		if prev.old == nil {
			p.caret = prev.caret
		} else if !prev.right {
			line := prev.old.root.prefix(prev.old.main().Head).lines
			p.caret = prev.rightRows.source(prev.leftRows.view(line))
		}
	}
	a.closeRevision()
	a.cancelScan()
	a.stopScroll()
	a.revision = p
	a.hold.wait(p.labelAt)
	a.focus = "code"
	a.paint = true
	if d.src.ready == nil {
		p.start(a.revisionRoot())
	}
}

func readRevision(ctx context.Context, root, blob string) (*document, error) {
	data, err := previewBlob(ctx, root, blob)
	if err != nil {
		if err == errPreviewLarge {
			return nil, err
		}
		return nil, errors.New("Revision unavailable")
	}
	return revisionDocument(data)
}

func revisionDocument(data []byte) (*document, error) {
	if binarySample(data, false) {
		return nil, errors.New("Cannot preview a binary revision")
	}
	skip := bomSize(data)
	data = data[skip:]
	s := inserted(data)
	s.skip = skip
	d := sourceDocument(s, "", nil)
	d.readOnly = true
	return d, nil
}

func (p *revisionPreview) start(root string) {
	// Recomparisons start after the typing debounce. Initial loads already
	// have a deadline that includes waiting for the draft's line index.
	if p.old != nil {
		p.labelAt = gitProgressDeadline()
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan revisionResult, 1)
	p.cancel, p.result, p.due = cancel, ch, time.Time{}
	current, old, file := p.draft.root, p.old, p.commit.file
	historical := p.historical
	p.snapshot = current
	go func() {
		r := revisionResult{old: old}
		if r.old == nil {
			load := func(blob string) (*document, error) {
				if blob == "" {
					return revisionDocument(nil)
				}
				if !file.local || file.beforeCommit != "" && blob == file.before {
					if p.server == nil {
						return readRevision(ctx, root, blob)
					}
					data, err := p.server.revisionData(ctx, root, blob)
					if err != nil {
						return nil, err
					}
					return revisionDocument(data)
				}
				data, err := readSnapshot(blob)
				if err != nil {
					return nil, err
				}
				return revisionDocument(data)
			}
			if historical {
				r.old, r.err = load(file.before)
				if r.err == nil {
					// Keep the pre-deletion blob for Compare with Current.
					after := file.blob
					if file.event == timelineDelete {
						after = ""
					}
					r.next, r.err = load(after)
				}
				if r.err == nil {
					current = r.next.root
				} else {
					r.old = nil
				}
			} else {
				r.old, r.err = load(file.blob)
			}
		}
		if r.err == nil {
			var diff gitDiff
			diff, r.err = compareLines(ctx, r.old.src.memory, current)
			r.hunks = diff.hunks
		}
		ch <- r
	}()
}

func (p *revisionPreview) busy() bool {
	return p != nil && (p.old == nil || p.result != nil || !p.due.IsZero())
}

func (a *app) pollRevision(now time.Time) {
	p := a.revision
	if p.draft.readOnly {
		return
	}
	if a.session.doc() != p.draft || a.history == nil || a.history.file != a.activeName() {
		a.closeRevision()
		return
	}
	// A newly opened tab can still be building its line index. Start the
	// comparison as soon as the editor installs the complete tree.
	if p.old == nil && p.result == nil {
		if p.draft.src.ready != nil {
			return
		}
		p.caret = p.draft.root.prefix(p.draft.main().Head).lines
		p.start(a.revisionRoot())
	}
	if p.snapshot != p.draft.root {
		if p.cancel != nil {
			p.cancel()
		}
		if p.old == nil || p.restore {
			a.closeRevision()
			a.message(errChangeMoved.Error())
			return
		}
		p.result, p.cancel = nil, nil
		p.snapshot = p.draft.root
		p.due = now.Add(150 * time.Millisecond)
		p.problem = ""
		a.paint = true
	}
	if !p.due.IsZero() && !now.Before(p.due) {
		p.start(a.revisionRoot())
	}
	select {
	case r := <-p.result:
		p.cancel()
		p.result, p.cancel = nil, nil
		a.paint = true
		if r.old == nil {
			a.closeRevision()
			a.notify(iconWarning, r.err.Error())
			return
		}
		if r.next != nil {
			p.draft, p.snapshot = r.next, r.next.root
			p.caret, p.row = 0, 0
			if len(r.hunks) > 0 {
				p.caret = r.hunks[0].line
				p.row = position(max(0, p.caret-3))
			}
			p.right = p.split
			p.draft.set(point(p.draft.root.start(p.caret)))
		}
		p.install(r)
		a.bindEditor()
		if r.err != nil {
			p.problem = r.err.Error()
			a.notify(iconWarning, p.problem)
			p.restore = false
		}
		if p.restore {
			p.restore = false
			if a.dialog == "" && !a.popupOpen() && a.settings == nil {
				a.dialog, a.focus, a.closeFocus = "restoreRevision", "dialog", closeSave
			}
		}
	default:
	}
}

func (a *app) revisionCurrent(p *revisionPreview) bool {
	if p != a.revision || p.busy() || p.old == nil || p.problem != "" || p.snapshot != p.draft.root ||
		a.session.doc() != p.draft || a.history == nil || a.history.file != a.activeName() || a.history.head != a.git.head {
		return false
	}
	if a.remoteFor(a.activeName()) != nil {
		return a.prefs.TimelineSSH && p.commit.file.local
	}
	info, err := os.Lstat(p.draft.path)
	return err == nil && info.Mode().IsRegular() && sameFile(p.draft.disk, info)
}

// A whole-file restore always asks before replacing the draft and saving.
// The index, other tabs and the checked-out branch never participate.
func (a *app) confirmRevision(accept bool) {
	a.dialog, a.focus = "", "code"
	p := a.revision
	if !accept || p == nil {
		return
	}
	d, t := p.draft, a.current()
	if a.saving != nil || a.moving != nil || a.gitJob != nil || a.trash != nil || len(d.conflict) > 0 {
		a.notify(iconWarning, "Finish the current operation or resolve conflicts before restoring")
		return
	}
	if !a.revisionCurrent(p) {
		a.notify(iconWarning, errChangeMoved.Error())
		return
	}
	a.closeRevision()
	if len(p.hunks) > 0 || p.old.bom != d.bom {
		d.apply([]change{{0, d.root.len(), string(p.old.src.memory)}}, false)
		d.bom = p.old.bom
		d.set(point(0))
		a.editDone()
	}
	if a.queueSave(t, nil, saveRestore) {
		a.saving.labelAt = gitProgressDeadline()
	}
}

func (a *app) restoreRevisionChange(p *revisionPreview, h *gitHunk) {
	if !a.revisionCurrent(p) || p.hunkAt(p.changeRow(h)) != h {
		a.message(errChangeMoved.Error())
		return
	}
	d, old := p.draft, p.old.root
	start, end := d.root.start(h.line), d.root.start(h.line+h.added)
	text := old.read(old.start(h.old), old.start(h.old+h.removed))
	if !p.split {
		p.toggleSplit()
	}
	p.right = true
	a.focus = "code"
	d.apply([]change{{start, end, string(text)}}, false)
	d.set(point(start))
	a.editDone()
}

func (a *app) revisionRoot() string {
	if a.history != nil && a.workspace != nil {
		root, _, _, _ := a.fileTarget(a.history.file)
		return root
	}
	return a.root
}
