package main

import (
	"slices"
	"sort"
	"time"
)

// Tabs remain unique session objects. A group owns references, never a
// second file handle, draft, history, save job or language server document.
type editorGroups struct {
	root              *groupNode
	focus             *editorGroup
	maximized, single bool
	resize            *groupNode
	drag              *groupDrag
	animating         bool
	maps              []*editorGroup // representative view for each minimap texture
}

type groupNode struct {
	first, second *groupNode
	down          bool
	share         float64
	leaf          *editorGroup
	area, divider box
}

type editorGroup struct {
	diagnostics         diagnosticState
	tabs                []*tab
	selected            *tab
	area, add, maximize box
	hits                []tabArea
	row                 tabStrip
	atlas               int
	mapSlot             int
	reveal              bool
}

func (n *groupNode) each(f func(*editorGroup)) {
	if n.leaf != nil {
		f(n.leaf)
		return
	}
	n.first.each(f)
	n.second.each(f)
}

func (n *groupNode) node(g *editorGroup) *groupNode {
	if n.leaf == g {
		return n
	}
	if n.leaf != nil {
		return nil
	}
	if p := n.first.node(g); p != nil {
		return p
	}
	return n.second.node(g)
}

func (n *groupNode) prune() *groupNode {
	if n.leaf != nil {
		if len(n.leaf.tabs) == 0 {
			return nil
		}
		return n
	}
	n.first, n.second = n.first.prune(), n.second.prune()
	if n.first == nil {
		return n.second
	}
	if n.second == nil {
		return n.first
	}
	return n
}

func (gs *editorGroups) other(t *tab, skip *editorGroup) *editorGroup {
	var found *editorGroup
	gs.root.each(func(g *editorGroup) {
		if g != skip && found == nil && slices.Contains(g.tabs, t) {
			found = g
		}
	})
	return found
}

func (g *editorGroup) remove(t *tab) {
	i := slices.Index(g.tabs, t)
	if i < 0 {
		return
	}
	g.tabs = slices.Delete(g.tabs, i, i+1)
	if g.selected == t {
		g.selected = nil
		for _, u := range g.tabs {
			if g.selected == nil || u.Used > g.selected.Used {
				g.selected = u
			}
		}
		g.reveal = true
	}
}

// The most recently used view lives directly on the document, so a
// single-view file pays no copying cost. Only additional views are parked.
type editorView struct {
	Carets    []cursor
	Row, Col  position
	ASCII     bool     `json:",omitempty"`
	HexCols   int      `json:",omitempty"`
	Folds     *foldSet `json:",omitempty"`
	wrap      *wrapLayout
	index     cursorIndex
	movements cursorHistory
}

func (d *document) view() editorView {
	return editorView{d.carets, d.row, d.col, d.asciiColumn, d.hexCols, d.folds, d.wrap, d.cursorView, d.movements}
}

func (d *document) swapView(v *editorView) {
	old := d.view()
	d.carets, d.row, d.col, d.asciiColumn = v.Carets, v.Row, v.Col, v.ASCII
	if d.binary() && v.HexCols > 0 {
		d.hexCols = v.HexCols
	}
	d.folds = v.Folds
	d.wrap, d.cursorView, d.movements = v.wrap, v.index, v.movements
	*v = old
}

func (t *tab) useView(g *editorGroup) {
	if t.owner == g {
		return
	}
	if v := t.parked[g]; v != nil {
		if t.doc == nil {
			old := &editorView{Carets: t.Carets, Row: t.Row, Col: t.Col, ASCII: t.ASCII, Folds: t.Folds}
			t.Folds = v.Folds
			if len(t.CursorDeltas) > 0 {
				old.Carets = unpackCursors(t.CursorDeltas)
			}
			t.Carets, t.Row, t.Col, t.ASCII, t.CursorDeltas = v.Carets, v.Row, v.Col, v.ASCII, nil
			if t.Binary && v.HexCols > 0 {
				t.Row *= position(v.HexCols) / hexRowSize
			}
			v = old
		} else {
			t.doc.swapView(v)
			t.doc.lastType = time.Time{}
			t.doc.snippet = nil
			t.doc.autoPair = 0
		}
		delete(t.parked, g)
		t.parked[t.owner] = v
	}
	t.owner = g
}

