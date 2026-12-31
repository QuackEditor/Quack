package main

import "slices"

// Keep only the position and split geometry in history, never a reference
// to a group, document, undo tree or discarded draft. The path follows
// first (0) and second (1) children from the root of the layout.
type closedView struct {
	Group     string
	Index     int
	ASCII     bool    `json:",omitempty"`
	HexCols   int     `json:",omitempty"`
	Share     float64 `json:",omitempty"`
	Down      bool    `json:",omitempty"`
	Remaining int     `json:",omitempty"`
}

func (n *groupNode) groupPath(g *editorGroup) (string, *groupNode) {
	if n.leaf != nil {
		return "", nil
	}
	if n.first.leaf == g {
		return "0", n
	}
	if n.second.leaf == g {
		return "1", n
	}
	if path, parent := n.first.groupPath(g); parent != nil {
		return "0" + path, parent
	}
	if path, parent := n.second.groupPath(g); parent != nil {
		return "1" + path, parent
	}
	return "", nil
}

func (a *app) rememberClosedTab(t *tab) {
	p := t.location()
	if gs := a.groups; gs != nil && t.diff == nil && p.name != "" {
		g := gs.focus
		if i := slices.Index(g.tabs, t); i >= 0 {
			path, parent := gs.root.groupPath(g)
			v := &closedView{Group: path, Index: i, ASCII: t.ASCII}
			// A background tab may have its live caret in another group.
			if parked := t.parked[g]; parked != nil {
				p.caret = parked.Carets[len(parked.Carets)-1]
				p.row, p.col = parked.Row, parked.Col
				v.ASCII, v.HexCols = parked.ASCII, parked.HexCols
			} else if t.doc != nil {
				v.ASCII, v.HexCols = t.doc.asciiColumn, t.doc.hexCols
			}
			if len(g.tabs) == 1 && parent != nil {
				v.Down, v.Share = parent.down, parent.share
				v.Remaining = gs.root.groupCount() - 1
			}
			p.view = v
		}
	}
	a.nav.closed.push(p)
}

func (n *groupNode) groupCount() int {
	if n.leaf != nil {
		return 1
	}
	return n.first.groupCount() + n.second.groupCount()
}

// Prefer the focused group's last close. A fallback from another group
// must never move the caret in a view that's still open here.
func (a *app) reopenIndex() int {
	list := a.nav.closed
	if len(list) == 0 || !a.grouped() {
		return len(list) - 1
	}
	g := a.groups.focus
	path, _ := a.groups.root.groupPath(g)
	fallback := -1
	for i := len(list) - 1; i >= 0; i-- {
		p := list[i]
		if p.view != nil && p.view.parent(a.groups) != nil {
			return i
		}
		if slices.ContainsFunc(g.tabs, func(t *tab) bool { return t.Name == p.name }) {
			continue
		}
		if p.view != nil && p.view.Group == path {
			return i
		}
		if fallback < 0 {
			fallback = i
		}
	}
	return fallback
}

// Attach the view before activation. Normal file opens use syncGroups to
// reveal an existing tab, which would otherwise switch to its other group.
func (a *app) reopenExisting(t *tab, v *closedView) bool {
	if !a.grouped() && (v == nil || v.Share == 0) {
		return true
	}
	if a.loadTab(t) != nil {
		return false
	}
	if v != nil {
		a.reopenGroup(v)
	}
	if a.grouped() {
		g := a.groups.focus
		if !slices.Contains(g.tabs, t) {
			at := slices.Index(g.tabs, g.selected) + 1
			if v != nil {
				at = clamp(v.Index, 0, len(g.tabs))
			}
			t.cloneView(g)
			g.tabs = slices.Insert(g.tabs, at, t)
		}
	}
	return true
}

// Closing the last tab pruned its parent split. Follow the saved path
// back to the surviving subtree. Focus may have moved to another copy
// of the file in an entirely different branch.
func (v *closedView) parent(gs *editorGroups) *groupNode {
	if v.Share <= 0 || v.Share >= 1 || v.Group == "" || gs.root.groupCount() != v.Remaining {
		return nil
	}
	n := gs.root
	for _, step := range v.Group[:len(v.Group)-1] {
		if n.leaf != nil {
			return nil
		}
		if step == '0' {
			n = n.first
		} else {
			n = n.second
		}
	}
	return n
}

func (a *app) reopenGroup(v *closedView) {
	if v.Share <= 0 || v.Share >= 1 || a.doc() == nil || a.zen || a.gitPreviewOpen() || a.workBar() {
		return
	}
	if a.groups == nil {
		if len(v.Group) != 1 || v.Remaining != 1 {
			return
		}
		a.beginGroups()
	}
	gs := a.groups
	if n := v.parent(gs); n != nil {
		gs.focus = &editorGroup{reveal: true}
		gs.splitNode(n, gs.focus, v.Down, v.Group[len(v.Group)-1] == '0', v.Share)
	}
}
