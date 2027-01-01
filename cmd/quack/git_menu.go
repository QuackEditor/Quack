package main

import "strings"

var openWorkingFile = treeAction{"openWorking", "Open Working File in Tab", iconFile}

// Staged rows cover the whole repository, even when only a subfolder is open.
func (g *gitStatus) workingFile(item entry) string {
	name := item.name
	if item.staged {
		var ok bool
		name, ok = strings.CutPrefix(name, g.prefix)
		if !ok {
			return ""
		}
	}
	m := g.paths[name]
	if m.work == gitDeleted || m.kind == gitDeleted && !m.unstaged || m.indexMode == "160000" {
		return ""
	}
	return name
}

// Keep the snapshot the menu was opened on. An external Git operation
// must invalidate the request, never silently retarget it to another row.
func (a *app) gitMenu(e event, item entry, sel *gitSelection, label string) {
	m := &treeMenu{x: e.x, y: e.y, selected: -1, item: item}
	if sel == nil {
		m.working = a.git.workingFile(item)
	}
	if item.staged || a.git.paths[item.name].kind != gitConflict {
		m.git = &stageRequest{status: a.git.gitStatus, item: item, selection: sel}
	}
	m.gitOnly = item.staged || sel != nil || a.git.paths[item.name].work == gitDeleted
	m.discard = sel == nil && a.git.canDiscard(item)
	m.gitLabel = label
	a.treeMenu = m
	a.paint = true
}

func (r *stageRequest) action(label string) treeAction {
	verb, icon := "Stage", iconPlus
	if r.item.staged {
		verb, icon = "Unstage", iconMinus
	}
	if label == "" {
		label = "File"
		if r.selection != nil {
			label = "Selection"
		}
	}
	return treeAction{"git", verb + " " + label, icon}
}

func (a *app) stageEditorMenu(m *treeMenu) {
	if a.changesRepo() != nil {
		return
	}
	if a.gitView != nil && a.revision != nil && (a.review != nil || a.revision.working) {
		p := a.revision
		if !a.liveComparison(p) {
			return
		}
		item := entry{name: a.activeName()}
		if a.review != nil {
			item = a.review.item
		}
		sel := newGitSelection()
		for _, c := range m.doc.carets {
			if c.empty() {
				continue
			}
			lo, hi := m.doc.root.touchedLines(c)
			for i := lo; i <= hi; i++ {
				if p.hunkAt(p.gaps(p.right).view(i)) != nil {
					sel.side(p.right)[i] = true
				}
			}
		}
		if len(sel.removed)+len(sel.added) > 0 {
			m.preview = p
			m.git = &stageRequest{status: a.git.gitStatus, item: item, selection: sel, expected: p.hunks}
		}
		return
	}
	if a.gitView == nil || a.comparison != nil || m.doc.binary() {
		return
	}
	name := a.activeName()
	if kind := a.git.mark(name).kind; kind == gitIgnored || kind == gitConflict {
		return
	}
	sel := newGitSelection()
	for _, c := range m.doc.carets {
		if c.empty() {
			continue
		}
		lo, hi := m.doc.root.touchedLines(c)
		for i := lo; i <= hi; i++ {
			sel.added[i] = true
		}
	}
	if len(sel.added) == 0 {
		return
	}
	m.git = &stageRequest{status: a.git.gitStatus, item: entry{name: name}, selection: sel}
}

// Drag over virtual rows without moving the caret in the working file.
// A drag can cross from deleted rows into the added lines below them.
func (a *app) diffMouse(e event) bool {
	g := &a.changes
	if a.gitView == nil || a.comparison != nil || a.review != nil || a.revision != nil || a.doc() == nil || g.name != a.activeName() || a.drag != "" && a.drag != "diffSelect" {
		return false
	}
	if g.snapshot != a.doc().root || g.result != nil || !g.due.IsZero() || g.diffKey != a.diffKey() {
		return false
	}
	h := g.open
	if h != nil && a.drag == "diffSelect" {
		if e.kind == evUp {
			a.drag = ""
		}
		if e.kind == evMouse {
			s := a.editorList()
			g.pick.head = clamp(a.baseRow(s.index(e.y)), h.line+1, h.line+h.removed+h.added)
			a.revealRow(s, a.visualRow(g.pick.head), 0)
			a.paint = true
		}
		return e.kind != evWheel
	}
	if e.kind != evDown || e.x <= a.Width+splitGrab || e.x >= a.codeRight() || e.y < a.barHeight() || e.y >= a.editorBottom() {
		return false
	}
	item := entry{name: g.name}
	hit, virtual := a.gutterPress(e)
	row := a.baseRow(a.editorList().index(e.y))
	if e.button == 3 && hit != nil && hit.added == 0 && hit.removed > 0 {
		sel := newGitSelection()
		for i := 0; i < hit.removed; i++ {
			sel.removed[hit.old+i] = true
		}
		a.gitMenu(e, item, sel, "Deletion")
		return true
	}
	if h == nil {
		return false
	}
	red := virtual && hit == nil
	if e.button == 1 && e.ctrl && row > h.line && row <= h.line+h.removed+h.added {
		g.pick.toggle(row)
		a.paint = true
		return true
	}
	selected := g.pick.selected(row)
	if !red && !(e.button == 3 && selected) {
		g.pick = diffPick{anchor: -1, head: -1}
		return false
	}
	if !selected || e.button != 3 {
		g.pick = diffPick{anchor: row, head: row}
	}
	a.paint = true
	if e.button == 1 {
		a.focus = "tree"
		a.drag = "diffSelect"
		return true
	}
	if e.button == 3 {
		sel := newGitSelection()
		for i := h.line + 1; i <= h.line+h.removed+h.added; i++ {
			if !g.pick.selected(i) {
				continue
			}
			n := i - h.line - 1
			if n < h.removed {
				sel.removed[h.old+n] = true
			} else {
				sel.added[h.line+n-h.removed] = true
			}
		}
		a.gitMenu(e, item, sel, "")
	}
	return true
}

// A drag selects a range. Ctrl-click can combine nonadjacent red and
// green lines from a replacement without selecting the rows in between.
type diffPick struct {
	anchor, head int
	extra        map[int]bool
}

func (p *diffPick) selected(i int) bool {
	return p.extra[i] || p.head >= 0 && i >= min(p.anchor, p.head) && i <= max(p.anchor, p.head)
}
func (p *diffPick) toggle(i int) {
	if p.extra == nil {
		p.extra = make(map[int]bool)
	}
	if p.head >= 0 {
		for n := min(p.anchor, p.head); n <= max(p.anchor, p.head); n++ {
			p.extra[n] = true
		}
	}
	p.anchor, p.head = -1, -1
	if p.extra[i] {
		delete(p.extra, i)
	} else {
		p.extra[i] = true
	}
}
