package main

import (
	"context"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The merge view fills the editor like any other file: the two versions side
// by side, with their lines aligned, above the result. All three use the code
// font, so breaks, carets and clicks are measured in cells.

const (
	mergeMinRows      = 3
	defaultMergeShare = .45
	resultPane        = 2
)

// A row of text on screen: bytes of the pane's text, behind pad empty cells.
type mergeFragment struct{ lo, hi, pad int }

type mergePane struct {
	text   string
	starts []int
	doc    *document // for the syntax state at each line
	parts  map[int][]mergeFragment
}

func (m *mergePane) set(text, name string) {
	m.text = text
	m.starts = append(m.starts[:0], 0)
	for n := 0; ; {
		i := strings.IndexByte(text[n:], '\n')
		if i < 0 {
			break
		}
		n += i + 1
		m.starts = append(m.starts, n)
	}
	m.parts = nil
	m.doc = &document{path: name, root: textTree([]byte(text))}
}

func (m *mergePane) lines() int { return len(m.starts) }

// The bytes of a line without its line ending.
func (m *mergePane) line(i int) (int, int) {
	lo, hi := m.starts[i], len(m.text)
	if i+1 < len(m.starts) {
		hi = m.starts[i+1] - 1
		if hi > lo && m.text[hi-1] == '\r' {
			hi--
		}
	}
	return lo, hi
}

func (m *mergePane) lineAt(at int) int { return sort.SearchInts(m.starts, at+1) - 1 }

// A conflict in the result, with the lines it covers there and in the
// two versions.
type mergeRegion struct {
	mergeBlock
	line, baseLine, midLine, endLine, toLine int
	sides                                    [2][2]int
	rows                                     [2]int
}

type mergeKey struct {
	wrap bool
	cols [2]int // of a version and of the result
	tab  int
}

type mergeView struct {
	key     mergeKey
	name    string
	kind    syntaxKind
	code    bool
	panes   [3]mergePane
	rows    []mergeRow
	rowAt   [2][]int
	changes [2]mergeChanges
	gone    int // the side that deleted the file and shows its old text, or -1

	regions    []mergeRegion
	tints      []mergeTint
	source     []int // the line of the version that a tinted line comes from
	anchors    []mergeAnchor
	unresolved bool

	// The first screen row of every aligned row, and of every line of the
	// result. Without wrapping they are the same.
	tops, resultTops []int
}

func newMergeView(d *conflictDraft, name string) *mergeView {
	v := &mergeView{name: name, kind: syntaxFor(name)}
	v.code = !v.kind.prose()
	left, right := d.Left.Data, d.Right.Data
	v.gone = d.gone()
	switch v.gone {
	case 0:
		left = d.Base.Data
	case 1:
		right = d.Base.Data
	}
	v.panes[0].set(string(left), name)
	v.panes[1].set(string(right), name)
	v.rows, v.rowAt = alignMerge(left, right)
	if d.Base.Mode != "" {
		v.changes = [2]mergeChanges{findMergeChanges(d.Base.Data, left), findMergeChanges(d.Base.Data, right)}
	} else {
		v.changes = [2]mergeChanges{findMergeChanges(right, left), findMergeChanges(left, right)}
	}
	if v.gone >= 0 {
		for i := 0; i < v.panes[v.gone].lines(); i++ {
			v.changes[v.gone].lines[i] = true
		}
	}
	return v
}

func (v *mergeView) setResult(c *mergeEditor) {
	p := &v.panes[resultPane]
	p.set(c.field.text, v.name)
	v.unresolved = c.unresolved()
	n := p.lines()
	v.tints, v.source = make([]mergeTint, n), make([]int, n)
	v.regions = v.regions[:0]
	for _, b := range c.blocks() {
		r := mergeRegion{mergeBlock: b, line: p.lineAt(b.from), baseLine: p.lineAt(b.base), midLine: p.lineAt(b.mid), endLine: p.lineAt(b.end)}
		r.toLine = r.endLine + 1
		v.regions = append(v.regions, r)
	}
	// Compare each version with what choosing it everywhere would give.
	// Lines that both sides of a conflict repeat can't be mixed up then.
	var maps [2]lineMap
	var chosen [2][]int // the line there of each line of the result
	known := true
	for side := range maps {
		text, lines := v.choose(side)
		g, err := compareLines(context.Background(), []byte(text), v.panes[side].doc.root)
		known = known && err == nil
		maps[side], chosen[side] = g.hunks, lines
	}
	for i := range v.regions {
		r := &v.regions[i]
		for side, span := range [2][2]int{{r.line + 1, r.baseLine}, {r.midLine + 1, r.endLine}} {
			from, _ := maps[side].find(chosen[side][span[0]])
			to, _ := maps[side].find(chosen[side][span[1]])
			last := v.panes[side].lines()
			from = min(from, last)
			r.sides[side] = [2]int{from, clamp(to, from, last)}
		}
		r.rows = v.regionRows(r.sides)
	}
	v.anchors = append(v.anchors[:0], mergeAnchor{})
	anchor := func(line, row int) {
		last := v.anchors[len(v.anchors)-1]
		if line > last.line && row >= last.row {
			v.anchors = append(v.anchors, mergeAnchor{line, row})
		}
	}
	next, offset := 0, 0
	for i := 0; i < n; i++ {
		if next < len(v.regions) && i == v.regions[next].line {
			r := v.regions[next]
			next++
			anchor(r.line, r.rows[0])
			for ; i < r.toLine; i++ {
				switch {
				case i == r.line || i == r.endLine || i == r.midLine || i == r.baseLine:
					v.tints[i] = mergeMarker
				case i < r.baseLine:
					v.tints[i] = mergeCurrent
					v.source[i] = r.sides[0][0] + i - r.line - 1
				case i < r.midLine:
					v.tints[i] = mergeBase
				default:
					v.tints[i] = mergeIncoming
					v.source[i] = r.sides[1][0] + i - r.midLine - 1
				}
			}
			anchor(r.toLine, r.rows[1])
			offset = math.MinInt
			i--
			continue
		}
		left, inLeft := maps[0].find(chosen[0][i])
		right, inRight := maps[1].find(chosen[1][i])
		row := -1
		switch {
		case !known:
			continue
		case inLeft:
			row = v.rowAt[0][min(left, len(v.rowAt[0])-1)]
			if !inRight {
				v.tints[i], v.source[i] = mergeCurrent, left
			}
		case inRight:
			row = v.rowAt[1][min(right, len(v.rowAt[1])-1)]
			v.tints[i], v.source[i] = mergeIncoming, right
		default:
			v.tints[i] = mergeEdited
		}
		if row >= 0 && row-i != offset {
			offset = row - i
			anchor(i, row)
		} else if row >= 0 && (i+1 == n || v.tints[i+1] != v.tints[i]) {
			anchor(i+1, row+1)
		}
	}
	anchor(n, len(v.rows))
}

func (v *mergeView) choose(side int) (string, []int) {
	p := &v.panes[resultPane]
	var text strings.Builder
	lines := make([]int, p.lines()+1)
	line, next, at := 0, 0, 0
	for _, r := range append(v.regions[:len(v.regions):len(v.regions)], mergeRegion{line: p.lines(), toLine: p.lines(), mergeBlock: mergeBlock{from: len(p.text)}}) {
		from, to, part := r.line+1, r.baseLine, r.left
		if side == 1 {
			from, to, part = r.midLine+1, r.endLine, r.right
		}
		for ; line < r.line; line, next = line+1, next+1 {
			lines[line] = next
		}
		for ; line < r.toLine; line++ {
			lines[line] = next
			if line >= from && line < to {
				next++
			}
		}
		text.WriteString(p.text[at:r.from])
		text.WriteString(part)
		at = r.to
	}
	lines[p.lines()] = next
	return text.String(), lines
}

// The aligned rows of a conflict. A version that deleted its lines
// doesn't count, unless both did.
func (v *mergeView) regionRows(sides [2][2]int) [2]int {
	lo, hi := len(v.rows), 0
	for side, s := range sides {
		if s[0] < s[1] {
			lo, hi = min(lo, v.rowAt[side][s[0]]), max(hi, v.rowAt[side][s[1]-1]+1)
		}
	}
	if lo >= hi {
		lo = v.rowAt[0][sides[0][0]]
		hi = lo
	}
	return [2]int{lo, hi}
}

func (v *mergeView) rules(side int) wrapRules {
	cols := v.key.cols[0]
	if side == resultPane {
		cols = v.key.cols[1]
	}
	return wrapRules{cols: cols, tab: v.key.tab, code: v.code}
}

func (v *mergeView) fragments(side, line int) []mergeFragment {
	m := &v.panes[side]
	if line < 0 || line >= m.lines() {
		return nil
	}
	if p := m.parts[line]; p != nil {
		return p
	}
	lo, hi := m.line(line)
	parts := []mergeFragment{{lo, hi, 0}}
	if v.key.wrap {
		rules := v.rules(side)
		b := []byte(m.text[lo:hi])
		indent, pad := rules.continuation(b), 0
		parts = parts[:0]
		for at := 0; ; {
			n := rules.cut(b[at:], pad)
			parts = append(parts, mergeFragment{lo + at, lo + at + n, pad})
			at += n
			if at == len(b) {
				break
			}
			pad = indent
		}
	}
	if m.parts == nil || len(m.parts) > 4096 {
		m.parts = map[int][]mergeFragment{}
	}
	m.parts[line] = parts
	return parts
}

// Most lines fit. Every cell takes at least a byte, except in a tab.
func (v *mergeView) lineRows(side, line int) int {
	if line < 0 {
		return 0
	}
	m := &v.panes[side]
	lo, hi := m.line(line)
	if hi-lo <= v.rules(side).cols && strings.IndexByte(m.text[lo:hi], '\t') < 0 {
		return 1
	}
	return len(v.fragments(side, line))
}

func (v *mergeView) layoutVersions() {
	v.panes[0].parts, v.panes[1].parts = nil, nil
	v.tops = nil
	if !v.key.wrap {
		return
	}
	v.tops = make([]int, len(v.rows)+1)
	for i, row := range v.rows {
		v.tops[i+1] = v.tops[i] + max(1, v.lineRows(0, row[0]), v.lineRows(1, row[1]))
	}
}

func (v *mergeView) layoutResult() {
	v.panes[resultPane].parts = nil
	v.resultTops = nil
	if !v.key.wrap {
		return
	}
	n := v.panes[resultPane].lines()
	v.resultTops = make([]int, n+1)
	for i := 0; i < n; i++ {
		v.resultTops[i+1] = v.resultTops[i] + v.lineRows(resultPane, i)
	}
}

// Aligned rows of the versions or lines of the result.
func (v *mergeView) view(result bool) (tops []int, count int) {
	if result {
		return v.resultTops, v.panes[resultPane].lines()
	}
	return v.tops, len(v.rows)
}

func (v *mergeView) screenRow(result bool, line int) int {
	tops, count := v.view(result)
	line = clamp(line, 0, count)
	if tops == nil {
		return line
	}
	return tops[line]
}

func (v *mergeView) screenRows(result bool) int {
	_, count := v.view(result)
	return v.screenRow(result, count)
}

// The line at a row on screen, and the row within that line.
func (v *mergeView) lineAt(result bool, row int) (line, sub int) {
	tops, count := v.view(result)
	row = clamp(row, 0, max(0, v.screenRows(result)-1))
	if tops == nil {
		return min(row, count-1), 0
	}
	line = sort.SearchInts(tops, row+1) - 1
	return line, row - tops[line]
}

// Convert between rows on screen and fractional lines.
func (v *mergeView) toLine(result bool, at position) float64 {
	if rows := v.screenRows(result); float64(at) >= float64(rows) {
		_, count := v.view(result)
		return float64(count)
	}
	line, _ := v.lineAt(result, int(at))
	top := v.screenRow(result, line)
	return float64(line) + (float64(at)-float64(top))/float64(v.screenRow(result, line+1)-top)
}

func (v *mergeView) toScreen(result bool, at float64) position {
	line := int(at)
	top := v.screenRow(result, line)
	return position(float64(top) + (at-float64(line))*float64(v.screenRow(result, line+1)-top))
}

// Where everything goes, from the top: the headings of the two versions, their
// text, the bar with the actions, and the result.
type mergeFrame struct {
	area   box
	heads  [2]box
	bar    box
	panes  [3]box // text and gutter, without the scrollbar
	gutter [3]int
}

func (a *app) mergeLimits() (space, least, most int) {
	space = max(0, a.editorBottom()-a.barHeight())
	least = revisionBar + mergeMinRows*a.lh
	return space, least, max(least, space-revisionBar-mergeMinRows*a.lh)
}

func (a *app) mergeFrame(v *mergeView) mergeFrame {
	space, least, most := a.mergeLimits()
	share := a.syncUI.mergeShare
	if share <= 0 || share >= 1 {
		share = defaultMergeShare
	}
	upper := min(space, clamp(int(math.Round(share*float64(space))), least, most))
	f := mergeFrame{area: box{a.Width, a.barHeight(), max(0, a.w-a.Width), space}}
	x, y := f.area.x, f.area.y
	half := max(0, f.area.w-scrollW) / 2
	f.heads = [2]box{{x, y, half, revisionBar}, {x + half, y, f.area.w - half, revisionBar}}
	h := max(0, upper-revisionBar)
	f.panes[0] = box{x, y + revisionBar, half, h}
	f.panes[1] = box{x + half, y + revisionBar, half, h}
	f.bar = box{x, y + upper, f.area.w, min(revisionBar, space-upper)}
	f.panes[2] = box{x, y + upper + revisionBar, max(0, f.area.w-scrollW), max(0, space-upper-revisionBar)}
	for i := range f.gutter {
		f.gutter[i] = 16
		if a.prefs.LineNumbers {
			// One width for all three keeps their text in line.
			n := max(v.panes[0].lines(), v.panes[1].lines(), v.panes[2].lines())
			f.gutter[i] = 26 + max(3, len(strconv.Itoa(n)))*a.cw
		}
	}
	return f
}

func (a *app) resizeMerge(upper int) {
	space, least, most := a.mergeLimits()
	a.syncUI.mergeShare = float64(clamp(upper, least, most)) / float64(max(1, space))
}

func (a *app) mergeTab(name string, v *mergeView) indentation {
	if i, ok := a.Indents[name]; ok {
		return i
	}
	d := v.panes[resultPane].doc
	return d.detectIndent()
}

// Lay out what changed since the last frame, and keep the text at the top of
// the result there.
func (a *app) mergeView(c *mergeEditor) (*mergeView, mergeFrame) {
	v, first := c.view, false
	if v == nil {
		v, first = newMergeView(c.record.Conflict, c.wrapName()), true
		c.view = v
	}
	edited := first || v.panes[resultPane].text != c.field.text
	if edited {
		v.setResult(c)
		c.indent = a.mergeTab(c.wrapName(), v)
	}
	f := a.mergeFrame(v)
	columns := func(side int) int { return max(8, (f.panes[side].w-f.gutter[side]-4)/max(1, a.cw)) }
	key := mergeKey{wrap: a.wrapEnabled(c.wrapName()), cols: [2]int{columns(0), columns(2)}, tab: c.indent.size()}
	if key != v.key {
		line, above := 0.0, 0.0
		if !first {
			line, above = v.toLine(true, c.at), v.toLine(false, c.above)
		}
		v.key = key
		v.layoutVersions()
		v.layoutResult()
		if !first {
			c.at, c.above = v.toScreen(true, line), v.toScreen(false, above)
			a.stopScroll()
		}
	} else if edited {
		v.layoutResult()
	}
	if first {
		d := c.record.Conflict
		c.at = position(v.screenRow(true, d.Scroll) + max(0, d.WrapSub))
		c.col = position(max(0, d.Horizontal))
		if c.start && len(v.regions) > 0 {
			c.at = position(max(0, v.screenRow(true, v.regions[0].line)-mergeContext))
		}
	}
	a.mergeList(c, v, f, !c.versionsLead).bound()
	a.followMerge(c, v, f)
	return v, f
}

// Lines to show in front of a conflict.
const mergeContext = 2

func (a *app) mergeList(c *mergeEditor, v *mergeView, f mergeFrame, result bool) scrollList {
	pane, pos := f.panes[0], &c.above
	if result {
		pane, pos = f.panes[resultPane], &c.at
	}
	return scrollList{pos: pos, stride: a.lh, header: pane.y, height: pane.h, count: v.screenRows(result), motion: &a.wheel, scrollPastEnd: a.prefs.ScrollPastEnd}
}

func (a *app) mergeColumns(c *mergeEditor, v *mergeView, f mergeFrame) scrollList {
	width := 0
	for i := range v.panes {
		width = max(width, v.panes[i].doc.root.widestLine(v.key.tab))
	}
	return scrollList{pos: &c.col, stride: a.cw, height: f.panes[0].w - f.gutter[0], count: width + 3, motion: &a.horizontal}
}

// The part that was scrolled last leads. The other one shows the same place.
func (a *app) followMerge(c *mergeEditor, v *mergeView, f mergeFrame) {
	if v.key.wrap {
		c.col = 0
	}
	lead, pos := !c.versionsLead, &c.above
	at := c.at
	if c.versionsLead {
		pos, at = &c.at, c.above
	}
	s := a.mergeList(c, v, f, !lead)
	to := v.toScreen(!lead, followAnchors(v.anchors, v.toLine(lead, at), !lead))
	*pos = max(0, min(to, position(s.limit())/position(s.stride)))
}

func mergeCells(text string, tab int) int {
	return displayCells([]byte(text), tab)
}

// The caret's row on screen. At a soft break it can be on either side.
func (c *mergeEditor) caretRow(v *mergeView) (line, sub int) {
	line = v.panes[resultPane].lineAt(c.field.at)
	parts := v.fragments(resultPane, line)
	for i, p := range parts {
		if c.field.at < p.hi || c.field.at == p.hi && c.previous {
			return line, i
		}
	}
	return line, len(parts) - 1
}

func (c *mergeEditor) caretColumn(v *mergeView, line, sub int) int {
	p := v.fragments(resultPane, line)[sub]
	return p.pad + mergeCells(c.field.text[p.lo:max(p.lo, c.field.at)], v.key.tab)
}

// Move the caret to a distance from the start of a row, in pixels.
func (a *app) hitMergeRow(c *mergeEditor, v *mergeView, row, x int) {
	line, sub := v.lineAt(true, row)
	parts := v.fragments(resultPane, line)
	p := parts[min(sub, len(parts)-1)]
	x -= p.pad * a.cw
	text := []byte(c.field.text[p.lo:p.hi])
	if rtl := hebrewLayout(text, v.key.tab); rtl != nil {
		x = rtl.edge(max(0, x+a.cw/2)/a.cw) * a.cw
	}
	at := p.lo
	for len(text) > 0 {
		n, cells, _ := displayUnit(text)
		if text[0] == '\t' {
			cells = v.key.tab
		}
		if x < cells*a.cw/2 {
			break
		}
		x -= cells * a.cw
		at += n
		text = text[n:]
	}
	c.field.at = at
	c.previous = at == p.hi && sub < len(parts)-1
}

func (a *app) moveMerge(c *mergeEditor, e event) {
	v, f := a.mergeView(c)
	line, sub := c.caretRow(v)
	p := v.fragments(resultPane, line)[sub]
	switch e.key {
	case "Home":
		// The first press stops at the text, as in the editor.
		at := p.lo
		for at < p.hi && (c.field.text[at] == ' ' || c.field.text[at] == '\t') {
			at++
		}
		if c.field.at == at || at == p.hi {
			at = p.lo
		}
		c.field.at, c.previous, c.goal = at, false, -1
	case "End":
		c.field.at, c.previous, c.goal = p.hi, p.hi < v.fragments(resultPane, line)[len(v.fragments(resultPane, line))-1].hi, -1
	default:
		if c.goal < 0 {
			c.goal = c.caretColumn(v, line, sub)
		}
		page := a.mergeList(c, v, f, true).pageStep()
		row := v.screenRow(true, line) + sub + map[string]int{"Up": -1, "Down": 1, "PageDown": page, "PageUp": -page}[e.key]
		if row < 0 {
			c.field.at = 0
		} else if row >= v.screenRows(true) {
			c.field.at = len(c.field.text)
		} else {
			a.hitMergeRow(c, v, row, c.goal*a.cw)
		}
	}
	c.field.lastType = time.Time{}
	if !e.shift {
		c.field.anchor = c.field.at
	}
}

func (a *app) revealMerge(c *mergeEditor) {
	v, f := a.mergeView(c)
	line, sub := c.caretRow(v)
	c.versionsLead = false
	a.revealRow(a.mergeList(c, v, f, true), v.screenRow(true, line)+sub, 1)
	if !v.key.wrap {
		s := a.mergeColumns(c, v, f)
		s.height = f.panes[resultPane].w - f.gutter[resultPane]
		x := c.caretColumn(v, line, sub) * a.cw
		s.count = max(s.count, x/a.cw+3)
		a.revealRange(s, x, x+2*a.cw, 4*a.cw)
	}
}

// Go to a conflict and show the lines in front of it too.
func (a *app) showConflict(c *mergeEditor, i int) {
	v, f := a.mergeView(c)
	if i < 0 || i >= len(v.regions) {
		return
	}
	r := v.regions[i]
	c.field.lastType = time.Time{}
	c.field.at, c.field.anchor = r.from, r.from
	c.previous, c.goal = false, -1
	c.versionsLead = false
	s := a.mergeList(c, v, f, true)
	a.scrollTo(s, float64((v.screenRow(true, r.line)-mergeContext)*s.stride))
}

func (c *mergeEditor) wrapName() string {
	name := filepath.FromSlash(c.record.Conflict.Name)
	if c.record.Project != "" && c.record.Root != "" && c.record.Project != c.record.Root {
		if rel, err := filepath.Rel(c.record.Project, filepath.Join(c.record.Root, name)); err == nil {
			return rel
		}
	}
	return name
}
