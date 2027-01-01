package main

// Bind a complete set of text editor handlers when the view changes. SDL,
// keyboard profiles and command routing remain outside the strategies.
// Static method expressions never retain a tab or capture a stale tree.
type editorHandlers struct {
	typeText      func(*app, *document, string)
	navigate      func(a *app, e event)
	reveal        func(a *app)
	editorList    func(a *app) scrollList
	editorColumns func(a *app) scrollList
	at            func(a *app, x, y int) int
	textLineAt    func(a *app, x, y int) (line, top int, ok bool)
	selectionAt   func(a *app, x, y int) cursor
	dragSpan      func(a *app, s scrollList, x, y int) cursor
	drawCodePane  func(a *app, s scrollList, d *document, edge, right, covered int)
	viewRow       func(a *app, line int) int
	sourceLine    func(a *app, row int) int
	symbolAt      func(a *app, x, y int) (cursor, box, bool)
}

var plainEditor editorHandlers

func init() {
	plainEditor = editorHandlers{typeText: (*app).plainTypeText,
		navigate:      (*app).plainNavigate,
		reveal:        (*app).plainReveal,
		editorList:    (*app).plainEditorList,
		editorColumns: (*app).plainEditorColumns,
		at:            (*app).plainAt,
		textLineAt:    (*app).plainTextLineAt,
		selectionAt:   (*app).plainSelectionAt,
		dragSpan:      (*app).plainDragSpan,
		drawCodePane:  (*app).plainDrawCodePane,
		viewRow:       (*app).plainViewRow,
		sourceLine:    (*app).plainSourceLine,
		symbolAt:      (*app).plainSymbolAt,
	}
}

func (a *app) editor() *editorHandlers {
	if a.handlers != nil {
		return a.handlers
	}
	return &plainEditor
}
func (a *app) plainTypeText(d *document, s string) {
	version := d.version
	d.typeText(s, true)
	if d.version != version {
		a.editDone()
		a.requestCompletions(d, false)
	} else {
		a.reveal()
	}
}
func (a *app) navigate(e event) { a.editor().navigate(a, e) }
func (a *app) reveal() {
	if d := a.doc(); d != nil && d.folds != nil {
		a.exposeFold(d, d.root.prefix(d.main().Head).lines)
	}
	a.editor().reveal(a)
}
func (a *app) editorList() scrollList {
	s := a.editor().editorList(a)
	if v := a.providerChoices(); v != nil {
		a.layoutHint(&s, v.preview)
	}
	return s
}
func (a *app) editorColumns() scrollList { return a.editor().editorColumns(a) }
func (a *app) at(x, y int) int {
	if a.extensions.hint != nil {
		if at, ok := a.hintHit(x, y); ok {
			return at
		}
	}
	return a.editor().at(a, x, y)
}
func (a *app) textLineAt(x, y int) (line, top int, ok bool) { return a.editor().textLineAt(a, x, y) }
func (a *app) selectionAt(x, y int) cursor                  { return a.editor().selectionAt(a, x, y) }
func (a *app) dragSpan(s scrollList, x, y int) cursor       { return a.editor().dragSpan(a, s, x, y) }
func (a *app) drawCodePane(s scrollList, d *document, edge, right int) {
	pins := a.pinned(s, d, s.origin())
	// Skip fully covered lines in both renderers, including their syntax and diagnostics.
	a.editor().drawCodePane(a, s, d, edge, right, pins.height(s.stride))
	a.drawScopes(s, d, edge, right, pins)
}
func (a *app) viewRow(line int) int                  { return a.editor().viewRow(a, line) }
func (a *app) sourceLine(row int) int                { return a.editor().sourceLine(a, row) }
func (a *app) symbolAt(x, y int) (cursor, box, bool) { return a.editor().symbolAt(a, x, y) }
