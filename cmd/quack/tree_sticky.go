package main

import "sort"

// Keep at least half the pane available for scrolling through the files.
func (p sidebarPane) maxHeaders() int { return max(0, p.height/(2*p.stride)) }

// Return the entry index and indentation of a row in the scrolling list.
// The inline name field occupies a row but has no entry of its own.
func (a *app) treeRow(p sidebarPane, row int) (index, depth int) {
	index = p.first + row
	if n := a.naming; n != nil {
		if row == n.row {
			return -1, n.depth
		}
		if row > n.row && a.dialog != "rename" {
			index--
		}
	}
	depth = a.entries[index].depth
	if p.first > 0 {
		depth-- // The Git section header is outside the scrolling tree.
	}
	return index, depth
}

// Each level has a slot one row below its parent. Find the folder from
// the row passing under the top of that slot. Its last child pushes the
// header up as the next sibling scrolls into view.
func (a *app) stickyFolder(p sidebarPane, level int) (index, y int, pushing bool) {
	y = p.top() + level*p.stride
	if level < 0 || level >= p.maxHeaders() || p.origin() >= p.top() {
		return -1, 0, false
	}
	row := p.index(y)
	// At a rounded row boundary the last physical pixel of the previous
	// row may still be visible. Keep pushing until that pixel has passed.
	if row > 0 && p.origin()+row*p.stride == y {
		shift := p.shift(a.scale)
		if a.px(y+shift.logical)-shift.physical > a.px(y) {
			row--
		}
	}
	if row >= p.count {
		return -1, 0, false
	}
	index, depth := a.treeRow(p, row)
	if depth < level {
		return -1, 0, false
	}
	next := 0
	if row+1 < p.count {
		_, next = a.treeRow(p, row+1)
	}
	if next <= level {
		if depth == level {
			return -1, 0, false
		}
		y, pushing = p.origin()+row*p.stride, true
	}
	if depth == level {
		return index, y, false
	}

	// A folder and its descendants are contiguous, even in a filtered
	// tree. Up to this row, every match follows the folder itself.
	var name string
	if index < 0 {
		name, index = a.naming.parent, row
	} else {
		name = gitParent(a.entries[index].name)
	}
	for d := depth - 1; d > level; d-- {
		name = gitParent(name)
	}
	i := p.first + sort.Search(index-p.first, func(i int) bool {
		return withinEntry(a.entries[p.first+i].name, name)
	})
	if i >= index || a.entries[i].name != name || !a.entries[i].dir {
		return -1, 0, false
	}
	return i, y, pushing
}

func (a *app) revealTreeRow(i, margin int) {
	p, staged := a.sidebarPanes()
	if staged.pos != nil && i >= staged.first {
		p = staged
	}
	a.revealTreeItem(p, i-p.first, margin)
}

// At the destination, the row must fit below its own ancestors. The
// folders currently at the top may belong to a different part of the tree.
func (a *app) revealTreeItem(p sidebarPane, row, margin int) {
	if row < 0 || row >= p.count {
		return
	}
	_, depth := a.treeRow(p, row)
	start := p.pad + row*p.stride
	top := start - min(depth, p.maxHeaders())*p.stride
	a.revealRange(p.scrollList, top, start+p.stride, margin*p.stride+p.pad)
}

func (a *app) treeHit(p sidebarPane, y int) (index, level int, pinned bool) {
	level = (y - p.top()) / p.stride
	header, headerY, _ := a.stickyFolder(p, level)
	if header >= 0 && y >= p.top() && y < headerY+p.stride {
		return header, level, true
	}
	return p.index(y) + p.first, level, false
}
