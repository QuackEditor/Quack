package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// A file's header also takes the lower half of the empty row above it. The
// first one has the list's padding there instead.
func (a *app) overviewRise() int { return a.lh / 2 }

func (a *app) overviewText() int { // where the text of a line starts
	return a.Width + 2*(a.overview().numbers+2*overviewNumberPad) + 20
}

func (a *app) overviewList() scrollList {
	o := a.overview()
	if o.digits == 0 && o.loading == nil {
		most := 99
		for _, f := range o.files {
			for i := len(f.lines) - 1; i >= 0; i-- {
				// Numbers grow, so the last line of each side has the largest.
				most = max(most, f.lines[i].old, f.lines[i].line)
				if f.lines[i].sign == ' ' {
					break
				}
			}
		}
		o.digits = len(strconv.Itoa(most))
	}
	o.numbers = o.digits * a.width(&a.small, "0")
	cols := max(8, (a.w-a.overviewText()-scrollW-4)/max(1, a.cw))
	if o.loading == nil && o.cols != cols {
		o.layout(cols, a.Wraps)
	}
	top := a.barHeight() + revisionBar
	return scrollList{header: top, pos: &o.row, stride: a.lh, pad: a.overviewRise(), height: a.editorBottom() - a.findBarHeight() - top, count: len(o.rows), motion: &a.wheel}
}

// Lay out the rows again after a resize or a fold, keeping the line at the
// top of the page in place.
func (o *commitOverview) layout(cols int, wraps map[string]bool) {
	var top overviewSpot
	part := o.row - position(int(o.row))
	keep := len(o.rows) > 0 && int(o.row) < len(o.rows)
	if keep {
		r := o.rows[int(o.row)]
		top = overviewSpot{r.file, r.line}
	}
	o.cols, o.rows, o.heads = cols, o.rows[:0], o.heads[:0]
	o.hunks = o.hunks[:0]
	for i := range o.files {
		f := &o.files[i]
		if i > 0 {
			o.rows = append(o.rows, overviewRow{file: i, line: overviewGap})
		}
		o.heads = append(o.heads, len(o.rows))
		o.rows = append(o.rows, overviewRow{file: i, line: overviewHead})
		if f.folded {
			continue
		}
		if f.info != "" {
			o.rows = append(o.rows, overviewRow{file: i, line: overviewInfo})
		}
		kind := syntaxFor(f.name)
		rules := wrapRules{cols: cols, tab: 4, code: !kind.prose()}
		wrap, set := wraps[f.name]
		wrap = wrap || !set // like other comparisons
		for n := range f.lines {
			text := f.lines[n].text
			row := overviewRow{file: i, line: n, to: len(text)}
			if f.lines[n].sign == '@' {
				o.hunks = append(o.hunks, len(o.rows))
			}
			// A tab takes at most four cells.
			if !wrap && f.lines[n].sign != ':' || f.lines[n].sign == '@' || len(text)+3*strings.Count(text, "\t") <= cols {
				o.rows = append(o.rows, row)
				continue
			}
			b := []byte(text)
			indent := 0
			for from := 0; from < len(b); {
				row.from, row.indent = from, indent
				from += max(1, rules.cut(b[from:], indent))
				row.to = min(from, len(b))
				o.rows = append(o.rows, row)
				indent = rules.continuation(b)
			}
		}
		if f.left > 0 {
			o.rows = append(o.rows, overviewRow{file: i, line: len(f.lines)})
		}
	}
	if keep {
		o.row = position(o.find(top)) + part
	}
}

// The first row at a place, or after it when it is folded away.
func (o *commitOverview) find(at overviewSpot) int {
	return sort.Search(len(o.rows), func(i int) bool {
		return !(overviewSpot{o.rows[i].file, o.rows[i].line}).before(at)
	})
}

// The header pinned to the top belongs to the file under it. The next one
// pushes it out.
func (a *app) pinnedFile(s scrollList) (file, y int) {
	o := a.overview()
	at := func(i int) int { return s.origin() + o.heads[i]*s.stride - a.overviewRise() }
	i := sort.Search(len(o.heads), func(i int) bool { return at(i) > s.top() }) - 1
	if i < 0 {
		return -1, 0
	}
	y = s.top()
	if i+1 < len(o.heads) {
		y = min(y, at(i+1)-s.stride-a.overviewRise())
	}
	return i, y
}

