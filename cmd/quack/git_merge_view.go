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
	v.code = v.kind != plainCode && v.kind != markdown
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
	for _, b := range mergeBlocks(p.text) {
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
	space = max(0, a.contentBottom()-a.barHeight())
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
	half := max(0, f.area.w-scrollW-1) / 2
	f.heads = [2]box{{x, y, half, revisionBar}, {x + half + 1, y, f.area.w - half - 1, revisionBar}}
	h := max(0, upper-revisionBar)
	f.panes[0] = box{x, y + revisionBar, half, h}
	f.panes[1] = box{x + half + 1, y + revisionBar, half, h}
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
	n := 0
	for b := []byte(text); len(b) > 0; {
		l, cells, _ := displayUnit(b)
		if b[0] == '\t' {
			cells = tab
		}
		n += cells
		b = b[l:]
	}
	return n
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

type mergeAction int

const (
	useCurrent mergeAction = iota
	useIncoming
	useBoth
	prevConflict
	nextConflict
	saveMerge
	resolveMerge
	undoMerge
)

type mergeButton struct {
	box
	icon            symbol
	label, tip, key string
	kind            actionKind
	action          mergeAction
	region          int // -1 for the conflict at the caret
	small           bool
}

const mergeButtonIcon = 17

func (a *app) mergeButtonWidth(label string) int {
	if label == "" {
		return 24
	}
	return a.width(&a.small, label) + mergeButtonIcon + 15
}

func (c *mergeEditor) sideNames() (names [2]string, uses [2]string) {
	d := c.record.Conflict
	if d.Stage != "merge" {
		return [2]string{"Updated file", "Local " + d.Stage}, [2]string{"Use updated", "Use local"}
	}
	if c.snap.Operation == "Rebase" {
		names = [2]string{"Updated branch", "Commit being replayed"}
		if i := d.gone(); i >= 0 {
			names[i] += " · deleted"
		}
		return names, [2]string{"Use branch", "Use commit"}
	}
	names, uses = [2]string{"Current", "Incoming"}, [2]string{"Use current", "Use incoming"}
	switch c.snap.Operation {
	case "Cherry-pick":
		names[1], uses[1] = "Picked commit", "Use commit"
	case "Revert":
		names[1], uses[1] = "Without commit", "Use reverted"
	case "":
		names[1], uses[1] = "Stashed", "Use stashed"
	}
	if i := d.gone(); i >= 0 {
		names[i], names[1-i] = "Deleted", "Changed"
	}
	for i, name := range []string{c.snap.Branch, c.incoming} {
		if name != "" {
			names[i] += " · " + name
		}
	}
	return names, uses
}

// Every button on screen, for drawing, clicks and hints alike.
func (a *app) mergeButtons(c *mergeEditor, v *mergeView, f mergeFrame) []mergeButton {
	var list []mergeButton
	mid := func(b box) int { return b.y + (b.h-toolHeight)/2 }
	_, uses := c.sideNames()
	tips := [2]string{uses[0] + " version", uses[1] + " version"}
	left := len(v.regions)
	if left > 0 {
		for side, head := range f.heads {
			label := uses[side]
			w := a.mergeButtonWidth(label)
			if head.w < w+90 {
				label, w = "", 24
			}
			list = append(list, mergeButton{box: box{head.x + head.w - w - 6, mid(head), w, toolHeight}, icon: iconArrowDown, label: label,
				tip: tips[side] + " for this conflict", key: []string{"Alt+1", "Alt+2"}[side], action: mergeAction(side), region: -1})
		}
	}
	d := c.record.Conflict
	save, resolve := "Save", "Mark resolved"
	saveTip, resolveTip := "Save the result without marking it resolved", "Save the result and mark the file resolved"
	if d.Stage != "merge" {
		save, resolve = "Keep draft", "Apply result"
		saveTip, resolveTip = "Keep this result for later", "Restore the file with this result"
	}
	both, undo := "Use both", "Undo"
	if v.gone >= 0 {
		save, resolve, both = "Save", "Keep file", "Delete file"
		resolveTip = "Keep the result and mark the file resolved"
	}
	room := f.bar.w - 150
	fit := func(labels ...*string) {
		used := 30
		if left > 0 {
			used += 2 * 24
		} else if v.gone < 0 {
			used -= a.mergeButtonWidth(both) + 4 // not shown
		}
		if v.gone < 0 {
			used += a.mergeButtonWidth(undo) + 4
		}
		for _, l := range []string{save, resolve, both} {
			used += a.mergeButtonWidth(l) + 4
		}
		for _, l := range labels {
			if used > room {
				used += 24 - a.mergeButtonWidth(*l)
				*l = ""
			}
		}
	}
	if v.gone < 0 {
		fit(&undo)
	}
	fit(&save, &both, &resolve)
	right := f.bar.x + f.bar.w - 6
	add := func(b mergeButton) {
		w := a.mergeButtonWidth(b.label)
		right -= w
		b.box = box{right, mid(f.bar), w, toolHeight}
		right -= 4
		list = append(list, b)
	}
	kind := primaryAction
	if v.unresolved {
		kind = disabledAction
	}
	add(mergeButton{icon: iconCheck, label: resolve, tip: resolveTip, key: "Ctrl+Enter", kind: kind, action: resolveMerge, region: -1})
	add(mergeButton{icon: iconSave, label: save, tip: saveTip, key: "Ctrl+S", action: saveMerge, region: -1})
	if v.gone >= 0 {
		add(mergeButton{icon: iconTrash, label: both, tip: "Accept the deletion and mark the file resolved", key: []string{"Alt+1", "Alt+2"}[v.gone],
			kind: dangerAction, action: mergeAction(v.gone), region: -1})
	}
	// Always there, so the buttons beside it stay in place.
	// A deleted file has no choices to undo, only edits.
	addUndo := func() {
		if v.gone >= 0 {
			return
		}
		kind := plainAction
		if len(c.field.undo) == 0 {
			kind = disabledAction
		}
		add(mergeButton{icon: iconUndo, label: undo, tip: "Undo the last choice or edit", key: "Ctrl+Z", kind: kind, action: undoMerge, region: -1})
	}
	if left == 0 {
		addUndo()
		return list
	}
	add(mergeButton{icon: iconUseBoth, label: both, tip: "Use both versions for this conflict", key: "Alt+3", action: useBoth, region: -1})
	addUndo()
	right -= 6
	add(mergeButton{icon: iconDown, tip: "Next conflict", key: "F7", action: nextConflict, region: -1})
	add(mergeButton{icon: iconUp, tip: "Previous conflict", key: "Shift+F7", action: prevConflict, region: -1})

	// Each conflict in the result has its own choices beside its first line.
	s := a.mergeList(c, v, f, true)
	pane := f.panes[resultPane]
	for i, r := range v.regions {
		y := s.origin() + v.screenRow(true, r.line)*s.stride
		if y+s.stride <= pane.y {
			continue
		} else if y >= pane.y+pane.h {
			break
		}
		labels := [3]string{strings.TrimPrefix(uses[0], "Use "), strings.TrimPrefix(uses[1], "Use "), "both"}
		icons := [3]symbol{iconCheck, iconCheck, iconUseBoth}
		total := 0
		for k := range labels {
			labels[k] = strings.ToUpper(labels[k][:1]) + labels[k][1:]
			total += a.mergeButtonWidth(labels[k]) + 2
		}
		if total > pane.w-f.gutter[resultPane]-14*a.cw {
			labels = [3]string{}
		}
		x := pane.x + pane.w - 4
		h := min(toolHeight, s.stride-2)
		for k := 2; k >= 0; k-- {
			w := a.mergeButtonWidth(labels[k])
			x -= w
			tip := "Use both versions here"
			if k < 2 {
				tip = tips[k] + " here"
			}
			list = append(list, mergeButton{box: box{x, y + (s.stride-h)/2, w, h}, icon: icons[k], label: labels[k], tip: tip, action: mergeAction(k), region: i, small: true})
			x -= 2
		}
	}
	return list
}

func (a *app) mergeButtonAt(x, y int) (mergeButton, bool) {
	c := a.merging()
	if c == nil {
		return mergeButton{}, false
	}
	v, f := a.mergeView(c)
	if !f.area.has(x, y) {
		return mergeButton{}, false
	}
	for _, b := range a.mergeButtons(c, v, f) {
		if b.has(x, y) && (!b.small || f.panes[resultPane].has(x, y)) {
			return b, true
		}
	}
	return mergeButton{}, false
}

func (a *app) drawMergeButton(b mergeButton) {
	over := a.overTool(b.box)
	ink := a.fg
	switch {
	case b.kind != plainAction:
		ink = a.actionFace(b.box, inlineRadius, b.kind, over, false)
	case b.label == "":
		a.toolIcon(b.box, b.icon, over, false)
		return
	default:
		if !over {
			a.fillBox(b.box, a.toolRest())
		}
		a.toolFace(b.box, over, false)
	}
	mid := b.y + b.h/2
	if b.label == "" {
		a.icon(b.icon, b.x+b.w/2, mid, ink)
		return
	}
	tint := ink
	if b.kind == plainAction {
		switch b.action {
		case useCurrent:
			tint = a.mergeInk(mergeCurrent)
		case useIncoming:
			tint = a.mergeInk(mergeIncoming)
		case useBoth, saveMerge, undoMerge:
			tint = a.dim
		}
	}
	a.icon(b.icon, b.x+7+6, mid, tint)
	a.note(b.x+7+mergeButtonIcon, mid+4, b.label, ink)
}

func (p *painter) mergeInk(t mergeTint) ink {
	switch t {
	case mergeCurrent:
		return p.gitNew
	case mergeIncoming:
		return p.incoming
	case mergeEdited:
		return p.gitChanged
	}
	return p.dim
}

func (a *app) drawMergeEditor(c *mergeEditor) {
	v, f := a.mergeView(c)
	a.full()
	a.fillBox(f.area, a.bg)
	active := -1
	if len(v.regions) > 0 {
		active = activeBlock(v.blocks(), c.field.at)
	}
	for side := 0; side < 2; side++ {
		a.drawMergeVersion(c, v, f, side, active)
	}
	a.drawMergeResult(c, v, f, active)
	a.full()

	names, _ := c.sideNames()
	for side, head := range f.heads {
		a.fillBox(head, a.top)
		a.fill(head.x, head.y+head.h-1, head.w, 1, a.border)
		mid := head.y + head.h/2
		tint := a.mergeInk(mergeCurrent + mergeTint(side))
		if side == v.gone {
			tint = a.red
		}
		a.icon(iconDot, head.x+revisionInset+4, mid, tint)
		room := head.w - revisionInset - 26
		if active >= 0 {
			_, uses := c.sideNames()
			w := a.mergeButtonWidth(uses[side])
			if head.w < w+90 {
				w = 24
			}
			room -= w + 6
		}
		a.note(head.x+revisionInset+15, mid+4, a.fitName(&a.small, names[side], room), a.fg)
	}
	a.fill(f.heads[1].x-1, f.area.y, 1, f.bar.y-f.area.y, a.border)
	a.fillBox(f.bar, a.top)
	a.fill(f.bar.x, f.bar.y, f.bar.w, 1, a.border)
	a.fill(f.bar.x, f.bar.y+f.bar.h-1, f.bar.w, 1, a.border)
	buttons := a.mergeButtons(c, v, f)
	end := f.bar.x + f.bar.w
	for _, b := range buttons {
		if b.small {
			a.clip = f.panes[resultPane]
		} else if b.y > f.bar.y {
			end = min(end, b.x)
		}
		a.drawMergeButton(b)
		a.full()
	}
	mid := f.bar.y + f.bar.h/2
	x := f.bar.x + revisionInset
	a.icon(iconMerge, x+5, mid, a.dim)
	x = a.note(x+18, mid+4, "Result", a.fg) + 12
	label, tint := "", a.dim
	switch {
	case c.problem != "":
		label, tint = c.problem, a.red
	case active >= 0:
		label = strconv.Itoa(active+1) + " of " + plural(len(v.regions), "conflict")
	case v.unresolved:
		label, tint = "Leftover conflict markers", a.red
	case v.gone >= 0:
		label, tint = "Keep or delete this file", a.gitChanged
	case c.record.Conflict.Stage == "merge":
		label, tint = "No conflicts left", a.gitNew
	}
	if end-8 > x+20 {
		a.note(x, mid+4, a.fitName(&a.small, label, end-8-x), tint)
	}
	if a.drag == "mergeSplit" || a.overTool(a.mergeHandle(f)) {
		a.fill(f.bar.x, f.bar.y, f.bar.w, 2, a.blue)
	}
	for _, result := range []bool{false, true} {
		s, mode := a.mergeList(c, v, f, result), "mergeTopScroll"
		if result {
			mode = "mergeScroll"
		}
		a.drawScrollbar(s, a.w, a.drag == mode || a.overTool(a.mergeTrack(s)))
	}
	a.full()
}

func (a *app) mergeTrack(s scrollList) box {
	if s.limit() == 0 {
		return box{}
	}
	return box{a.w - scrollW, s.top(), scrollW, s.height}
}

// The top edge of the bar resizes the two halves, and so does the rest of it.
func (a *app) mergeHandle(f mergeFrame) box {
	return box{f.bar.x + splitGrab + 1, f.bar.y - splitGrab, f.bar.w - splitGrab - 1, 2*splitGrab + 1}
}

func (v *mergeView) blocks() []mergeBlock {
	list := make([]mergeBlock, len(v.regions))
	for i, r := range v.regions {
		list[i] = r.mergeBlock
	}
	return list
}

func (a *app) drawMergeVersion(c *mergeEditor, v *mergeView, f mergeFrame, side, active int) {
	pane := f.panes[side]
	s := a.mergeList(c, v, f, false)
	a.shiftY = s.shift(a.scale)
	defer func() { a.shiftY = scrollShift{} }()
	a.clip = pane
	tint := a.mergeInk(mergeCurrent + mergeTint(side))
	if side == v.gone {
		tint = a.red
	}
	origin, changes := s.origin(), v.changes[side]
	text := mergeLineDrawer{app: a, c: c, v: v, side: side, pane: pane, x0: pane.x + f.gutter[side], last: -2}
	first, _ := v.lineAt(false, s.index(s.top()-1))
	region := sort.Search(len(v.regions), func(i int) bool { return v.regions[i].rows[1] > first })
	for i := first; i < len(v.rows); i++ {
		y := origin + v.screenRow(false, i)*s.stride
		if y > pane.y+pane.h {
			break
		}
		height := (v.screenRow(false, i+1) - v.screenRow(false, i)) * s.stride
		line := v.rows[i][side]
		for region < len(v.regions) && v.regions[region].rows[1] <= i {
			region++
		}
		inside := region < len(v.regions) && i >= v.regions[region].rows[0]
		switch {
		case line < 0:
			a.fill(pane.x, y, pane.w, height, a.fg.opacity(9))
		case changes.lines[line]:
			a.fill(pane.x, y, pane.w, height, tint.opacity(30))
		}
		if inside {
			r := v.regions[region]
			strong := tint.opacity(110)
			if region == active {
				strong = tint
				if i == r.rows[0] {
					a.fill(pane.x, y, pane.w, 1, tint.opacity(150))
				}
				if i == r.rows[1]-1 {
					a.fill(pane.x, y+height-1, pane.w, 1, tint.opacity(150))
				}
			}
			a.fill(pane.x, y, 3, height, strong)
		}
		if line < 0 {
			continue
		}
		if changes.cuts[line] {
			a.fill(text.x0-12, y-1, 10, 2, a.red)
		}
		number := a.muted
		if changes.lines[line] {
			number = tint
		}
		text.draw(line, y, number, changes.words[line], tint, 0)
	}
}

func (a *app) drawMergeResult(c *mergeEditor, v *mergeView, f mergeFrame, active int) {
	pane := f.panes[resultPane]
	s := a.mergeList(c, v, f, true)
	a.shiftY = s.shift(a.scale)
	defer func() { a.shiftY = scrollShift{} }()
	a.clip = pane
	origin := s.origin()
	text := mergeLineDrawer{app: a, c: c, v: v, side: resultPane, pane: pane, x0: pane.x + f.gutter[resultPane], last: -2}
	caret, _ := c.caretRow(v)
	first, _ := v.lineAt(true, s.index(s.top()-1))
	region := sort.Search(len(v.regions), func(i int) bool { return v.regions[i].toLine > first })
	for i := first; i < v.panes[resultPane].lines(); i++ {
		y := origin + v.screenRow(true, i)*s.stride
		if y > pane.y+pane.h {
			break
		}
		height := (v.screenRow(true, i+1) - v.screenRow(true, i)) * s.stride
		for region < len(v.regions) && v.regions[region].toLine <= i {
			region++
		}
		inside := region < len(v.regions) && i >= v.regions[region].line
		t := v.tints[i]
		tint, plain := a.mergeInk(t), ink(0)
		var words []textSpan
		if t == mergeCurrent || t == mergeIncoming {
			words = v.changes[t-mergeCurrent].words[v.source[i]]
		}
		if inside {
			r := v.regions[region]
			fill := tint.opacity(30)
			bar := tint
			switch {
			case t == mergeBase:
				fill, plain = a.fg.opacity(12), a.muted
			case i == r.line:
				bar = a.mergeInk(mergeCurrent)
				fill, plain = bar.opacity(58), a.dim
			case i == r.endLine:
				bar = a.mergeInk(mergeIncoming)
				fill, plain = bar.opacity(58), a.dim
			case t == mergeMarker:
				fill, plain = a.fg.opacity(22), a.dim
			}
			a.fill(pane.x, y, pane.w, height, fill)
			if region != active {
				bar = bar.opacity(110)
			}
			a.fill(pane.x, y, 3, height, bar)
		} else if t != mergeSame {
			a.fill(pane.x, y, pane.w, height, tint.opacity(13))
			a.fill(pane.x, y, 2, height, tint)
		}
		number := a.muted
		if i == caret {
			number = a.fg
		} else if t != mergeSame && plain == 0 {
			number = tint
		}
		text.draw(i, y, number, words, tint, plain)
	}
	a.drawMergeCaret(c, v, f, origin)
}

func (a *app) drawMergeCaret(c *mergeEditor, v *mergeView, f mergeFrame, origin int) {
	if a.focus != "code" || !a.caretFocused() {
		return
	}
	line, sub := c.caretRow(v)
	p := v.fragments(resultPane, line)[sub]
	col := mergeCells(c.field.text[p.lo:max(p.lo, c.field.at)], v.key.tab)
	col = hebrewLayout([]byte(c.field.text[p.lo:p.hi]), v.key.tab).edge(col)
	pane := f.panes[resultPane]
	x0 := pane.x + f.gutter[resultPane]
	a.clip = box{x0 - 2, pane.y, pane.x + pane.w - x0 + 2, pane.h}
	y := origin + (v.screenRow(true, line)+sub)*a.lh
	a.caretLine(x0+(p.pad+col)*a.cw-c.col.pixels(a.cw), y, a.lh)
	a.clip = pane
}

// Draw consecutive lines of one pane, carrying the syntax from line to line.
type mergeLineDrawer struct {
	*app
	c     *mergeEditor
	v     *mergeView
	side  int
	pane  box
	x0    int
	last  int
	state syntax
}

// Longer lines are colored a row at a time, not from their start.
const mergeSyntaxLine = 4096

func (t *mergeLineDrawer) draw(line, y int, number ink, words []textSpan, tint, plain ink) {
	a, m := t.app, &t.v.panes[t.side]
	tab := t.v.key.tab
	baseline := y + (a.lh+a.Font)/2 - 2
	if a.prefs.LineNumbers {
		a.lineNumberAt(t.x0, line, baseline, number, false)
	}
	if line != t.last+1 {
		t.state = m.doc.syntaxAt(t.v.kind, line, a.palette)
	}
	t.last = line
	lo, hi := m.line(line)
	start, next := t.state, t.state
	left := t.x0 - t.c.col.pixels(a.cw)
	parts := t.v.fragments(t.side, line)
	clip := t.pane
	defer func() {
		a.clip = clip
		t.state = next
	}()
	for i, p := range parts {
		top := y + i*a.lh
		last := i == len(parts)-1
		if top >= t.pane.y+t.pane.h {
			// Off screen, but the lines after it are too.
			break
		}
		if top+a.lh < t.pane.y && !last {
			continue
		}
		a.clip = box{t.x0, clip.y, max(0, clip.x+clip.w-t.x0), clip.h}
		x := left + p.pad*a.cw
		row := []byte(m.text[p.lo:p.hi])
		rtl := hebrewLayout(row, tab)
		mark := func(from, to int, draw func(x, w int)) {
			from, to = max(from, p.lo), min(to, p.hi)
			if from >= to {
				return
			}
			span := selectionSpan{left: mergeCells(m.text[p.lo:from], tab)}
			span.right = span.left + mergeCells(m.text[from:to], tab)
			rtl.spans(span, func(s selectionSpan) { draw(x+s.left*a.cw, (s.right-s.left)*a.cw) })
		}
		for _, w := range words {
			mark(lo+w.from, lo+w.to, func(x, w int) {
				a.fill(x, top+2, w, a.lh-4, tint.opacity(66))
			})
		}
		if t.side == resultPane {
			f := &t.c.field
			from, to := min(f.at, f.anchor), max(f.at, f.anchor)
			mark(from, to, func(x, w int) { a.fill(x, top, w, a.lh, a.selection) })
			if last && from <= hi && to > hi {
				a.fill(x+mergeCells(m.text[p.lo:p.hi], tab)*a.cw, top, max(4, a.cw/2), a.lh, a.selection)
			}
		}
		switch {
		case plain != 0:
			a.plainCodeText(row, x, t.x0, top-y+baseline, tab, plain)
		case hi-lo > mergeSyntaxLine || rtl != nil:
			s := a.codeText(row, x, t.x0, top-y+baseline, tab, start, i == 0)
			if len(parts) == 1 {
				next = s
			}
		default:
			// Color from the start of the line, which lies to the left of a
			// continuation, and show only this row.
			shown := x + mergeCells(m.text[p.lo:p.hi], tab)*a.cw
			a.clip.w = clamp(shown-a.clip.x, 0, a.clip.w)
			a.clip.x, a.clip.w = max(a.clip.x, x), a.clip.w-max(0, x-a.clip.x)
			behind := mergeCells(m.text[lo:p.lo], tab) * a.cw
			s := a.codeText([]byte(m.text[lo:hi]), x-behind, max(t.x0, x), top-y+baseline, tab, start, true)
			if last {
				next = s
			}
		}
	}
}

func (a *app) plainCodeText(b []byte, x, x0, baseline, tab int, color ink) {
	for len(b) > 0 && x < a.clip.x+a.clip.w {
		n, cells, _ := displayUnit(b)
		if b[0] == '\t' {
			cells = tab
		} else if b[0] > ' ' && x+cells*a.cw > x0 {
			r := []rune(string(b[:n]))[0]
			a.char(&a.code, r, x, baseline, color)
		}
		x += cells * a.cw
		b = b[n:]
	}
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
