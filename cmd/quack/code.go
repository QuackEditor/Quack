package main

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

var keywords = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq("if else for while do loop return switch case default break continue goto in of as import from export package namespace using use include require let var const type struct interface class extends implements enum new delete void function func fn def async await yield throw throws try catch finally except raise then end local match select range go defer chan map pub public private protected static union operator sizeof template abstract override this self super mut impl where trait mod pass lambda with elif None true false null nil undefined True False not and or is typeof instanceof string bool int int64 uint byte float32 float64 number char double auto") {
		m[w] = true
	}
	return m
}()

func ident(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$' || c >= 128
}
func digit(c byte) bool { return c >= '0' && c <= '9' }

// Line-local tokens intentionally tolerate incomplete code. Work is bounded
// to the visible columns, even on a minified bundle.
func (a *palette) token(b []byte) (int, ink) {
	c := b[0]
	if c == '#' || c == '/' && len(b) > 1 && (b[1] == '/' || b[1] == '*') {
		return len(b), a.muted
	}
	if c == '\'' || c == '"' || c == 96 {
		for i := 1; i < len(b); i++ {
			if b[i] == '\\' {
				i++
			} else if b[i] == c {
				return i + 1, a.green
			}
		}
		return len(b), a.green
	}
	if ident(c) {
		i := 1
		for i < len(b) && (ident(b[i]) || digit(b[i])) {
			i++
		}
		if keywords[string(b[:i])] {
			return i, a.purple
		}
		if i < len(b) && b[i] == '(' {
			return i, a.function
		}
		if c >= 'A' && c <= 'Z' {
			return i, a.teal
		}
		return i, a.fg
	}
	if digit(c) {
		i := 1
		for i < len(b) && (digit(b[i]) || b[i] == '.' || ident(b[i])) {
			i++
		}
		return i, a.gold
	}
	if bytes.IndexByte([]byte("+-*/%!=&|:<>?"), c) >= 0 {
		return 1, a.teal
	}
	return 1, a.dim
}

func (a *app) codeView() {
	a.replacementGaps = a.replacementGaps[:0]
	a.refreshSymbolLink()
	a.blame.hits = a.blame.hits[:0]
	if p := a.page(); p != nil {
		a.drawPage(p)
		return
	}
	if o := a.overview(); o != nil {
		a.drawOverview(o)
		return
	}
	if v := a.inspection(); v != nil && a.revision == nil {
		if v.busy() {
			if v.labelAt.IsZero() {
				a.drawEditorLoading()
			}
		} else {
			a.note(a.editorLeft()+14, a.editorTop()+28, a.fitName(&a.small, v.note, a.editorEdge()-a.editorLeft()-25), a.dim)
		}
		return
	}
	topBar := a.editorTop()
	d := a.doc()
	if p := a.revision; p != nil && p.old == nil {
		if p.labelAt.IsZero() {
			a.drawEditorLoading()
		}
		return
	}
	if d == nil {
		if t := a.current(); t != nil {
			if t.merges() {
				if a.loading.merge && a.loading.mergeAt.IsZero() {
					a.drawEditorLoading()
				}
			} else if t.diff != nil {
				a.note(a.editorLeft()+14, topBar+28, a.fitName(&a.small, "Select this tab again to load its changes", a.editorEdge()-a.editorLeft()-25), a.dim)
			} else if t.missing {
				a.missingFilePanel(t, a.editorBottom())
			}
			return
		}
		a.drawStart()
		return
	}
	if d.binary() {
		a.hexView(d)
		return
	}
	s := a.editorList()
	if d.src.ready == nil {
		s.bound()
	}
	if p := a.revision; p != nil {
		a.drawRevisionBar(p)
		edge, right := a.revisionPane(false)
		a.drawCodePane(s, p.old, edge, right)
		if p.split {
			edge, right = a.revisionPane(true)
			a.drawCodePane(s, p.draft, edge, right)
		}
		if p.split && !p.stacked {
			mid := edge
			a.full()
			a.leftLine(mid, topBar, a.editorBottom()-topBar, a.border)
		}
	} else {
		if a.workBar() {
			a.drawWorkBar()
		}
		if a.changes.open != nil {
			d.row = a.changes.sourceRow()
		}
		a.drawCodePane(s, d, a.editorLeft(), a.codeRight())
	}
	a.finishEditor(s)
}

