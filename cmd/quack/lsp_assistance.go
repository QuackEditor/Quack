package main

import (
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// A newer keystroke replaces the pending request. Never cancel an in-flight
// RPC for typing: it shares the helper process with diagnostics and hover.
type assistance struct {
	origin                   extensionOrigin
	method                   string
	manual                   bool
	due                      time.Time
	items                    []lspbridge.CompletionItem
	signature                *lspbridge.SignatureHelp
	selected                 int
	row                      position
	mouseSelect, trackScroll bool
	anchor, panel            box
}

func (a *app) dismissAssistance() {
	h := a.assist
	if h == nil {
		return
	}
	if a.wheel.pos == &h.row {
		a.wheel = wheelMotion{}
	}
	if a.cadence.pos == &h.row {
		a.stopWheel()
	}
	if a.arrow.pos == &h.row {
		a.arrow = arrowMotion{}
	}
	if a.drag == "completionScroll" {
		a.drag = ""
	}
	a.assist = nil
	a.paint = true
}

func (a *app) assistTyping(d *document) {
	previous := a.assist
	a.dismissAssistance()
	if !a.prefs.EnableLSP || !a.prefs.InlineHints || !canComplete(d) || a.focus != "code" || a.prefs.KeyboardMode == vimMode && a.keys.vim.mode != insert {
		return
	}
	at := d.main().Head
	if at == 0 {
		return
	}
	last := string(d.root.read(at-1, at))
	switch {
	case last == "(" || last == ",":
		a.requestAssistance(lspbridge.Signature, false)
	case last == ")" || last == ";":
		return
	case a.extensions.hint == nil && (last == "." || last == ":" || len(d.root.completionPrefix(at)) >= 2):
		a.requestAssistance(lspbridge.Completion, false)
	case previous != nil && previous.method == lspbridge.Signature && previous.origin.doc == d:
		// Keep help through the space after a comma and short arguments.
		if a.requestAssistance(lspbridge.Signature, false) && last != " " {
			a.assist.signature = previous.signature
		}
	}
}

func (a *app) requestAssistance(method string, manual bool) bool {
	d := a.doc()
	if d == nil || len(d.carets) != 1 || !d.main().empty() || d.snippet != nil || d.src != nil && d.src.ready != nil {
		return false
	}
	if !a.undisturbed() || a.popupOpen() || a.focus != "code" || a.gitPreviewOpen() || !a.lspAvailable() {
		return false
	}
	due := time.Now()
	if !manual {
		due = due.Add(150 * time.Millisecond)
	}
	a.dismissAssistance()
	a.assist = &assistance{origin: a.extensionOrigin(), method: method, manual: manual, due: due}
	a.paint = true
	return true
}

func (a *app) currentAssist(h *assistance) bool {
	return h != nil && a.assist == h && h.origin == a.extensionOrigin() && a.undisturbed() && !a.popupOpen() && a.lspAvailable()
}

func (a *app) pollAssistance(now time.Time) {
	if a.assistWork != nil {
		select {
		case finish := <-a.assistWork:
			a.assistWork = nil
			finish()
		default:
		}
	}
	h := a.assist
	if h == nil {
		return
	}
	if !a.currentAssist(h) {
		a.dismissAssistance()
		return
	}
	if a.assistWork != nil || h.due.IsZero() || now.Before(h.due) {
		return
	}
	h.due = time.Time{}
	s, err := a.lspSnapshot(h.method, h.origin.caret.Head, "")
	if err != nil {
		a.finishAssistance(h, lspbridge.Reply{Error: err.Error()})
		return
	}
	if h.method == lspbridge.Completion {
		s.query.Query = h.origin.doc.root.completionPrefix(h.origin.caret.Head)
	}
	c := a.languageClient()
	done := make(chan func(), 1)
	a.assistWork = done
	go func() {
		r, err := s.run(c.ctx, c)
		if err != nil {
			r.Error = err.Error()
		}
		done <- func() {
			if a.lsp == c && a.currentAssist(h) {
				a.finishAssistance(h, r)
			}
		}
		postWake()
	}()
}

func (a *app) finishAssistance(h *assistance, r lspbridge.Reply) {
	a.paint = true
	if len(r.Completions) > 0 || r.Signature != nil {
		a.dismissHover()
		h.items, h.signature = r.Completions, r.Signature
		if len(h.items) > 0 {
			a.completion = nil
		}
		return
	}
	a.dismissAssistance()
	if !h.manual {
		return
	}
	if h.method == lspbridge.Completion {
		a.completeLocalWord()
	} else if r.Error != "" {
		a.message("LSP · " + r.Error)
	} else {
		a.message("No signature at the cursor")
	}
}

func completionChanges(d *document, v lspbridge.CompletionItem) ([]change, bool) {
	at := d.main().Head
	var op change
	if v.TextEdit != nil {
		edits, err := lspChanges(d, []lspbridge.TextEdit{*v.TextEdit})
		if err != nil {
			return nil, false
		}
		op = edits[0]
		if op.a > at || op.b < at || v.TextEdit.Range.Start.Line != v.TextEdit.Range.End.Line {
			return nil, false
		}
	} else {
		op = change{at - len(d.root.completionPrefix(at)), at, v.InsertText}
	}
	if op.text == "" || strings.ContainsRune(op.text, 0) {
		return nil, false
	}
	ops, err := lspChanges(d, v.AdditionalTextEdits)
	ops = append(ops, op)
	return ops, err == nil && disjointChanges(ops)
}

func (a *app) acceptAssistance(h *assistance) {
	if !a.currentAssist(h) || len(h.items) == 0 {
		return
	}
	a.dismissAssistance()
	d := a.doc()
	ops, ok := completionChanges(d, h.items[h.selected])
	if !ok {
		a.message("Invalid completion edits")
		return
	}
	a.cancelHints()
	d.applyInPlace(ops)
	a.editDone()
}

func (a *app) assistanceKey(e event) bool {
	h := a.assist
	if !a.currentAssist(h) {
		return false
	}
	if e.key == "Escape" {
		a.dismissAssistance()
		return true
	}
	if len(h.items) == 0 || h.panel.w == 0 || e.ctrl || e.alt || e.command || e.shift {
		return false
	}
	switch e.key {
	case "Down", "Up":
		step := 1
		if e.key == "Up" {
			step = -1
		}
		h.mouseSelect, h.trackScroll = false, false
		a.stopWheel()
		a.arrow = arrowMotion{}
		h.selected = (h.selected + step + len(h.items)) % len(h.items)
		a.revealRow(a.completionList(h), h.selected, 0)
		a.paint = true
	case "Tab", "Return", "Keypad Enter":
		if e.key != "Tab" && !h.manual && h.selected == 0 {
			return false
		}
		a.acceptAssistance(h)
	default:
		return false
	}
	return true
}

func (a *app) completionList(h *assistance) scrollList {
	return scrollList{pos: &h.row, stride: a.assistRow(), height: max(0, h.panel.h-10), header: h.panel.y + 5, count: len(h.items), motion: &a.wheel}
}

func (h *assistance) track(s scrollList) box {
	if s.limit() == 0 {
		return box{}
	}
	return box{h.panel.x + h.panel.w - scrollW - 2, s.top(), scrollW, s.height}
}

func (a *app) assistanceMouse(e event) bool {
	h := a.assist
	if !a.currentAssist(h) {
		return false
	}
	if h.panel.has(e.x, e.y) && len(h.items) > 0 {
		s := a.completionList(h)
		track := h.track(s)
		a.mx, a.my = e.x, e.y
		if a.win != nil {
			a.win.pointer(cursorArrow)
		}
		a.paint = true
		h.mouseSelect = e.y >= s.top() && e.y < s.top()+s.height && (track.w == 0 || e.x < track.x)
		switch e.kind {
		case evWheel:
			if s.limit() > 0 {
				h.trackScroll = true
				a.scroll(e)
			}
		case evDown:
			if e.button == 1 {
				if track.has(e.x, e.y) {
					h.trackScroll = true
					a.stopScroll()
					a.dragButton = e.button
					a.startDrag(s, e.y, "completionScroll")
				} else if h.mouseSelect && e.y >= s.origin() && s.index(e.y) < s.count {
					h.selected = s.index(e.y)
					a.acceptAssistance(h)
				}
			}
		case evMouse:
			if h.mouseSelect {
				h.selected = min(s.count-1, s.index(e.y))
			}
		}
		return true
	}
	if e.kind == evMouse && (h.mouseSelect || h.panel.has(a.mx, a.my)) {
		h.mouseSelect = false
		a.paint = true
	}
	if e.kind == evDown || e.kind == evWheel {
		a.dismissAssistance()
	}
	return false
}

func (a *app) assistRow() int { return max(26, a.lh+4) }

func (a *app) drawAssistance() {
	h := a.assist
	if h == nil || h.anchor.h == 0 || len(h.items) == 0 && h.signature == nil || !a.currentAssist(h) {
		return
	}
	a.full()
	if h.signature != nil {
		a.drawSignature(h)
		return
	}
	row := a.assistRow()
	top, bottom := a.editorTop(), a.editorFloor()
	above, below := h.anchor.y-top, bottom-h.anchor.y-h.anchor.h
	n := min(7, len(h.items), (max(above, below)-10)/row)
	if n < 1 {
		return
	}
	left, right := a.editorLeft(), a.editorEdge()
	width := min(max(480, 60*a.cw), right-left-12)
	if width < 64 {
		return
	}
	b := box{max(left+6, min(h.anchor.x-10, right-width-6)), h.anchor.y + h.anchor.h, width, n*row + 10}
	if below < b.h {
		b.y = h.anchor.y - b.h
	}
	h.panel = b
	a.panel(b, 9)
	s := a.completionList(h)
	s.bound()
	track := h.track(s)
	if track.w > 0 {
		a.drawScrollbar(s, track.x+track.w, a.drag == "completionScroll" || track.has(a.mx, a.my))
	}
	a.clip = box{b.x + 5, s.top(), b.w - 10 - track.w, s.height}
	defer a.full()
	parent := a.shiftY
	a.shiftY = s.shift(a.scale)
	defer func() { a.shiftY = parent }()
	if h.mouseSelect {
		h.selected = min(s.count-1, s.index(a.my))
	} else if h.trackScroll {
		// Keep keyboard acceptance on a visible result when scrolling the track.
		h.selected = clamp(h.selected, s.index(s.top()), min(s.count-1, s.index(s.top()+s.height-1)))
	}
	d := h.origin.doc
	kind, _ := d.languageFor(a.activeName())
	state := a.codeSyntax(d, kind, 0)
	tab := d.indent.size()
	for i := s.index(s.top()); i < s.count; i++ {
		y := s.origin() + i*row
		if y >= s.top()+s.height {
			break
		}
		if i == h.selected {
			a.fill(a.clip.x, y, a.clip.w, row, a.bg.mix(a.blue, 60))
		}
		v := h.items[i]
		baseline := y + (row-a.lh)/2 + a.codeBaseline(a.Font)
		x := b.x + 12
		end := b.x + b.w - track.w - 12
		x = a.completionText(v.Label, x, end, baseline, tab, state, v.Kind) + 2*a.cw
		if x+3*a.cw <= end && v.Detail != "" {
			a.completionText(v.Detail, x, end, baseline, tab, state, 0)
		}
	}
}

// Clip by code cells so a long declaration cannot overlap the track.
func (a *app) completionText(value string, x, end, baseline, tab int, state syntax, kind int) int {
	data := []byte(value)
	cols := (end - x) / a.cw
	used := 0
	for i := 0; i < len(data); {
		if data[i] == '\n' || data[i] == '\r' {
			data[i] = ' '
		}
		n, w, _ := displayUnit(data[i:])
		if data[i] == '\t' {
			w = tab
		}
		if used+w > cols || used+w == cols && i+n < len(data) {
			data = append(data[:i], "…"...)
			used++
			break
		}
		used += w
		i += n
	}
	// A bare identifier lacks the call or declaration context the lexer
	// would have in the file. Use the server's CompletionItemKind there.
	if kind != 0 && jsIdent(data) == len(data) {
		switch kind {
		case 2, 3, 4: // method, function, constructor
			a.plainCodeText(data, x, x, baseline, tab, a.function)
			return x + used*a.cw
		case 7, 8, 13, 22, 25: // class, interface, enum, struct, type parameter
			a.plainCodeText(data, x, x, baseline, tab, a.teal)
			return x + used*a.cw
		}
	}
	a.codeText(data, x, x, baseline, tab, state, true)
	return x + used*a.cw
}

// Use the same cell grid, soft breaks and lexer as the document. Mark the
// argument behind the glyphs so its type and default value keep their colors.
func (a *app) drawSignature(h *assistance) {
	sig := h.signature
	left, right := a.editorLeft()+6, a.editorEdge()-6
	above, below := h.anchor.y-a.editorTop(), a.editorFloor()-h.anchor.y-h.anchor.h
	const padX, padY = 12, 7
	d := h.origin.doc
	rules := wrapRules{cols: min(90, (right-left-2*padX)/a.cw), tab: d.indent.size(), code: true}
	limit := min(8, (max(above, below)-2*padY)/a.lh)
	if rules.cols < 2 || limit < 1 {
		return
	}
	text := []byte(sig.Label + completionCounter(sig.Index, sig.Count))
	for i, c := range text {
		if c == '\r' || c == '\n' {
			text[i] = ' '
		}
	}
	start := sig.ParameterStart
	if start < 0 || start > len(sig.Label) || !strings.HasPrefix(sig.Label[start:], sig.Parameter) {
		start = strings.Index(sig.Label, sig.Parameter)
	}
	end := start + len(sig.Parameter)
	var rows []int
	width, active := 0, 0
	for at := 0; at < len(text); {
		next := at + rules.cut(text[at:], 0)
		if at <= start && start < next {
			active = len(rows)
		}
		width = max(width, displayCells(text[at:next], rules.tab))
		rows = append(rows, at)
		at = next
	}
	if len(rows) == 0 {
		return
	}
	n := min(limit, len(rows))
	first := min(max(0, active-n/2), len(rows)-n)
	rows = append(rows, len(text))
	w := min(width, rules.cols)*a.cw + 2*padX
	b := box{max(left, min(h.anchor.x-padX, right-w)), h.anchor.y + h.anchor.h, w, n*a.lh + 2*padY}
	if above >= b.h {
		b.y = h.anchor.y - b.h
	}
	h.panel = b
	a.panel(b, 9)
	a.clip = b
	defer a.full()
	kind, _ := d.languageFor(a.activeName())
	state := a.codeSyntax(d, kind, 0)
	state.advance(text[:rows[first]], true)
	x := b.x + padX
	for i := first; i < first+n; i++ {
		lo, hi := rows[i], rows[i+1]
		y := b.y + padY + (i-first)*a.lh
		if from, to := max(lo, start), min(hi, end); start >= 0 && from < to {
			at := x + displayCells(text[lo:from], rules.tab)*a.cw
			span := displayCells(text[from:to], rules.tab) * a.cw
			a.fill(at, y, span, a.lh, a.bg.mix(a.blue, 60))
			a.bottomLine(at, y+a.lh, span, a.blue)
		}
		state = a.codeText(text[lo:hi], x, x, y+a.codeBaseline(a.Font), rules.tab, state, i == 0)
	}
}