// In Git Changes the next hunk or the gap before the next file pushes
// the current hunk heading up behind the pinned file header.
func (a *app) pinnedHunk(s scrollList) (row, y int) {
	if a.review == nil {
		return -1, 0
	}
	o := a.review.page
	top := s.top() + a.overviewRise() + s.stride
	at := s.index(top)
	next := sort.Search(len(o.hunks), func(i int) bool { return o.hunks[i] > at })
	if next == 0 {
		return -1, 0
	}
	row = o.hunks[next-1]
	end := len(o.rows)
	if next < len(o.hunks) {
		end = o.hunks[next]
	}
	if file := o.rows[row].file + 1; file < len(o.heads) {
		end = min(end, o.heads[file]-1)
	}
	if at >= end {
		return -1, 0
	}
	return row, min(top, s.origin()+(end-1)*s.stride)
}

// The row under the pointer. A pinned header covers the row behind it.
func (a *app) overviewAt(x, y int) (overviewRow, bool) {
	o := a.overview()
	if o == nil || o.loading != nil || x <= a.Width+splitGrab || x >= a.w-scrollW {
		return overviewRow{}, false
	}
	s := a.overviewList()
	if y < s.top() || y >= s.top()+s.height {
		return overviewRow{}, false
	}
	if file, top := a.pinnedFile(s); file >= 0 && y < top+s.stride+a.overviewRise() {
		return overviewRow{file: file, line: overviewHead}, true
	}
	if i, top := a.pinnedHunk(s); i >= 0 && y >= top && y < top+s.stride {
		return o.rows[i], true
	}
	if i := s.index(y); i >= 0 && i < len(o.rows) {
		r := o.rows[i]
		if r.line == overviewGap && y >= s.origin()+(i+1)*s.stride-a.overviewRise() {
			r.line = overviewHead
		}
		return r, true
	}
	return overviewRow{}, false
}

func (a *app) drawOverviewHead(file, y, h int, over bool) {
	f := &a.overview().files[file]
	x, w := a.Width, a.w-a.Width
	bg := a.top
	if over {
		bg = bg.mix(a.fg, 14)
	}
	a.fill(x, y, w, h, bg)
	if y > a.barHeight()+revisionBar { // the bar above has a line already
		a.topLine(x, y, w, a.border)
	}
	a.bottomLine(x, y+h, w, a.border)
	mid := y + h/2
	a.icon(foldIcon(!f.folded), x+14, mid, a.dim)
	a.fileIcon(x+28, mid, f.name)
	right := a.w - scrollW - 8
	if b, action := a.overviewStageButton(f, overviewHead, y, h); b.w > 0 {
		a.drawOverviewStage(b, action, over)
		right = b.x - 10
	}
	count := func(sign string, n int, color ink) {
		if n > 0 {
			label := sign + strconv.Itoa(n)
			right -= a.width(&a.small, label)
			a.note(right, mid+4, label, color)
			right -= 6
		}
	}
	if f.comments > 0 && right-x > 280 {
		label := plural(f.comments, "comment")
		right -= a.width(&a.small, label)
		a.note(right, mid+4, label, a.blue)
		right -= 12
	}
	count("−", f.removed, a.red)
	count("+", f.added, a.gitNew)
	badge := f.kind.badge()
	right -= a.width(&a.small, badge)
	a.note(right, mid+4, badge, a.gitColor(f.kind))
	a.patchLabel(overviewSpot{file, overviewHead}, &a.files, f.heading(), x+52, mid, mid+a.fileBaseline, max(0, right-x-62), a.fg)
}