// Round columns relative to the first cell, then move the whole grid.
// Rounding each window coordinate changes the spacing at fractional DPI
// whenever the sidebar moves, even by a single logical pixel.
func (p *painter) codeShift(x0 int, scroll scrollShift) scrollShift {
	return scrollShift{scroll.logical - x0, scroll.physical - p.px(x0)}
}

func (a *app) plainDrawCodePane(s scrollList, d *document, edge, right, covered int) {
	t := d.root
	size := d.indent.size()
	topBar := s.top()
	x0 := edge + a.documentGutter(d)
	columns := a.documentColumns(d, right-x0)
	if d.src.ready == nil {
		columns.bound()
	}
	active := a.passive == nil && d == a.doc()
	p := a.revision
	var gaps lineGaps
	if p != nil {
		gaps = p.gaps(d == p.draft)
	}
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	horizontal := columns.shift(a.scale)
	grid := a.codeShift(x0, horizontal)
	scrollX := horizontal.logical
	leftCol := max(0, scrollX/a.cw)
	cols := (right-x0)/a.cw + 2
	pane := box{edge, topBar, right - edge, s.height}
	if a.zen {
		pane.x = x0 - 2
		pane.w = right - pane.x
	}
	textPane := box{x0 - 2, topBar, right - x0 + 2, s.height}
	a.clip = pane
	q := a.search.text
	if a.quick {
		q = ""
	}
	find := (active || p != nil && p.draft.readOnly) && a.findOpen() && !(a.searchFocused() && a.replacingProject())
	preview := a.inlinePreview(d, find)
	var target, selected cursor
	at := d.main().Head
	if find {
		if active {
			target = a.matchSummary().target
			selected = cursor{d.main().lo(), d.main().hi()}
		}
		if a.findFocused() && !target.empty() {
			at = target.lo()
		}
		q = a.field.text
	}
	m := a.findMatcher(q)
	if !find {
		m = a.searchMatcher()
	}
	act := t.prefix(at).lines
	// Allow one pixel either side for fractional scroll at the clip edge.
	h := a.changes.open
	sourceLine := h.sourceLine
	if p != nil {
		sourceLine = gaps.source
	} else if d.folds != nil {
		sourceLine = d.folds.source
	}
	firstRow := s.index(topBar + covered - 1)
	var problems map[int]*diagnosticRow
	var colors map[int]*semanticLine
	if diagnostics := a.paneDiagnostics(d); diagnostics != nil {
		problems = diagnostics.visible(sourceLine(firstRow), sourceLine(s.index(topBar+s.height)), size)
		colors = a.semanticRows(d)
	}
	kind, _ := d.languageFor(a.paneName(d))
	state := a.codeSyntax(d, kind, sourceLine(firstRow))
	brackets := a.highlightBrackets(d, active)
	var guides guideRun
	var selection selectionRun
	showGuides := a.prefs.IndentGuides && leftCol < guideLevels*size
	for row := firstRow; row < s.count; row++ {
		y := origin + s.rowTop(row)
		if y > topBar+s.height {
			break
		}
		baseline := y + a.codeBaseline(a.Font)
		line := sourceLine(row)
		if d.folds != nil && row > firstRow && line != sourceLine(row-1)+1 {
			state = a.codeSyntax(d, kind, line)
			guides = guideRun{}
		}
		if s.hint.replaces(line) {
			state = a.codeSyntax(d, kind, line+1)
			continue
		}
		if p != nil && p.hides(d == p.draft, row) {
			continue
		}
		if p != nil && (gaps.view(line) != row || line >= t.lines()) {
			a.drawRevisionGap(p, row, y, baseline, pane, x0, horizontal)
			continue
		}
		if p == nil && h != nil && row != h.viewRow(line) {
			a.hunkRow(row, y, baseline, horizontal)
			continue
		}
		num := a.muted
		if active && line == act {
			num = a.fg
			// While typing in Find the target is the place to look.
			// Changed lines keep one fill per kind of change.
			if a.prefs.HighlightLine && !(find && a.findFocused()) && (p == nil || p.hunkAt(row) == nil) {
				a.fill(pane.x, y, pane.w, a.lh, a.lineBG)
			}
		}
		if h != nil && line >= h.line && line < h.line+h.added {
			a.fill(a.editorLeft(), y, a.editorEdge()-a.editorLeft(), a.lh, a.gitNew.opacity(33))
			if a.changes.pick.selected(row) {
				a.fill(a.editorLeft(), y, a.editorEdge()-a.editorLeft(), a.lh, a.selection)
			}
			a.icon(iconPlus, a.markerX(), y+a.lh/2, a.gitNew)
			num = a.gitNew
		}
		ending := len(a.changes.endingMarks) > 0 && a.endingMarked(d, line)
		if ending {
			a.drawEndingMark(x0, y)
		}
		var replacement cursor
		if p != nil {
			if change := p.hunkAt(row); change != nil {
				num = a.drawRevisionMark(p, change, d == p.draft, y, pane, x0, true)
				replacement = p.replacement(change, d == p.draft)
				if p.picked != nil && p.picked.side(d == p.draft)[line] {
					a.fill(pane.x, y, pane.w, a.lh, a.selection)
				}
			}
		}
		var issues *diagnosticRow
		if problems != nil {
			issues = problems[line]
		}
		if issues != nil {
			num = a.diagnosticColor(issues.spans[0].item.Severity)
			a.fill(a.editorLeft(), y, right-a.editorLeft(), a.lh, num.opacity(20))
		}
		if !a.zen && a.prefs.LineNumbers {
			if p != nil && p.split && p.stacked {
				a.drawStackedNumbers(p, x0, row, baseline, num)
			} else {
				a.lineNumberAt(x0, line, baseline, num, line == t.lines()-1 && d.src.ready != nil)
			}
		}
		left := t.start(line)
		end := t.end(line)
		startCol := t.prefix(left).cells(size)
		a.shiftX = grid
		a.clip = textPane
		rowStart := len(a.list)
		// Finish short lines even when partially hidden, so horizontal
		// scrolling cannot change the syntax of the next row. INI
		// also needs the first separator to distinguish keys from values.
		context := (d.syntax != nil || kind.ini()) && end-left <= syntaxLineLimit
		from := left
		var b []byte
		var rtl hebrewRuns
		var markup *markupLine
		if context || t != nil && t.widths.mayHaveUnicode && end-left <= maxDirectionalLine {
			b = t.read(left, end)
			rtl = hebrewLayout(b, size)
		} else {
			from, b = t.visibleText(line, left, end, leftCol, cols, size)
		}
		if !context && state.kind == htmlCode {
			markup = d.syntax.markupAt(line, left, end, from, state)
			state = markup.value
		}
		var label *annotationMark
		if len(d.annotations) != 0 && p == nil {
			segment := wrapSegment{wrapSource: wrapSource{t: t, line: line, valid: true}, from: left, to: end, end: end, size: size}
			label = a.drawAnnotations(d.annotations, segment, x0, right, x0-scrollX, y, rtl)
		}
		if !replacement.empty() {
			a.drawReplacement(t.selectedCells(replacement, left, end, size), rtl, x0-scrollX, y, num)
		}
		cs := d.visibleCursors(from, from+len(b))
		for _, c := range cs {
			if c.empty() || c.hi() <= left || c.lo() > end {
				continue
			}
			above, span, below := selection.spans(t, h, c, line, left, end, size)
			rtl.spans(span, func(part selectionSpan) {
				a.drawSelection(x0-scrollX, y, above, part, below)
			})
		}
		if showGuides {
			depth := guides.levels(t, left, from, size, b)
			a.drawGuides(x0-scrollX, y, size, depth)
		}
		x := x0 + (t.prefix(from).cells(size)-startCol)*a.cw - scrollX
		if !brackets.empty() {
			a.drawBrackets(brackets, from, b, x, y, size)
		}
		if len(q) > 0 {
			j, limit := 0, len(b)
			if find && a.finder.selection {
				j = max(0, d.main().lo()-from)
				limit = min(limit, d.main().hi()-from)
			}
			measured, first := 0, 0
			for j < limit {
				k, after := m.next(b, j)
				if k < 0 || after > limit {
					break
				}
				if m.options.Regexp && (from > left || from+len(b) < end) && !m.matches(t, cursor{from + k, from + after}) {
					j = after
					continue
				}
				if m.word && (k == 0 && from > left || after == len(b) && from+after < end) && !m.matches(t, cursor{from + k, from + after}) {
					j = after
					continue
				}
				first += measure(b[measured:k]).cells(size)
				width := measure(b[k:after]).cells(size)
				hit := cursor{from + k, from + after}
				preview.match(a, hit, rtl, selectionSpan{first, first + width}, x, y, hit == selected, hit == target, true)
				first += width
				measured, j = after, after
			}
		}
		if active && !a.linkedSymbol.empty() {
			a.underlineSymbol(x0-scrollX, baseline, t.selectedCells(a.linkedSymbol, left, end, size), rtl)
		}
		glyphs := len(a.list)
		next := a.drawCodeRow(line, b, x, x0, baseline, size, state, from-left, colors[line], rtl)
		a.colorMatches(glyphs)
		if ending && from+len(b) == end {
			a.drawEndings(d, line, x0-scrollX+(t.prefix(end).cells(size)-startCol)*a.cw, y)
		}
		if issues != nil {
			a.drawDiagnostics(issues, line, x0-scrollX, right, y, t.prefix(end).cells(size)-startCol)
		}
		if d.syntax != nil {
			if context {
				state = next
			} else if markup != nil {
				state = markup.next
			}
			d.syntax.remember(line+1, state)
		}
		if active && a.focus == "code" && a.caretFocused() {
			for _, c := range cs {
				if c.Head >= left && c.Head <= end {
					preview.caret(a, d, x0+rtl.edge(t.prefix(c.Head).cells(size)-startCol)*a.cw-scrollX, y, c == d.main())
				}
			}
		}
		if label != nil && issues == nil && !ending && len(preview.spans) == 0 && !(a.prefs.LineBlame && active && line == act) {
			a.annotationLabel(label, x0, right, x0-scrollX+(t.prefix(end).cells(size)-startCol)*a.cw, y)
		}
		if s.hint != nil {
			s.hint.strike(a, wrapSegment{wrapSource: wrapSource{t: t, line: line}, from: left, to: end, end: end, size: size}, x0-scrollX, y)
		}
		extra := preview.draw(a, rowStart, y, baseline, size)
		a.shiftX = scrollShift{}
		a.clip = pane
		if d.folds != nil && p == nil && issues == nil && label == nil && !ending && len(preview.spans) == 0 {
			if r, ok := d.folds.at(line); ok {
				a.foldLabel(r, x0-scrollX+(t.prefix(end).cells(size)-startCol)*a.cw, y, x0, right)
			}
		}
		if a.passive == nil && !a.zen && !d.readOnly && (a.prefs.FileBlame || a.prefs.LineBlame && active && line == act) {
			inline := a.prefs.LineBlame && active && line == act && issues == nil
			endX := 0
			if inline {
				endX = x0 - scrollX + (t.prefix(end).cells(size)-startCol)*a.cw + extra
			}
			a.drawBlame(d, line, y, edge, endX, right, inline)
		}
	}
	if p == nil {
		s.hint.draw(a, s, pane, x0, horizontal)
		a.drawMarkers(s)
		a.drawFolds(s, d)
	}
	a.shiftY = scrollShift{}
	if horizontal.physical > 0 {
		fade := min(1, float64(horizontal.physical)/float64(a.px(24)))
		a.editorShadow(textPane, 1, fade)
	}
	a.full()
}

