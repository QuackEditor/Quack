package main

import (
	"sort"
	"strconv"
	"strings"
)

// All tabs share the split handle, scroll mechanics and bottom inset.
type panelTools struct {
	tabPad                                               int
	terminal, output, problems, pick, copy, clear, close box
	problemsTitle, files                                 string
	summaryWidth                                         int
}

func (a *app) panelTools() panelTools {
	b := a.problemsHeader()
	t := panelTools{close: a.problemsClose()}
	right := t.close.x
	take := func() box {
		if right-b.x < 125+problemsBar {
			return box{}
		}
		right -= problemsBar
		return box{right, b.y, problemsBar, b.h}
	}
	if !a.termVisible() && !a.logs.visible && len(a.problems.shown) > 0 || a.logs.visible && a.logs.current != nil {
		t.copy = take()
	}
	if a.logs.visible && a.logs.current != nil {
		t.clear = take()
	}
	space := max(0, right-b.x)
	if a.logs.visible && a.logs.current != nil {
		space = max(0, space-problemsBar-4)
	}
	t.problemsTitle = "Problems"
	const minPad, maxPad = 4, 15
	tw := toolIconSpace + a.width(&a.small, "Terminal") + 2*maxPad
	pw := toolIconSpace + a.width(&a.small, t.problemsTitle)
	ow := toolIconSpace + a.width(&a.small, "Output")
	if n, w := a.problemCounts(); n+w > 0 {
		// Prefer the severity breakdown, then a single total when space is tight.
		room := space - tw - pw - ow - 4*minPad
		counts := a.problemCountsWidth(n, w)
		if room >= counts {
			// The trailing gap in drawProblemCounts balances the leading gap.
			t.summaryWidth = counts
			files := "in " + plural(len(a.problems.shown), "file")
			if full := problemCountGap + counts + a.width(&a.small, files); full <= room {
				t.files, t.summaryWidth = files, full
			}
			pw += t.summaryWidth
		} else {
			t.problemsTitle += " " + strconv.Itoa(n+w)
			pw = toolIconSpace + a.width(&a.small, t.problemsTitle)
		}
	}
	if space < tw*3 {
		tw = min(24, space/3)
	}
	if spare := space - pw - ow - 4*minPad; spare >= 16 {
		tw = min(tw, spare)
	}
	space -= tw
	if space < pw+ow+4*minPad {
		t.problemsTitle = a.fitName(&a.small, t.problemsTitle, space-ow-4*minPad-toolIconSpace)
		pw = toolIconSpace + a.width(&a.small, t.problemsTitle)
	}
	pad := min(maxPad, (space-pw-ow)/4)
	t.tabPad = max(minPad, pad)
	pw, ow = pw+2*pad, ow+2*pad
	if min(pw, ow) < minToolLabelWidth || pad < minPad {
		pw = min(14+2*maxPad, space/2)
		ow = pw
	}
	t.terminal = box{b.x, b.y, tw, b.h}
	t.output = box{b.x + tw, b.y, ow, b.h}
	t.problems = box{t.output.x + ow, b.y, pw, b.h}
	if a.logs.visible && a.logs.current != nil {
		w := min(max(0, right-t.problems.x-t.problems.w-4), max(120, a.width(&a.small, a.logs.current.label)+32+toolIconSpace))
		if w > 0 {
			t.pick = box{right - w, b.y, w, b.h}
		}
	}
	return t
}
func (t panelTools) hit(x, y int) bool {
	return t.terminal.has(x, y) || t.problems.has(x, y) || t.output.has(x, y) || t.pick.has(x, y) || t.copy.has(x, y) || t.clear.has(x, y) || t.close.has(x, y)
}

