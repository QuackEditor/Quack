package main

var wrappedEditor editorHandlers

func init() {
	wrappedEditor = editorHandlers{
		typeText:      (*app).wrappedTypeText,
		navigate:      (*app).wrappedNavigate,
		reveal:        (*app).wrappedReveal,
		editorList:    (*app).wrappedEditorList,
		editorColumns: (*app).wrappedEditorColumns,
		at:            (*app).wrappedAt,
		textLineAt:    (*app).wrappedTextLineAt,
		selectionAt:   (*app).wrappedSelectionAt,
		dragSpan:      (*app).wrappedDragSpan,
		drawCodePane:  (*app).wrappedDrawCodePane,
		viewRow:       (*app).wrappedViewRow,
		sourceLine:    (*app).wrappedSourceLine,
		symbolAt:      (*app).wrappedSymbolAt,
	}
}
func (a *app) wrapPath() string {
	if a.review != nil {
		return a.review.item.name
	}
	if p := a.revision; p != nil && p.rightPath != "" {
		return p.rightPath
	}
	if v := a.inspection(); v != nil && v.preview != nil && v.selected < len(v.paths) {
		return v.paths[v.selected]
	}
	if d := a.doc(); d != nil && !d.binary() {
		return a.activeName()
	}
	return ""
}

// Count a comparison that is still loading, so the wrap button doesn't
// switch off and on again on the way to the next file.
func (a *app) comparing() bool {
	if p := a.revision; p != nil {
		return p.split
	}
	loading := a.review != nil && a.review.loading != nil
	if v := a.inspection(); v != nil {
		loading = loading || v.preview != nil
	}
	return loading && !a.prefs.GitGutter
}

func (a *app) wrapEnabled(name string) bool {
	if name == "" || a.session == nil {
		return false
	}
	if on, ok := a.Wraps[name]; ok {
		return on
	}
	// Even on a large display the changed words can fall beyond both
	// pane edges. Wrap comparisons unless this file has an override.
	if a.comparing() && name == a.wrapPath() {
		return true
	}
	return a.prefs.WordWrap
}

func (a *app) bindEditor() {
	if a.session == nil {
		return
	}
	a.fitRevision()
	if !a.prefs.WordWrap && len(a.Wraps) == 0 && a.handlers == nil && a.revision == nil {
		return
	}
	if d := a.doc(); d != nil && !d.binary() && a.wrapEnabled(a.wrapPath()) {
		a.handlers = &wrappedEditor
	} else {
		a.handlers = nil
	}
}

func (a *app) changedWrap() {
	a.stopScroll()
	a.wrapWork = nil
	for _, t := range a.Tabs {
		if t.doc != nil && !a.wrapEnabled(t.Name) {
			t.doc.wrap = nil
		}
	}
	if p := a.revision; p != nil && !a.wrapEnabled(a.wrapPath()) {
		p.wrap = nil
	}
	if r := a.review; r != nil && !a.wrapEnabled(r.item.name) {
		r.wrap, r.sub = nil, 0
	}
	if v := a.inspection(); v != nil && v.overview != nil {
		v.overview.cols = 0 // lay out again
	}
	if c := a.syncUI.editor; c != nil && !a.wrapEnabled(c.wrapName()) {
		c.wrap = nil
	}
	a.bindEditor()
	a.paint = true
}
func (a *app) setWrap(name string, reset bool) {
	if name == "" {
		return
	}
	// Keep the reader's viewport when the caret was offscreen.
	follow := false
	if d := a.doc(); a.syncUI.editor == nil && d != nil && !d.binary() && name == a.wrapPath() {
		s := a.editorList()
		row := a.viewRow(d.root.prefix(d.main().Head).lines)
		ready := true
		if a.handlers == &wrappedEditor {
			row, ready = a.wrapPosition(a.wrapGrid(), d.main().Head)
		}
		follow = ready && row >= s.index(s.top()) && row <= s.index(s.top()+s.height-1)
	}
	if reset {
		delete(a.Wraps, name)
	} else {
		if a.Wraps == nil {
			a.Wraps = make(map[string]bool)
		}
		a.Wraps[name] = !a.wrapEnabled(name)
	}
	a.changedWrap()
	if follow {
		a.reveal()
	}
	if a.state != "" {
		a.checkpointSoon()
	}
}
