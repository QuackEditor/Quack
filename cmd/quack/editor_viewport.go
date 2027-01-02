package main

func (a *app) visibleRows() int {
	return max(1, (a.editorFloor()-a.editorTop()-a.breadcrumbHeight(a.doc())-codePad)/a.lh)
}
func (a *app) gutter() int { return a.documentGutter(a.doc()) }
func (a *app) documentGutter(doc *document) int {
	if a.zen {
		return a.zenMargin()
	}
	// Stacked versions line up in one gutter.
	if p := a.revision; p != nil && p.old != nil && p.split && p.stacked && (doc == p.old || doc == p.draft) {
		return a.revisionGutter(p) + stackedSign + a.stackedNumbers(p)
	}
	return a.gutterWidth(doc)
}
func (a *app) gutterWidth(doc *document) int {
	if !a.prefs.LineNumbers {
		return 16 + a.blameWidth(doc)
	}
	return 26 + a.lineDigits(doc)*a.cw + a.blameWidth(doc)
}
func (a *app) lineDigits(doc *document) int {
	digits := 3
	if doc != nil {
		n := doc.root.lines()
		if h := a.changes.open; h != nil {
			n = max(n, h.old+h.removed)
		}
		for ; n >= 1000; n /= 10 {
			digits++
		}
	}
	return digits
}
func (a *app) codeX() int {
	edge := a.editorLeft()
	if p := a.revision; p != nil {
		edge, _ = a.revisionPane(p.right)
	}
	return edge + a.gutter()
}
func (a *app) codeRight() int {
	if p := a.revision; p != nil {
		_, right := a.revisionPane(p.right)
		return right
	}
	return a.editorRight()
}
func (a *app) editorRight() int {
	if a.zen {
		return a.w - a.zenMargin()
	}
	return a.editorEdge() - max(scrollW, a.mapWidth())
}
func (a *app) columns() int { return max(1, (a.codeRight()-a.codeX())/a.cw) }

func (a *app) revealJump(row int) {
	if d := a.doc(); d != nil && d.folds != nil {
		a.exposeFold(d, row)
	}
	s := a.editorList()
	visual := a.viewRow(row)
	if a.handlers == &wrappedEditor {
		if r, ok := a.wrapPosition(a.wrapGrid(), a.doc().main().Head); ok {
			visual = r
		}
	}
	a.scrollTo(s, float64((visual-s.pageRows()/3)*s.stride))
	a.reveal()
}

func (a *app) scrollViewport(row, col position) {
	s := a.editorList()
	if a.handlers == &wrappedEditor {
		row += position(a.visualRow(int(row)) - int(row))
	}
	a.scrollTo(s, float64(row)*float64(s.stride))
	if !a.doc().binary() {
		a.scrollTo(a.editorColumns(), float64(col)*float64(a.cw))
	}
}

func (a *app) plainReveal() {
	a.target = nil
	a.stopWheel()
	d := a.doc()
	if d == nil {
		return
	}
	d.cursorView = cursorIndex{}
	s := a.plainEditorList()
	if d.binary() {
		a.revealRow(s, d.hexOffset()/d.hexCols, 1)
	} else {
		x, y := d.root.xy(d.main().Head, d.indent.size())
		x = d.root.lineDirections(y, d.indent.size()).edge(x)
		a.revealCodeRow(s, a.plainViewRow(y))
		a.revealRow(a.plainEditorColumns(), x, 2)
	}
	a.paint = true
}
