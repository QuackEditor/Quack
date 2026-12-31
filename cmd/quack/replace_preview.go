package main

import (
	"cmp"
	"slices"
	"sort"
)

// Preview only the matches that Replace can edit. Project results are
// sorted by file and offset, and may be limited to a single folder.
type inlinePreview struct {
	file    replacementPreview
	results []result
	spans   []previewSpan
}

func (a *app) inlinePreview(d *document, find bool) inlinePreview {
	if a.passive != nil || d != a.doc() || d.readOnly {
		return inlinePreview{}
	}
	if find {
		if a.dialog == "replace" {
			return inlinePreview{file: replacementPreview{previewText(a.replacement.text), true}}
		}
		return inlinePreview{}
	}
	if !a.replacingProject() || len(a.results) == 0 {
		return inlinePreview{}
	}
	name := a.activeName()
	if !a.searchFocused() {
		// Clicking a result focuses the code. Keep its preview until
		// the user moves the selection or starts editing.
		i := a.resultSelect
		if i < 0 || i >= len(a.results) || a.results[i].path != name || a.results[i].selection(a.search.text) != d.main() {
			return inlinePreview{}
		}
	}
	first := sort.Search(len(a.results), func(i int) bool { return comparePaths(a.results[i].path, name) >= 0 })
	last := sort.Search(len(a.results), func(i int) bool { return comparePaths(a.results[i].path, name) > 0 })
	if first >= last {
		return inlinePreview{}
	}
	return inlinePreview{results: a.results[first+1 : last]} // skip group header
}

type previewSpan struct {
	left, right   int
	text          string
	width         int
	current, hint bool
	edge, shift   int // physical insertion edge and cumulative displacement
}

func (p *inlinePreview) match(a *app, hit cursor, rtl hebrewRuns, cells selectionSpan, x, y int, selected, target, last bool) {
	if len(rtl) == 0 && (x+cells.left*a.cw >= a.clip.x+a.clip.w || x+cells.right*a.cw <= a.clip.x) {
		return
	}
	preview := p.file
	if preview.show && a.finder.regex {
		preview.text = previewText(a.findMatcher(a.field.text).expand(a.doc().root, hit, a.replacement.text))
	}
	if len(p.results) > 0 {
		i := sort.Search(len(p.results), func(i int) bool { return p.results[i].pos >= hit.lo() })
		if i < len(p.results) && p.results[i].selection(a.search.text) == hit {
			preview = a.resultReplacement(p.results[i])
			selected = hit == a.doc().main()
		}
	}
	// One logical match can cover multiple visual runs or soft rows.
	// Strike every part, then insert once at the last visible run.
	first := len(p.spans)
	rtl.spans(cells, func(part selectionSpan) {
		left, right := x+part.left*a.cw, x+part.right*a.cw
		if !preview.show {
			a.drawMatch(left, y, right-left, selected, target)
			return
		}
		p.spans = append(p.spans, previewSpan{left: left, right: right, current: selected || target})
		a.fill(left, y, right-left, a.lh, a.bg.mix(a.red, 43))
		a.matchInks = append(a.matchInks, matchInk{a.drawX(left), a.drawX(right), a.red})
	})
	if last && len(p.spans) > first {
		p.spans[len(p.spans)-1].text = preview.text
	}
}

// Make room for a hint just as for replacement text. Paint the caret
// last so it stays at the start of the hint, even before punctuation.
func (p *inlinePreview) caret(a *app, d *document, x, y int, primary bool) {
	if primary && a.passive == nil && a.assist != nil && a.assist.origin.doc == d && a.clip.has(x, y) {
		a.assist.anchor = box{x, y, 1, a.lh}
	}
	if primary && len(p.spans) == 0 {
		if hint, counter := a.inlineHint(d); hint != "" || counter != "" {
			p.spans = append(p.spans, previewSpan{left: x, right: x, text: hint + counter, hint: true})
			return
		}
	}
	a.drawCaret(x, y, a.lh, primary)
}

// Remember only the visible gaps for hit testing the frame on screen.
// A click inside an insertion belongs to the end of the source match.
type replacementGap struct {
	y, start, end, offset int
}

func (a *app) previewSourceX(x, y int) int {
	offset := 0
	for _, g := range a.replacementGaps {
		if g.y <= y && y < g.y+a.lh {
			if x < g.start {
				return x - g.offset
			}
			if x <= g.end {
				return g.start - g.offset
			}
			offset = g.offset + g.end - g.start
		}
	}
	return x - offset
}

// Translate the current frame's quads, leaving the lexer, glyph cache,
// wrap boundaries and document coordinates in their original space.
func (p *inlinePreview) draw(a *app, from, y, baseline, size int) int {
	if len(p.spans) == 0 {
		return 0
	}
	spans := p.spans
	p.spans = p.spans[:0]
	// Hebrew runs can put matches in reverse order.
	slices.SortFunc(spans, func(l, r previewSpan) int { return cmp.Compare(l.right, r.right) })
	width, offset := 0, 0
	for i, span := range spans {
		w := displayCells([]byte(span.text), size) * a.cw
		spans[i].width = w
		if span.current {
			// Give the current match priority near the right edge.
			offset = min(0, max(a.clip.x-span.left, a.clip.x+a.clip.w-span.right-w)-width)
		}
		width += w
	}
	if width > 0 && from <= len(a.list) {
		dx := offset
		for i, span := range spans {
			dx += span.width
			spans[i].edge = a.drawX(span.right)
			spans[i].shift = a.drawX(span.right+dx) - spans[i].edge
		}
		shift := func(x int) int {
			i := sort.Search(len(spans), func(i int) bool { return spans[i].edge > x })
			if i == 0 {
				return a.px(offset)
			}
			return spans[i-1].shift
		}
		row := a.list[from:]
		a.list = a.list[:from]
		for _, q := range row {
			x, w := int(q.x), int(q.w)
			if q.u == -1 {
				// Selections can span several insertions. Move their
				// two edges independently, but never stretch a glyph.
				left, right := shift(x), shift(x+w-1)
				x, w = x+left, w+right-left
			} else {
				x += shift(x + w/2)
			}
			a.emit(x, int(q.y), w, int(q.h), int(q.u), int(q.v), q.color)
		}
	}
	dx := offset
	for _, span := range spans {
		start, end := span.left+dx, span.right+dx
		if !span.hint {
			a.fill(start, y+a.lh/2, end-start, 1, a.red)
		}
		if span.width == 0 {
			if span.current {
				a.fill(start, y+a.lh-2, end-start, 2, a.blue)
			}
			continue
		}
		a.replacementGaps = append(a.replacementGaps, replacementGap{y, end, end + span.width, dx})
		if end < a.clip.x+a.clip.w && end+span.width > a.clip.x {
			color := a.muted
			if !span.hint {
				a.fill(end, y, span.width, a.lh, a.bg.mix(a.gitNew, 43))
				color = a.gitNew
			}
			at := len(a.list)
			a.codeText([]byte(span.text), end, a.clip.x, baseline, size, syntax{}, true)
			for i := at; i < len(a.list); i++ {
				a.list[i].color = color
			}
		}
		if span.hint {
			a.drawCaret(end, y, a.lh, true)
		}
		if span.current {
			a.fill(start, y+a.lh-2, end-start+span.width, 2, a.blue)
		}
		dx += span.width
	}
	return dx
}