func (a *app) drawOverviewHunk(o *commitOverview, r overviewRow, y int, over bool) {
	f := &o.files[r.file]
	at := overviewSpot{r.file, r.line}
	a.fill(a.Width, y, a.w-a.Width, a.lh, a.blue.opacity(20))
	if o.selected(at) {
		a.fill(a.Width, y, a.w-a.Width, a.lh, a.selection)
	}
	right := a.w - scrollW
	if b, action := a.overviewStageButton(f, r.line, y, a.lh); b.w > 0 {
		a.drawOverviewStage(b, action, over)
		right = b.x - 8
	}
	text, mid := a.overviewText(), y+a.lh/2
	a.patchLabel(at, &a.small, f.lines[r.line].text, text, mid, mid+4, max(0, right-text), a.dim)
}

const reviewMergeLabel = "Review Merge…"

func (a *app) overviewMergeButton(o *commitOverview) box {
	if o.reviewMerge == nil {
		return box{}
	}
	b := a.revisionClose()
	width := a.width(&a.small, reviewMergeLabel) + 18
	if b.x-a.Width < width+90 {
		width = panelHeaderHeight
	}
	if b.x-a.Width < width+8 {
		return box{}
	}
	b.x, b.w = b.x-width, width
	return b
}

func (a *app) drawOverview(o *commitOverview) {
	s := a.overviewList()
	x, w := a.Width, a.w-a.Width
	heading := a.beginPanelHeader(a.comparisonHeader())
	mid := heading.mid
	right := a.revisionClose().x
	if b := a.overviewMergeButton(o); b.w > 0 {
		right = b.x
		if b.w == panelHeaderHeight {
			a.toolIcon(b, iconMerge, a.overTool(b), false)
		} else {
			a.toolButton(b, reviewMergeLabel, false, a.overTool(b))
		}
	}
	room := max(0, min(w/2, right-x-revisionInset-8))
	at := a.revisionTitle(a.Width+revisionInset, mid+4, a.fitName(&a.small, o.title, room)) + 12
	label := changedFilesLabel(o.count)
	if at+a.width(&a.small, label) < right-90 {
		at = a.note(at, mid+4, label, a.fg) + 12
		if o.added > 0 {
			at = a.note(at, mid+4, "+"+strconv.Itoa(o.added), a.gitNew) + 6
		}
		if o.removed > 0 {
			a.note(at, mid+4, "−"+strconv.Itoa(o.removed), a.red)
		}
	}
	heading.finishWithClose()
	if o.loading != nil {
		if v := a.inspection(); (v == nil || v.labelAt.IsZero()) && (a.review == nil || a.review.labelAt.IsZero()) {
			a.drawEditorLoading()
		}
		return
	}
	if o.note == noChangesLabel {
		a.emptyPanelLabel(x, s.top(), w, o.note)
		return
	}
	if o.note != "" {
		a.note(x+18, s.top()+26, a.fitName(&a.small, o.note, w-36), a.dim)
		return
	}
	s.bound()
	over, hovering := overviewRow{}, false
	if a.drag == "" && !a.popupOpen() && !a.confirming() {
		over, hovering = a.overviewAt(a.mx, a.my)
	}
	hovered := func(file int) bool { return hovering && over.line == overviewHead && over.file == file }
	pane := box{x, s.top(), w, s.height}
	a.clip = pane
	a.shiftY = s.shift(a.scale)
	number := func(right, y, n int, color ink) {
		if n > 0 {
			num := strconv.Itoa(n)
			a.noteRight(right, y, num, color)
		}
	}
	text := a.overviewText()
	pinned, pinY := a.pinnedHunk(s)
	for i := s.index(s.top() - 1); i < len(o.rows); i++ {
		y := s.origin() + i*s.stride
		if y-a.overviewRise() >= s.top()+s.height {
			break
		}
		r := o.rows[i]
		f := &o.files[r.file]
		note := y + a.lh/2 + 4
		switch {
		case r.line == overviewHead:
			a.drawOverviewHead(r.file, y-a.overviewRise(), s.stride+a.overviewRise(), hovered(r.file))
			continue
		case r.line == overviewInfo:
			a.note(x+28, note, f.info, a.dim)
			continue
		case r.line == len(f.lines) && f.left > 0:
			a.note(text, note, fmt.Sprintf("%d more lines · open the file to see them", f.left), a.dim)
			continue
		case r.line == overviewGap || r.line >= len(f.lines):
			continue
		}
		line := &f.lines[r.line]
		selected := o.selected(overviewSpot{r.file, r.line})
		if line.sign == '@' {
			if i != pinned {
				a.drawOverviewHunk(o, r, y, hovering && over == r)
			}
			continue
		}
		if line.sign == ':' {
			a.fill(x, y, w, s.stride, a.blue.opacity(19))
			a.fill(text-12, y, 2, s.stride, a.blue)
			if r.from == 0 {
				a.note(x+overviewNumberPad, note, "Review", a.blue)
			}
			if selected {
				a.fill(x, y, w, s.stride, a.selection)
			}
			a.clip.x, a.clip.w = text, max(0, a.w-text-scrollW)
			a.patchText(overviewSpot{r.file, r.line}, false, []byte(line.text), r.from, r.to, text, text, y, 4, plainCode)
			a.clip = pane
			continue
		}
		color := a.dim
		switch line.sign {
		case '-':
			color = a.red
		case '+':
			color = a.gitNew
		}
		if line.sign != ' ' {
			a.fill(x, y, w, s.stride, color.opacity(32))
		}
		if selected {
			a.fill(x, y, w, s.stride, a.selection)
		}
		if r.from == 0 {
			number(x+overviewNumberPad+o.numbers, note, line.old, color)
			number(x+3*overviewNumberPad+2*o.numbers, note, line.line, color)
			if line.sign != ' ' {
				a.note(text-14, note, string(line.sign), color)
			}
		}
		left := text + r.indent*a.cw
		a.clip.x, a.clip.w = left, max(0, a.w-left-scrollW)
		a.patchText(overviewSpot{r.file, r.line}, false, []byte(line.text), r.from, r.to, left, left, y, 4, syntaxFor(f.name))
		a.clip = pane
	}
	a.shiftY = scrollShift{}
	if pinned >= 0 {
		r := o.rows[pinned]
		a.fill(x, pinY, w, s.stride, a.bg)
		a.drawOverviewHunk(o, r, pinY, hovering && over == r)
	}
	if file, y := a.pinnedFile(s); file >= 0 {
		a.drawOverviewHead(file, y, s.stride+a.overviewRise(), hovered(file))
	}
	a.drawScrollbar(s, a.w, a.drag == "overviewScroll" || a.mx >= a.w-scrollW)
	a.full()
}