func (t *tab) cloneView(g *editorGroup) {
	d := t.doc
	v := d.view()
	v.Carets = slices.Clone(v.Carets)
	v.index, v.wrap, v.movements = cursorIndex{}, nil, cursorHistory{}
	if t.parked == nil {
		t.parked = make(map[*editorGroup]*editorView)
	}
	t.parked[g] = &v
	d.parked = t.parked
	t.Preview = false
}

// Carry inactive selections through the same sorted replacements as the
// live draft. Binary overwrites keep their byte offsets.
type viewEdit struct{ start, end, after int }

func (d *document) shiftViews(old, next *tree, edits []viewEdit) {
	if d.binary() || len(edits) == 0 {
		return
	}
	shift := func(p int) int {
		i := sort.Search(len(edits), func(i int) bool { return edits[i].start > p })
		if i == 0 {
			return p
		}
		e := edits[i-1]
		return e.after + max(0, p-e.end)
	}
	d.folds = shiftFoldView(d.folds, &d.row, old, next, edits)
	for _, v := range d.parked {
		v.Folds = shiftFoldView(v.Folds, &v.Row, old, next, edits)
		// Keep the first visible source line anchored when a sibling
		// inserts or deletes lines above it.
		if row := int(v.Row); row > 0 && row < old.lines() && old.lines() != next.lines() {
			v.Row += position(next.prefix(shift(old.start(row))).lines - row)
		}
		for i, c := range v.Carets {
			v.Carets[i] = cursor{shift(c.Anchor), shift(c.Head)}
		}
		v.index, v.movements = cursorIndex{}, cursorHistory{}
	}
}

func (s *session) joinGroups() {
	for _, t := range s.Tabs {
		t.owner, t.parked = nil, nil
		if t.doc != nil {
			t.doc.parked = nil
		}
	}
	s.groups = nil
}

func (s *session) pruneGroups() {
	gs := s.groups
	gs.root = gs.root.prune()
	if gs.root == nil || gs.root.leaf != nil {
		s.joinGroups()
		return
	}
	if gs.root.node(gs.focus) == nil {
		gs.focus = gs.root.firstGroup()
	}
}

func (n *groupNode) firstGroup() *editorGroup {
	for n.leaf == nil {
		n = n.first
	}
	return n.leaf
}

// Also reconcile tabs inserted or removed in bulk by project operations.
// New tabs go to the focused group. An already open file reveals its group.
func (s *session) syncGroups() {
	gs := s.groups
	if gs == nil {
		return
	}
	live := make(map[*tab]bool, len(s.Tabs))
	for _, t := range s.Tabs {
		live[t] = true
	}
	gs.root.each(func(g *editorGroup) {
		for i := len(g.tabs) - 1; i >= 0; i-- {
			t := g.tabs[i]
			if _, ok := live[t]; !ok {
				g.remove(t)
			} else {
				live[t] = false
			}
		}
	})
	for _, t := range s.Tabs {
		if live[t] {
			g := gs.focus
			at := slices.Index(g.tabs, g.selected) + 1
			g.tabs = slices.Insert(g.tabs, at, t)
			t.owner = g
		}
	}
	s.pruneGroups()
	if s.groups == nil {
		return
	}
	if t := s.current(); t != nil {
		if !slices.Contains(gs.focus.tabs, t) {
			gs.focus = gs.other(t, nil)
		}
		g := gs.focus
		if g.selected != t {
			g.selected, g.reveal = t, true
		}
		t.useView(g)
	}
}

func (a *app) groupChanged() {
	a.paint = true
	a.hold.end = 0
	a.tabRow = tabStrip{profile: a.tabRow.profile, follow: true}
	a.checkpoint = time.Now().Add(250 * time.Millisecond)
}