// Cast a shadow from the text clip to the right or from the minimap to
// the left. Work in physical pixels for a smooth falloff at fractional DPI.
func (p *painter) editorShadow(edge box, dx int, fade float64) {
	b := p.rect(edge)
	if dx < 0 {
		b.x--
	}
	w, strength := p.px(12), 108
	if p.bg > 0x808080 {
		strength = 40
	}
	strength = int(float64(strength)*fade + 0.5)
	for i := w; i > 0; i-- {
		alpha := uint8((strength*i*i + w*w/2) / (w * w))
		p.emit(b.x, b.y, 1, b.h, -1, 0, ink(0).opacity(alpha))
		b.x += dx
	}
}

func (a *app) finishEditor(s scrollList) {
	a.shiftY = scrollShift{}
	a.full()
	if a.zen {
		return
	}
	if s.minimap {
		a.drawMinimap(s)
	} else {
		active := a.editorRegion(a.mx, a.my) == editorScrollbar || a.passive == nil && a.drag == "scroll"
		a.drawScrollbar(s, a.editorEdge(), active)
		if p := a.revision; p != nil && p.split && a.prefs.Minimap {
			a.drawSplitMarks(s, p)
		}
	}
}

func (a *app) editorThumbColor(active bool) ink {
	if active {
		return a.muted
	}
	return a.border
}

