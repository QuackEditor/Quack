package main

import (
	"cmp"
	"slices"
	"sort"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type foldRange = lspbridge.FoldRange

// Immutable once published: split views can share an initial selection of
// folds, and the minimap worker can keep using an old projection. Children
// stay collapsed when their parent is reopened. Only outer spans hide rows.
type foldSet struct {
	Ranges []foldRange
	outer  []foldBand
}
type foldBand struct {
	foldRange
	row int
}

func makeFoldSet(ranges []foldRange, lines int) *foldSet {
	if len(ranges) == 0 || len(ranges) > lspbridge.MaxFolds {
		return nil
	}
	slices.SortFunc(ranges, func(a, b foldRange) int {
		if c := cmp.Compare(a.StartLine, b.StartLine); c != 0 {
			return c
		}
		return cmp.Compare(b.EndLine, a.EndLine)
	})
	f := &foldSet{Ranges: ranges[:0]}
	hidden := 0
	var ends []int
	for _, r := range ranges {
		if r.StartLine < 0 || r.EndLine <= r.StartLine || r.EndLine >= lines {
			continue
		}
		n := len(f.Ranges)
		if n > 0 && f.Ranges[n-1].StartLine == r.StartLine {
			continue
		}
		for len(ends) > 0 && ends[len(ends)-1] < r.StartLine {
			ends = ends[:len(ends)-1]
		}
		if len(ends) == 0 {
			f.outer = append(f.outer, foldBand{r, r.StartLine - hidden})
			hidden += r.EndLine - r.StartLine
		} else if r.EndLine > ends[len(ends)-1] {
			continue
		}
		ends = append(ends, r.EndLine)
		f.Ranges = append(f.Ranges, r)
	}
	if len(f.outer) == 0 {
		return nil
	}
	return f
}

func (f *foldSet) at(line int) (foldRange, bool) {
	if f == nil {
		return foldRange{}, false
	}
	i := sort.Search(len(f.Ranges), func(i int) bool { return f.Ranges[i].StartLine >= line })
	if i < len(f.Ranges) && f.Ranges[i].StartLine == line {
		return f.Ranges[i], true
	}
	return foldRange{}, false
}
func (f *foldSet) view(line int) int {
	if f == nil {
		return line
	}
	i := sort.Search(len(f.outer), func(i int) bool { return f.outer[i].StartLine > line })
	if i == 0 {
		return line
	}
	b := f.outer[i-1]
	return b.row + max(0, line-b.EndLine)
}
func (f *foldSet) source(row int) int {
	if f == nil {
		return row
	}
	i := sort.Search(len(f.outer), func(i int) bool { return f.outer[i].row >= row })
	if i == 0 {
		return row
	}
	b := f.outer[i-1]
	return b.EndLine + row - b.row
}
func (f *foldSet) visible(line int) int { return f.source(f.view(line)) }

func (d *document) foldCandidates() *foldSet {
	if d.foldVersion == d.version {
		return d.foldHints
	}
	return nil
}

// Move ranges past insertions or deletions above them. Discard touched
// ranges rather than letting an edit silently hide unrelated text.
func (f *foldSet) shifted(old, next *tree, edits []viewEdit) *foldSet {
	if f == nil {
		return nil
	}
	first := old.prefix(edits[0].start).lines
	last := old.prefix(edits[len(edits)-1].end).lines
	delta := next.lines() - old.lines()
	if delta == 0 && first == last {
		return f
	}
	ranges := make([]foldRange, 0, len(f.Ranges))
	for _, r := range f.Ranges {
		if r.StartLine > last {
			r.StartLine += delta
			r.EndLine += delta
		} else if r.EndLine >= first {
			continue
		}
		ranges = append(ranges, r)
	}
	return makeFoldSet(ranges, next.lines())
}

func (a *app) canFold() bool {
	if a.session == nil {
		return false
	}
	d := a.doc()
	return d != nil && !d.readOnly && !d.binary() && a.revision == nil && a.changes.open == nil && a.review == nil
}

func (a *app) setFolds(f *foldSet) {
	d := a.doc()
	if d.folds == f {
		return
	}
	a.stopScroll()
	a.wrapWork = nil
	top := d.folds.source(int(d.row))
	d.row += position(f.view(top) - int(d.row))
	d.folds = f
	if f != nil {
		for i, c := range d.carets {
			line := d.root.prefix(c.Head).lines
			if header := f.visible(line); header != line {
				d.carets[i] = point(d.root.end(header))
			}
		}
		d.cursorView = cursorIndex{}
	}
	a.paint = true
	a.checkpoint = time.Now().Add(450 * time.Millisecond)
}

func (a *app) exposeFold(d *document, line int) {
	if d.folds == nil || d.folds.visible(line) == line || a.revision != nil {
		return
	}
	ranges := slices.DeleteFunc(slices.Clone(d.folds.Ranges), func(r foldRange) bool { return line > r.StartLine && line <= r.EndLine })
	a.setFolds(makeFoldSet(ranges, d.root.lines()))
}

func (a *app) foldCommand(id commandID, line int) {
	if !a.canFold() {
		return
	}
	a.cancelScan()
	d := a.doc()
	if id == unfoldAll {
		a.setFolds(nil)
		return
	}
	if id == unfoldBlock {
		if d.folds == nil {
			return
		}
		ranges := slices.DeleteFunc(slices.Clone(d.folds.Ranges), func(r foldRange) bool { return r.StartLine == line })
		a.setFolds(makeFoldSet(ranges, d.root.lines()))
		return
	}
	if id == foldBlock {
		if _, ok := d.folds.at(line); ok {
			return
		}
	}
	// An explicit fold is the only reason to resolve a local block's end.
	t, version, g := d.root, d.version, a.paneGroup()
	kind, _ := d.languageFor(a.activeName())
	hints := d.foldCandidates()
	level := line
	apply := func(ranges []foldRange) {
		if a.doc() != d || d.version != version || a.paneGroup() != g || !a.canFold() {
			return
		}
		if id == foldLevel {
			// Replace the current file's folds in one step, even if this
			// level is deeper than any block in the file.
			ranges = foldsAtLevel(ranges, t.lines(), level)
			a.setFolds(makeFoldSet(ranges, t.lines()))
			return
		}
		if len(ranges) == 0 {
			a.message("No foldable block")
			return
		}
		if id == foldBlock && d.folds != nil {
			if len(d.folds.Ranges) >= lspbridge.MaxFolds {
				a.message("Too many folded blocks")
				return
			}
			ranges = append(slices.Clone(d.folds.Ranges), ranges...)
		}
		a.setFolds(makeFoldSet(ranges, t.lines()))
	}
	if hints != nil {
		if id == foldAll || id == foldLevel {
			apply(slices.Clone(hints.Ranges))
			return
		}
		if r, ok := hints.at(line); ok {
			apply([]foldRange{r})
			return
		}
	}
	if id == foldAll || id == foldLevel {
		line = -1
	}
	a.localFolds(t, kind, d.indent.size(), line, apply)
}

func (f *foldSet) restore(d *document, same bool) *foldSet {
	if f == nil || !same || d.binary() {
		return nil
	}
	return makeFoldSet(slices.Clone(f.Ranges), d.root.lines())
}

func shiftFoldView(f *foldSet, row *position, old, next *tree, edits []viewEdit) *foldSet {
	if f == nil {
		return nil
	}
	updated := f.shifted(old, next, edits)
	if updated != f {
		top := f.source(int(*row))
		*row += position(updated.view(top) - int(*row))
	}
	return updated
}

// Share the gutter with line numbers and leave the Git marker lane clear.
// Do no local range detection until the pointer enters the gutter.
const (
	foldInset     = 15
	foldRadius    = 5
	foldGutterEnd = foldInset - foldRadius // last pixel before the Git marker lane
)

// Entering the line numbers reveals the arrows. Inside that area only
// moving onto, off or between arrow targets changes the highlight.
func (a *app) foldHoverChanged(x, y, wasX, wasY int) bool {
	if !a.prefs.LineNumbers || a.zen {
		return false
	}
	code := a.codeX()
	inside, wasInside := x <= code-foldGutterEnd, wasX <= code-foldGutterEnd
	if !inside && !wasInside || !a.canFold() {
		return false
	}
	if inside != wasInside {
		return true
	}
	return a.foldHit(x, y) != a.foldHit(wasX, wasY)
}

func (a *app) foldHit(x, y int) int {
	if !a.prefs.LineNumbers || a.zen || !a.canFold() || abs(x-(a.codeX()-foldInset)) > foldRadius || y < a.editorTop() || y >= a.editorFloor() || a.editorSeparatorAt(x, y) {
		return -1
	}
	s := a.editorList()
	row := s.index(y)
	if y < s.origin() || row >= s.count {
		return -1
	}
	line := a.sourceLine(row)
	if a.viewRow(line) != row || !a.foldable(a.doc(), line) {
		return -1
	}
	return line
}

func (a *app) openFoldMenu(e event, line int, toggle commandID) {
	d := a.doc()
	version, group := d.version, a.paneGroup()
	var items []menuAction
	for _, c := range commands {
		if c.id < foldBlock || c.id > unfoldAll {
			continue
		}
		icon, section := iconRight, "Level"
		switch c.id {
		case foldBlock, unfoldBlock:
			if c.id != toggle {
				continue
			}
			icon, section = foldIcon(toggle == unfoldBlock), "Block"
		case foldAll, unfoldAll:
			icon, section = foldIcon(c.id == unfoldAll), "File"
		case foldLevel:
			icon = iconCode
		}
		item := choice(icon, c.name, func() {
			if a.doc() != d || d.version != version || a.paneGroup() != group || !a.canFold() {
				return
			}
			if c.id == toggle {
				a.foldCommand(toggle, line)
				return
			}
			a.runCommand(c)
		})
		item.section, item.shortcut, item.opens = section, a.commandShortcut(c), c.id == foldLevel
		items = append(items, item)
	}
	a.treeMenu = &treeMenu{x: e.x, y: e.y, selected: -1, actions: items, foldLine: line + 1}
	a.paint = true
}

func (a *app) drawFolds(s scrollList, d *document) {
	if a.zen || !a.prefs.LineNumbers || a.changes.open != nil || d.readOnly {
		return
	}
	x := a.codeX() - foldInset
	hover := a.mx >= a.editorLeft() && a.mx <= x+foldRadius && a.my >= s.top() && a.my < a.editorFloor() && !a.popupOpen() && !a.editorSeparatorAt(a.mx, a.my)
	anchor := -1
	if a.treeMenu != nil && a.passive == nil {
		anchor = a.treeMenu.foldLine - 1
	}
	if !hover && anchor < 0 && d.folds == nil {
		return
	}
	for row := s.index(s.top() - 1); row < s.count; row++ {
		y := s.origin() + s.rowTop(row)
		if y >= s.top()+s.height {
			break
		}
		line := a.sourceLine(row)
		if a.viewRow(line) != row {
			continue
		}
		_, closed := d.folds.at(line)
		if !closed && line != anchor && (!hover || !a.foldable(d, line)) {
			continue
		}
		color := a.muted
		if closed {
			color = a.blue
		}
		if line == anchor || hover && abs(a.mx-x) <= foldRadius && a.my >= y && a.my < y+a.lh {
			color = a.fg
		}
		a.icon(foldIcon(!closed), x, y+a.lh/2, color)
	}
}

func (t *tab) hasParkedFolds() bool {
	for _, v := range t.parked {
		if v.Folds != nil {
			return true
		}
	}
	return false
}

func foldsAtLevel(ranges []foldRange, lines, level int) []foldRange {
	f := makeFoldSet(ranges, lines)
	if f == nil {
		return nil
	}
	var ends []int
	out := ranges[:0]
	for _, r := range f.Ranges {
		for len(ends) > 0 && ends[len(ends)-1] < r.StartLine {
			ends = ends[:len(ends)-1]
		}
		ends = append(ends, r.EndLine)
		if len(ends) == level {
			out = append(out, r)
		}
	}
	return out
}

func (a *app) foldLabel(r foldRange, end, y, left, right int) {
	x := end + a.cw
	if x < left || x+22 > right {
		return
	}
	label := "…  " + countLabel(r.EndLine-r.StartLine, "line", "lines")
	width := a.width(&a.small, label) + 12
	if x+width > right {
		label = "…"
		width = a.width(&a.small, label) + 12
	}
	if x+width > right {
		return
	}
	a.rounded(box{x, y + 2, width, a.lh - 4}, 4, a.blue.opacity(28))
	a.note(x+6, y+a.lh/2+5, label, a.blue)
}
