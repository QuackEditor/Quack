package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// The normal diff worker already follows the immutable working snapshot,
// including edits made between saves. Its hunks also drive the split view.
func (a *app) installWorking(old *document) {
	g, d := &a.changes, a.session.doc()
	if d == nil || d.root != g.snapshot || a.gitView == nil || a.review != nil {
		return
	}
	p := a.revision
	opening := p == nil
	if opening {
		p = &revisionPreview{working: true, split: true, right: true, draft: d, row: d.row, caret: d.root.prefix(d.main().Head).lines,
			leftPath: g.name, rightPath: g.name, leftTitle: "Staging area · " + g.name}
		a.revision = p
		a.stopScroll()
	}
	p.snapshot = d.root
	p.install(revisionResult{old: old, hunks: g.hunks})
	p.problem = g.endings
	// A fresh file can start hundreds of lines before its first change.
	// Leave selections, restored positions and live diff refreshes alone.
	if opening && a.focus == "tree" && d.row == 0 && len(d.carets) == 1 && d.main().empty() && len(p.hunks) > 0 {
		h := &p.hunks[0]
		p.row = position(max(0, p.changeRow(h)-3))
		if d.main() == point(0) {
			d.set(point(d.root.start(h.line)))
		}
	}
	a.bindEditor()
	a.paint = true
}

func (d *document) workingTitle() string {
	if d.dirty() {
		return "Unsaved draft"
	}
	return "Working tree"
}

func (a *app) workBar() bool {
	if a.zen || a.passive != nil {
		return false
	}
	if a.gitView == nil || a.revision != nil || a.review != nil || a.comparison != nil || !a.prefs.GitGutter {
		return false
	}
	d := a.doc()
	return d != nil && !d.binary() && (d.dirty() || a.git.mark(a.activeName()).unstaged)
}

func (a *app) drawWorkBar() {
	heading := a.beginPanelHeader(a.comparisonHeader())
	title := "Staging area → " + a.doc().workingTitle()
	space := a.diffViewBar().x - a.Width - 20
	label := a.changes.endings
	if label != "" {
		space -= a.width(&a.small, label) + 26
	}
	x := a.note(a.Width+revisionInset, heading.mid+4, a.fitName(&a.small, title, max(0, space)), a.blue)
	if label != "" && space >= 0 {
		a.endingBadge(x+14, heading.mid, label)
	}
	a.drawDiffViews()
	heading.finishWithClose()
}

func (a *app) liveComparison(p *revisionPreview) bool {
	if a.revision != p || p.snapshot != p.draft.root {
		return false
	}
	if p.working {
		g := &a.changes
		return g.snapshot == p.snapshot && g.result == nil && g.due.IsZero() && a.diffKey() == g.diffKey
	}
	if a.review == nil {
		return false
	}
	f, ok := a.reviewFile(a.review.item)
	return ok && f == a.review.file
}

func (s *gitSelection) side(right bool) map[int]bool {
	if right {
		return s.added
	}
	return s.removed
}

// Ctrl-click can combine both halves of a replacement, including a
// deletion on the left. Blank alignment rows never represent a source line.
func (a *app) pickGitLine(e event, p *revisionPreview) bool {
	if !a.liveComparison(p) {
		return false
	}
	visual := a.editorList().index(e.y)
	if a.handlers == &wrappedEditor && !a.wrapGrid().segment(visual, a.wrapSide()).valid {
		return true
	}
	row := a.baseRow(visual)
	gaps := p.gaps(p.right)
	line := gaps.source(row)
	if gaps.view(line) != row {
		return true
	}
	if p.picked != nil && e.button == 3 && p.picked.side(p.right)[line] {
		item := entry{name: a.activeName()}
		if a.review != nil {
			item = a.review.item
		}
		a.gitMenu(e, item, p.picked, "")
		a.treeMenu.preview = p
		a.treeMenu.git.expected = p.hunks
		return true
	}
	if e.button == 1 && e.ctrl && p.hunkAt(row) != nil {
		if p.picked == nil {
			p.picked = newGitSelection()
		}
		side := p.picked.side(p.right)
		if side[line] {
			delete(side, line)
		} else {
			side[line] = true
		}
		a.paint = true
		return true
	}
	p.picked = nil
	return false
}

func (a *app) changeMenu(e event, p *revisionPreview, h *gitHunk) {
	item := entry{name: a.activeName()}
	if a.review != nil {
		item = a.review.item
	}
	r := &stageRequest{item: item, status: a.git.gitStatus, selection: gitBlock(h), expected: p.hunks}
	valid := func() bool {
		if !a.liveComparison(p) || p.hunkAt(p.changeRow(h)) != h {
			a.message(errChangeMoved.Error())
			return false
		}
		return true
	}
	stage := r.action("This Change")
	actions := []menuAction{{icon: stage.icon, label: stage.label, run: func() {
		if valid() {
			a.startStage(r)
		}
	}}}
	if p.working {
		actions = append(actions, menuAction{icon: iconUndo, label: "Restore This Change", run: func() {
			if valid() {
				a.restoreWorking(p, h)
			}
		}})
	}
	a.showRevisionMenu(e, actions...)
}

// Restore only after verifying that the index blob still belongs to this
// draft. An untracked file has an empty left side and stays on disk.
func (a *app) restoreWorking(p *revisionPreview, h *gitHunk) {
	root, key, head := a.root, a.changes.diffKey, a.git.head
	disk, path := p.draft.disk, p.draft.path
	p.right = true
	a.focus = "code"
	a.gitScan(func(ctx context.Context) func() {
		info, err := os.Stat(path)
		status := readGitStatus(ctx, root, gitStatus{})
		mark := status.mark(key.name)
		valid := err == nil && sameFile(disk, info) && status.branch != "" && status.head == head && mark.kind != gitConflict && mark.kind != gitIgnored
		if key.base == "" {
			valid = valid && (mark.kind == gitUntracked || mark.kind == gitDeleted && mark.staged)
		} else {
			oid, err := gitObject(ctx, root, ":./"+filepath.ToSlash(key.name))
			if strings.Contains(key.base, ":") {
				valid = valid && err == nil && mark.kind == gitClean
			} else {
				valid = valid && err == nil && oid == key.base
			}
		}
		return func() {
			if !valid || !a.liveComparison(p) || p.hunkAt(p.changeRow(h)) != h {
				a.git.requested = true
				a.message(errChangeMoved.Error())
				return
			}
			d := p.draft
			text := p.old.root.read(p.old.root.start(h.old), p.old.root.start(h.old+h.removed))
			d.restoreLines(h, string(text))
			a.editDone()
		}
	})
}