// Allow some syntax context to the left of the viewport. Four bytes per
// cell cover ordinary UTF-8 but joined emoji can exceed that budget.
func (t *tree) visibleText(line, start, end, leftCol, cols, size int) (int, []byte) {
	if leftCol > 24 {
		start = t.offset(line, leftCol-24, size)
	}
	to := min(end, start+4*(cols+32))
	b := t.read(start, to)
	if to < end && !asciiOnly(b) {
		if stop := t.offset(line, leftCol+cols+8, size); stop > to {
			b = t.read(start, stop)
		}
	}
	return start, b
}

func (a *app) lineNumber(line, baseline int, color ink, indexing bool) {
	a.lineNumberAt(a.codeX(), line, baseline, color, indexing)
}
func (a *app) lineNumberAt(x0, line, baseline int, color ink, indexing bool) {
	var digits [24]byte
	str := string(strconv.AppendInt(digits[:0], int64(line+1), 10))
	if indexing {
		str = "…"
	}
	x := x0 - 18 - len(str)*a.cw
	if a.revision == nil {
		x -= 4
	}
	shift := a.shiftX
	a.shiftX = a.codeShift(x0, scrollShift{})
	for _, c := range str {
		a.char(&a.code, c, x, baseline, color)
		x += a.cw
	}
	a.shiftX = shift
}