func (o *commitOverview) selected(at overviewSpot) bool {
	lo, hi := o.anchor, o.head
	if hi.before(lo) {
		lo, hi = hi, lo
	}
	return o.picked && !at.before(lo) && !hi.before(at)
}

func (o *commitOverview) selection() string {
	var text strings.Builder
	for i := range o.files {
		f := &o.files[i]
		if f.folded {
			continue
		}
		for n, line := range f.lines {
			if line.sign != '@' && line.sign != ':' && o.selected(overviewSpot{i, n}) {
				text.WriteString(line.text)
				text.WriteByte('\n')
			}
		}
	}
	return text.String()
}

func (a *app) foldOverview(o *commitOverview, file int) {
	a.stopScroll()
	o.files[file].folded = !o.files[file].folded
	o.layout(o.cols, a.Wraps)
	// The header may have been pinned over its lines.
	o.row = min(o.row, position(o.heads[file]))
	a.paint = true
}

// Open a file from its header, or from a line at that line.
func (a *app) openOverview(o *commitOverview, r overviewRow) {
	if o.external {
		if r.line == overviewHead {
			a.foldOverview(o, r.file)
		}
		return
	}
	f := &o.files[r.file]
	line := 0
	if r.line >= 0 && len(f.lines) > 0 {
		// A removed line has no number of its own in the new version.
		for n := min(r.line, len(f.lines)-1); n < len(f.lines) && line == 0; n++ {
			line = f.lines[n].line
		}
	}
	if a.review != nil {
		a.openChangeFromOverview(f.name, line)
		return
	}
	if a.inspection() == nil {
		a.openKept(a.current())
	}
	v := a.inspection()
	i := sort.SearchStrings(v.paths, f.name)
	if i >= len(v.paths) || v.paths[i] != f.name {
		return
	}
	v.line = line
	a.inspectFile(v, i)
}