func (a *app) focusGroup(g *editorGroup, t *tab) {
	i := slices.Index(a.Tabs, t)
	if i < 0 {
		return
	}
	a.groups.focus = g
	g.reveal = true
	if t == a.current() {
		a.showTab(i)
	} else {
		a.activate(i)
	}
	a.groupChanged()
}

func (a *app) splitEditor(down bool) {
	t := a.current()
	if t == nil || t.doc == nil || t.page != nil || t.diff != nil || a.gitPreviewOpen() {
		return
	}
	a.beginGroups()
	gs := a.groups
	g := &editorGroup{tabs: []*tab{t}, selected: t, reveal: true}
	t.cloneView(g)
	gs.insert(gs.focus, g, down, false)
	a.focusGroup(g, t)
}

func (a *app) beginGroups() {
	t := a.current()
	if a.groups == nil {
		g := &editorGroup{selected: t, tabs: slices.Clone(a.Tabs), reveal: true}
		for _, u := range g.tabs {
			u.owner = g
		}
		a.groups = &editorGroups{root: &groupNode{leaf: g}, focus: g}
	}
}

func (gs *editorGroups) insert(target, g *editorGroup, down, before bool) {
	gs.splitNode(gs.root.node(target), g, down, before, .5)
}

func (gs *editorGroups) splitNode(n *groupNode, g *editorGroup, down, before bool, share float64) {
	old, next := new(groupNode), &groupNode{leaf: g}
	*old = *n
	if before {
		old, next = next, old
	}
	*n = groupNode{first: old, second: next, down: down, share: share}
	gs.maximized = false
}

// Closing a duplicate view must never close the underlying file, even
// when that file is dirty or a save is in flight.
func (a *app) closeView(t *tab) bool {
	if !a.detachView(t) {
		return false
	}
	next := a.groups.focus.selected
	a.pruneGroups()
	a.activate(slices.Index(a.Tabs, next))
	a.groupChanged()
	return true
}

func (a *app) detachView(t *tab) bool {
	gs := a.groups
	if gs == nil || len(t.parked) == 0 || !slices.Contains(gs.focus.tabs, t) {
		return false
	}
	g := gs.focus
	other := gs.other(t, g)
	if other == nil {
		return false
	}
	a.rememberClosedTab(t)
	if t.owner == g {
		t.useView(other)
	}
	delete(t.parked, g)
	g.remove(t)
	if g.selected == nil {
		gs.focus = other
	}
	return true
}

func (a *app) cycleGroup(step int, move bool) {
	gs := a.groups
	if gs == nil {
		return
	}
	var list []*editorGroup
	gs.root.each(func(g *editorGroup) { list = append(list, g) })
	next := list[(slices.Index(list, gs.focus)+len(list)+step)%len(list)]
	if move {
		a.moveGroupTab(gs.focus, next, a.current(), len(next.tabs))
	} else {
		a.focusGroup(next, next.selected)
	}
}

func (a *app) moveGroupTab(from, to *editorGroup, t *tab, at int) {
	i := slices.Index(from.tabs, t)
	if i < 0 {
		return
	}
	if from == to {
		moveSlot(from.tabs, i, at)
	} else {
		if j := slices.Index(to.tabs, t); j < 0 {
			to.tabs = slices.Insert(to.tabs, at, t)
			if v := t.parked[from]; v != nil {
				t.parked[to] = v
			} else {
				t.owner = to
			}
		} else {
			if at < len(to.tabs) {
				moveSlot(to.tabs, j, at)
			}
			if t.owner == from {
				t.useView(to)
			}
		}
		delete(t.parked, from)
		from.remove(t)
		if u := from.selected; u != nil && u.doc == nil && u.diff == nil && u.page == nil {
			a.loadTab(u)
		}
	}
	t.Preview = false
	a.groups.focus = to
	a.pruneGroups()
	if a.groups == nil {
		// Collapsing the last split keeps the destination row's order.
		if len(to.tabs) == len(a.Tabs) {
			active := a.current()
			a.Tabs = to.tabs
			a.Active = slices.Index(a.Tabs, active)
		}
		a.activate(slices.Index(a.Tabs, t))
		a.groupChanged()
		return
	}
	a.focusGroup(to, t)
}