func (a *app) codeText(b []byte, x, x0, baseline, size int, state syntax, lineStart bool) syntax {
	return a.styledCodeText(b, x, x0, baseline, size, state, lineStart, 0, nil, hebrewLayout(b, size))
}

func (a *app) styledCodeText(b []byte, x, x0, baseline, size int, state syntax, lineStart bool, offset int, colors *semanticLine, rtl hebrewRuns) syntax {
	// Shape across token boundaries (for example '-' and '>') without
	// skipping any lexer transitions. Only drawing consumes the extra bytes.
	i := 0
	span := 0
	end := offset + len(b)
	origin, right := x, a.clip.x+a.clip.w
	// A phrase can start offscreen. Draw through its logical end when
	// the last letters are visible at the left of the phrase.
	for _, run := range rtl {
		if origin+run.left*a.cw < right {
			right = max(right, origin+run.right*a.cw)
		}
	}
	paints := a.palette.syntaxColors()
	for len(b) > 0 && (x < right || state.kind != plainCode || state.fence != 0) {
		n, role := state.next(&syntaxRoles, b, lineStart)
		if colors != nil && state.kind != plainCode {
			at := end - len(b)
			for span < len(colors.spans) && colors.spans[span].Start < at {
				span++
			}
			if span < len(colors.spans) {
				s := colors.spans[span]
				// Only replace complete identifiers. The lexer still owns
				// comments, quoted text, keywords and multiline transitions.
				if s.Start == at && s.End == at+n && ident(b[0]) && (role == syntaxRoles.fg || role == syntaxRoles.teal || role == syntaxRoles.function) {
					if !s.Function {
						role = syntaxRoles.teal
					} else if role != syntaxRoles.function && state.semanticCall(b[n:], role == syntaxRoles.teal) {
						role = syntaxRoles.function
					}
				}
			}
		}
		color := paints[role]
		lineStart = false
		for i < n && x < right {
			rest := b[i:]
			l, cells, emoji := displayUnit(rest)
			if emoji {
				if x+2*a.cw > x0 && !a.drawEmoji(string(rest[:l]), x, a.drawY(baseline), a.px(2*a.cw), a.fontPx, color) {
					r, _ := utf8.DecodeRune(rest)
					a.char(&a.code, r, x, baseline, color)
				}
				i += l
				x += 2 * a.cw
				continue
			}
			if a.prefs.FontLigatures && !ident(rest[0]) {
				if l := operatorLen(rest); l > 0 && x+l*a.cw > x0 && a.drawShaped(rest[:l], shapeOperator, l, x, baseline, color) {
					x += l * a.cw
					i += l
					continue
				}
			}
			r, runeLen := utf8.DecodeRune(rest)
			i += l
			if r == '\t' {
				x += size * a.cw
				continue
			}
			glyphX := x
			if len(rtl) > 0 {
				col := (x - origin) / a.cw
				for len(rtl) > 0 && rtl[0].right <= col {
					rtl = rtl[1:]
				}
				glyphX = origin + rtl.cell(col)*a.cw
			}
			if (r > 32 || r == 32 && l > 1) && glyphX >= x0-cells*a.cw {
				if l == runeLen && cells == 1 || !a.drawShaped(rest[:l], shapeCluster, cells, glyphX, baseline, color) {
					a.char(&a.code, r, glyphX, baseline, color)
				}
			}
			x += cells * a.cw
		}
		i = max(0, i-n)
		b = b[n:]
	}
	return state
}