func (a *app) overviewMouse(e event) bool {
	o := a.overview()
	if o == nil || a.drag != "" && a.drag != "overviewSelect" || e.kind == evWheel {
		return false
	}
	if a.drag == "overviewSelect" {
		if e.kind == evUp {
			a.drag = ""
		} else if e.kind == evMouse && len(o.rows) > 0 {
			s := a.overviewList()
			i := clamp(s.index(e.y), 0, len(o.rows)-1)
			o.head = overviewSpot{o.rows[i].file, o.rows[i].line}
			a.revealRow(s, i, 0)
			a.paint = true
		}
		return true
	}
	if e.x <= a.Width+splitGrab || e.y < a.barHeight() || e.y >= a.editorBottom() || a.problemsHandle().has(e.x, e.y) {
		return false
	}
	r, ok := a.overviewAt(e.x, e.y)
	stage := ok && a.overviewStageAt(o, r, e.x, e.y)
	review := a.overviewMergeButton(o).has(e.x, e.y)
	if e.kind == evMouse {
		if a.win != nil {
			a.win.linkPointer(review || stage || ok && r.line == overviewHead || a.revisionClose().has(e.x, e.y))
		}
		a.paint = true
		return true
	}
	if e.kind != evDown {
		return false
	}
	a.focus, a.paint = "code", true
	if e.button != 1 {
		return true
	}
	s := a.overviewList()
	switch {
	case a.revisionClose().has(e.x, e.y):
		a.closePreview()
	case review:
		o.reviewMerge(a)
	case o.busy():
		return true
	case e.x >= a.w-scrollW && e.y >= s.top():
		a.startDrag(s, e.y, "overviewScroll")
	case !ok:
		o.picked = false
	case stage:
		// The next file or hunk can move under a second click.
		if e.clicks < 2 {
			a.stageOverview(&o.files[r.file], r.line)
		}
	case r.line == overviewHead:
		if e.x < a.Width+28 {
			a.foldOverview(o, r.file)
		} else {
			a.openOverview(o, r)
		}
	case e.clicks == 2:
		a.openOverview(o, r)
	default:
		at := overviewSpot{r.file, r.line}
		if !e.shift || !o.picked {
			o.anchor = at
		}
		o.head, o.picked = at, true
		a.drag = "overviewSelect"
	}
	return true
}

func (a *app) overviewKey(e event) bool {
	o := a.overview()
	if o == nil || o.loading != nil || len(o.rows) == 0 || e.alt {
		return false
	}
	s := a.overviewList()
	if a.focus == "tree" && !e.ctrl {
		// The sidebar keeps the arrows for its files.
		if e.key != "PageUp" && e.key != "PageDown" && e.key != "Home" && e.key != "End" && e.key != "F7" {
			return false
		}
	} else if a.focus != "code" {
		return false
	}
	switch {
	case e.ctrl && !e.shift && e.key == "C" && o.picked:
		if text := o.selection(); text != "" && !copyText(text) {
			a.copyFailed("the text")
		}
	case e.ctrl && !e.shift && e.key == "A":
		o.anchor, o.head, o.picked = overviewSpot{}, overviewSpot{len(o.files), 0}, true
	case e.key == "F7":
		a.stepOverview(e.shift)
	default:
		if !a.scrollPageKey(e, s, 2) {
			return false
		}
	}
	a.paint = true
	return true
}

// Bring the next chunk under the pinned header.
func (a *app) stepOverview(reverse bool) {
	o, s := a.overview(), a.overviewList()
	at := int(s.destination())/s.stride + 1
	step := 1
	if reverse {
		step = -1
	}
	for i := at + step; i >= 0 && i < len(o.rows); i += step {
		r := o.rows[i]
		if r.line >= 0 && r.line < len(o.files[r.file].lines) && o.files[r.file].lines[r.line].sign == '@' {
			a.scrollTo(s, float64((i-1)*s.stride))
			return
		}
	}
}