func (a *app) drawPanelTools() panelTools {
	t := a.panelTools()
	a.clip = a.problemsHeader()
	a.toolTab(t.terminal, iconTerminal, "Terminal", a.termVisible())
	a.toolTab(t.output, iconOutput, "Output", a.logs.visible)
	active := !a.logs.visible && !a.termVisible()
	label := a.toolTabLabel(t.problems, iconAlertTriangle, t.problemsTitle, active, t.summaryWidth)
	if t.summaryWidth > 0 {
		n, w := a.problemCounts()
		mid := label.y + label.h/2
		x := a.drawProblemCounts(label.x+label.w+problemCountGap, mid, n, w)
		if t.files != "" {
			a.note(x, mid+4, t.files, a.dim)
		}
		label.w += t.summaryWidth
	}
	a.underline(label, active && label.w > 0)
	if t.pick.w > 0 {
		a.dropdownButton(t.pick, a.logs.current.icon, a.logs.current.label)
	}
	if t.clear.w > 0 {
		a.toolIcon(t.clear, iconTrash, a.overTool(t.clear), false)
	}
	if t.copy.w > 0 {
		a.drawProblemCopy(t.copy, !a.problems.copiedUntil.IsZero() && a.problems.copiedRow == nil)
	}
	return t
}

func (a *app) pressPanelTools(e event) {
	t, p := a.panelTools(), &a.logs
	switch x, y := e.x, e.y; {
	case t.close.has(x, y):
		a.showOutputPanel(false)
	case t.problems.has(x, y):
		a.showProblemsPanel()
	case t.terminal.has(x, y):
		if !a.termVisible() {
			a.toggleTerminalPanel()
		} else if a.term.current != nil {
			a.focus = "terminal"
		}
	case t.output.has(x, y):
		a.showOutputPanel(true)
	case t.clear.has(x, y):
		p.current.clear()
	case t.copy.has(x, y):
		if !p.visible {
			a.copyProblems(a.problems.text(), nil)
			return
		}
		a.copyProblems(p.current.text(outputPoint{}, outputPoint{line: len(p.current.lines)}), nil)
	case t.pick.has(x, y):
		current := -1
		var items []menuAction
		for i, ch := range p.channels {
			if ch == p.current {
				current = i
			}
			items = append(items, choice(ch.icon, ch.label, func() { p.selectChannel(ch) }))
		}
		a.showDropdown(func() box { return a.panelTools().pick }, current, items...)
	}
	a.paint = true
}

func (a *app) outputList(b box) scrollList {
	ch := a.logs.current
	s := scrollList{header: b.y, inset: problemsBar, stride: max(16, a.lh), pad: treePad, height: b.h - problemsBar, motion: &a.sideMotion}
	if ch == nil {
		s.pos = &a.logs.emptyRow
		return s
	}
	columns := max(4, (b.w-24-scrollW)/max(1, a.cw))
	// Appends leave unindexed lines. Check before layout also rewraps on resize.
	appended := len(ch.ends) < len(ch.lines)
	s.pos, s.count = &ch.row, ch.layout(columns)
	ch.stride = s.stride
	if limit := s.limit(); ch.lastLimit != limit {
		// When everything fit, zero meant both top and bottom. Only new output
		// should start following the bottom when the scrollbar first appears.
		follow := !ch.report && (ch.lastLimit > 0 || appended) && s.offset() >= ch.lastLimit
		if follow || s.offset() > limit {
			s.moveTo(limit)
		}
		ch.lastLimit, ch.report = limit, false
	}
	return s
}

func (ch *outputChannel) lineAt(row int) (int, int) {
	row += ch.base
	i := sort.Search(len(ch.ends), func(i int) bool { return ch.ends[i] > row })
	if i > 0 {
		row -= ch.ends[i-1]
	} else {
		row -= ch.base
	}
	return i, row * ch.columns
}

func (p outputPoint) location(ch *outputChannel) *outputLocation {
	if p.line >= len(ch.lines) {
		return nil
	}
	link := ch.lines[p.line].location
	if link == nil || link.Path == "" {
		return nil
	}
	return link
}