// matchInk recolors the text over a match once its row is drawn. Syntax
// colors, muted comments above all, cannot stay legible on a strong fill.
type matchInk struct {
	left, right int // physical pixels
	color       ink
}

// The outlined preview is where Find will land. Only the solid selection
// can be replaced immediately. Other hits keep their underline.
func (a *app) drawMatch(x, y, w int, selected, target bool) {
	if w <= 0 {
		return
	}
	text := a.fg
	switch {
	case selected:
		a.fill(x, y, w, a.lh, a.blue)
		text = a.bg
	case target:
		a.fill(x-2, y, w+4, a.lh, a.blue)
		a.fill(x, y+2, w, a.lh-4, a.previewFill())
	default:
		a.fill(x, y, w, a.lh, a.match)
		a.fill(x, y+a.lh-2, w, 2, a.gold)
	}
	a.matchInks = append(a.matchInks, matchInk{a.drawX(x), a.drawX(x + w), text})
}

// Work on the frame's glyphs, not the row cache, which keeps its syntax
// colors for when Find closes. Ligatures take the color under their center.
func (a *app) colorMatches(from int) {
	if len(a.matchInks) == 0 {
		return
	}
	// Filling the atlas can flush the frame partway through a row.
	for i := min(from, len(a.list)); i < len(a.list); i++ {
		q := &a.list[i]
		mid := int(q.x) + int(q.w)/2
		// The last fill is on top. A Find hit can cover a changed word.
		for j := len(a.matchInks) - 1; j >= 0; j-- {
			m := a.matchInks[j]
			if mid >= m.left && mid < m.right {
				q.color = m.color
				break
			}
		}
	}
	a.matchInks = a.matchInks[:0]
}
