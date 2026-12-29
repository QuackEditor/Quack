package main

// Overview and compact patch lines have no document selection. Use the same
// solid current match and underlined other matches as the editor.
func (a *app) patchFind() *diffFind {
	f := &a.finder.diff
	if f.total == 0 || f.diffSource != a.diffSource() {
		return nil
	}
	if a.findOpen() {
		if f.m.query == a.field.text {
			return f
		}
	} else if f.repeat {
		return f
	}
	return nil
}

func (f *diffFind) patchMatches(at overviewSpot, right bool, text []byte, from, to int, visit func(cursor, bool)) {
	current := f.current > 0 && f.hit.overviewSpot == at && f.hit.right == right
	if f.repeat {
		if current {
			visit(f.hit.span, true)
		}
		return
	}
	// Include enough of the neighboring rows for word boundaries and
	// matches that straddle a wrap, even in minified files.
	reach := min(f.m.span(), 4096) + 4
	start := max(0, from-reach)
	buf := text[start:min(len(text), to+reach)]
	for pos := 0; pos < len(buf); {
		i, j := f.m.next(buf, pos)
		if i < 0 || start+i >= to {
			break
		}
		c := cursor{start + i, start + j}
		if c.hi() > from {
			visit(c, current && c == f.hit.span)
		}
		pos = j
	}
}

// Search before wrapping so a word split between rows is still one match.
func (a *app) patchText(at overviewSpot, right bool, text []byte, from, to, x, left, y, size int, kind syntaxKind) {
	b := text[from:to]
	f := a.patchFind()
	if f == nil {
		a.codeText(b, x, left, y+a.codeBaseline(a.Font), size, syntax{kind: kind}, true)
		return
	}
	// Overviews have no horizontal scrollbar when wrapping is disabled.
	if f.page != nil && f.current > 0 && f.hit.overviewSpot == at && from == 0 && to == len(text) {
		end := measure(text[:f.hit.span.hi()]).cells(size) * a.cw
		x -= max(0, end-a.clip.w)
	}
	rtl := hebrewLayout(b, size)
	var preview inlinePreview
	measured, col := from, 0
	f.patchMatches(at, right, text, from, to, func(c cursor, selected bool) {
		i, j := max(from, c.lo()), min(to, c.hi())
		if j <= i {
			return
		}
		start := col + measure(text[measured:i]).cells(size)
		end := start + measure(text[i:j]).cells(size)
		measured, col = j, end
		preview.match(a, c, rtl, selectionSpan{start, end}, x, y, selected, false, true)
	})
	glyphs := len(a.list)
	a.styledCodeText(b, x, left, y+a.codeBaseline(a.Font), size, syntax{kind: kind}, from == 0, 0, nil, rtl)
	a.colorMatches(glyphs)
}

func (a *app) patchLabel(at overviewSpot, face *face, text string, x, mid, baseline, width int, color ink) {
	f := a.patchFind()
	if f == nil {
		a.label(face, x, baseline, a.fitName(face, text, width), color)
		return
	}
	clip := a.clip
	a.clip.x, a.clip.w = x, width
	// Keep the hit visible even if the usual middle ellipsis would hide it.
	if f.current > 0 && f.hit.overviewSpot == at {
		x -= max(0, a.width(face, text[:f.hit.span.hi()])-width)
	}
	f.patchMatches(at, false, []byte(text), 0, len(text), func(c cursor, selected bool) {
		before := a.width(face, text[:c.lo()])
		after := a.width(face, text[:c.hi()])
		a.drawMatch(x+before, mid-a.lh/2, after-before, selected, false)
	})
	glyphs := len(a.list)
	a.label(face, x, baseline, text, color)
	a.colorMatches(glyphs)
	a.clip = clip
}