func (p outputPoint) before(other outputPoint) bool {
	return p.line < other.line || p.line == other.line && p.at < other.at
}
func (ch *outputChannel) text(start, end outputPoint) string {
	if end.before(start) {
		start, end = end, start
	}
	var b strings.Builder
	for i := start.line; i <= end.line && i < len(ch.lines); i++ {
		l := ch.lines[i]
		lo, hi := 0, len(l.text)
		if i == start.line {
			lo = clamp(start.at, 0, hi)
		}
		if i == end.line {
			hi = clamp(end.at, lo, hi)
		}
		b.WriteString(l.text[lo:hi])
		if l.newline && i < end.line {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func outputUnit(text string) (int, int) {
	if text[0] >= 32 && text[0] < 128 && (len(text) == 1 || text[1] < 128) {
		return 1, 1
	}
	n, w, _ := displayUnit([]byte(text))
	if text[0] == '\t' {
		w = 4
	}
	return n, w
}

func (a *app) outputHit(s scrollList, x, y int) outputPoint {
	ch := a.logs.current
	i, col := ch.lineAt(s.index(y))
	if i >= len(ch.lines) {
		return outputPoint{line: len(ch.lines)}
	}
	target := col*max(1, a.cw) + max(0, x-a.Width-12)
	text := ch.lines[i].text
	at := 0
	for pen := 0; at < len(text); {
		n, w := outputUnit(text[at:])
		if target < pen+w*a.cw/2 {
			break
		}
		pen += w * a.cw
		at += n
	}
	return outputPoint{i, at}
}
func (a *app) selectOutput(e event) {
	p := &a.logs
	if !p.visible || a.problemsHeight() == 0 {
		a.drag = ""
		return
	}
	s := a.problemsList()
	if e.y < s.top() || e.y > s.top()+s.height {
		s.moveTo(s.offset() + e.y - clamp(e.y, s.top(), s.top()+s.height))
	}
	p.head = a.outputHit(s, e.x, e.y)
	a.paint = true
	if e.kind == evUp {
		a.drag = ""
		if p.head != p.anchor {
			a.copyProblems(p.current.text(p.anchor, p.head), nil)
		} else if a.problemsPanel().has(e.x, e.y) {
			a.outputJump(p.head.location(p.current))
		}
	}
}

func (a *app) drawOutput(b box, s scrollList) {
	ch := a.logs.current
	start, end := a.logs.anchor, a.logs.head
	if end.before(start) {
		start, end = end, start
	}
	baseline := a.codeBaseline(a.Font)
	first := s.index(s.top() - 1)
	i, col := ch.lineAt(first)
	origin := s.origin()
	// Walk each visible logical line once, even when it wraps many times.
	for ; i < len(ch.lines); i++ {
		l := &ch.lines[i]
		row := ch.ends[i] - ch.base - l.height(ch.columns)
		if origin+row*s.stride >= s.top()+s.height {
			break
		}
		runs := l.runs
		style := outputStyle{}
		link := l.location != nil && l.location.Path != ""
		for at, c := 0, 0; at < len(l.text); {
			y := origin + (row+c/ch.columns)*s.stride
			if y >= s.top()+s.height {
				break
			}
			n, w := outputUnit(l.text[at:])
			if c >= col {
				for len(runs) > 0 && runs[0].start <= at {
					style = runs[0].style
					runs = runs[1:]
				}
				x := b.x + 12 + c%ch.columns*a.cw
				fg := a.outputColor(style.fg)
				if link {
					fg = a.blue
				}
				if style.dim {
					fg = fg.opacity(155)
				}
				pt := outputPoint{i, at}
				if a.drag == "outputSelect" && !pt.before(start) && pt.before(end) {
					a.fill(x, y, w*a.cw, s.stride, a.selection)
				} else if style.bg != 0 {
					a.fill(x, y, w*a.cw, s.stride, a.outputColor(style.bg))
				}
				if l.text[at] != '\t' {
					font := &a.code
					if style.italic {
						if a.outputItalic.Face == nil {
							a.outputItalic = face{a.code.Face, make(map[rune]glyph)}
						}
						font = &a.outputItalic
					}
					base := y + baseline
					text := l.text[at : at+n]
					a.label(font, x, base, text, fg)
					if style.bold {
						a.label(font, x+1, base, text, fg.opacity(145))
					}
					if style.underline || link {
						a.fill(x, base+2, w*a.cw, 1, fg)
					}
				}
			}
			at += n
			c += w
		}
		col = 0
	}
}
