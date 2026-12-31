package main

import "slices"

// Indices refer to the filtered checkpoint, not the live tab array. Each
// tab already stores its last-used view. Only duplicates need extra data.
type savedGroup struct {
	First, Second          *savedGroup         `json:",omitempty"`
	Share                  float64             `json:",omitempty"`
	Down, Focus, Maximized bool                `json:",omitempty"`
	Tabs                   []int               `json:",omitempty"`
	Selected               int                 `json:",omitempty"`
	Views                  map[int]*editorView `json:",omitempty"`
}

func (s *session) saveGroups(tabs []*tab) *savedGroup {
	gs := s.groups
	if gs == nil {
		return nil
	}
	idx := make(map[*tab]int, len(tabs))
	for i, t := range tabs {
		idx[t] = i
	}
	var save func(*groupNode) *savedGroup
	save = func(n *groupNode) *savedGroup {
		g := n.leaf
		if g == nil {
			a, b := save(n.first), save(n.second)
			if a == nil {
				return b
			}
			if b == nil {
				return a
			}
			return &savedGroup{First: a, Second: b, Down: n.down, Share: n.share}
		}
		p := &savedGroup{Focus: g == gs.focus}
		for _, t := range g.tabs {
			i, ok := idx[t]
			if !ok {
				continue
			}
			if t == g.selected {
				p.Selected = len(p.Tabs)
			}
			p.Tabs = append(p.Tabs, i)
			if v := t.parked[g]; v != nil {
				if p.Views == nil {
					p.Views = make(map[int]*editorView)
				}
				p.Views[i] = v
			}
		}
		if len(p.Tabs) == 0 {
			return nil
		}
		return p
	}
	p := save(gs.root)
	if p == nil || p.First == nil {
		return nil
	}
	p.Maximized = gs.maximized
	return p
}

func (s *session) restoreGroups() {
	p := s.Groups
	if p == nil {
		return
	}
	s.Groups = nil
	gs := &editorGroups{maximized: p.Maximized}
	var load func(*savedGroup) *groupNode
	load = func(p *savedGroup) *groupNode {
		if p == nil {
			return nil
		}
		if p.First != nil || p.Second != nil {
			a, b := load(p.First), load(p.Second)
			if a == nil {
				return b
			}
			if b == nil {
				return a
			}
			return &groupNode{first: a, second: b, down: p.Down, share: max(.05, min(.95, p.Share))}
		}
		g := &editorGroup{reveal: true}
		for _, i := range p.Tabs {
			if i < 0 || i >= len(s.Tabs) {
				continue
			}
			t := s.Tabs[i]
			if slices.Contains(g.tabs, t) {
				continue
			}
			if v := p.Views[i]; v != nil && len(v.Carets) > 0 {
				if t.parked == nil {
					t.parked = make(map[*editorGroup]*editorView)
				}
				t.parked[g] = v
			} else if t.owner == nil {
				t.owner = g
			} else {
				continue
			}
			g.tabs = append(g.tabs, t)
		}
		if len(g.tabs) == 0 {
			return nil
		}
		g.selected = g.tabs[clamp(p.Selected, 0, len(g.tabs)-1)]
		if p.Focus {
			gs.focus = g
		}
		return &groupNode{leaf: g}
	}
	gs.root = load(p)
	if gs.root == nil || gs.root.leaf != nil {
		s.joinGroups()
		return
	}
	for _, t := range s.Tabs {
		if t.owner == nil && len(t.parked) > 0 {
			s.joinGroups()
			return
		}
	}
	if gs.focus == nil {
		gs.focus = gs.root.firstGroup()
	}
	s.groups = gs
	s.syncGroups()
}

func (a *app) loadGroups() {
	if a.groups == nil {
		return
	}
	a.groups.root.each(func(g *editorGroup) {
		t := g.selected
		if t.page == nil && t.diff == nil {
			a.loadTab(t)
			if g == a.groups.focus {
				t.useView(g)
			}
		}
	})
}
