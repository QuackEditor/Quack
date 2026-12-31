package main

import (
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// A newer keystroke replaces the pending request. Never cancel an in-flight
// RPC for typing: it shares the helper process with diagnostics and hover.
type assistance struct {
	origin          extensionOrigin
	method          string
	manual          bool
	due             time.Time
	items           []lspbridge.CompletionItem
	signature       *lspbridge.SignatureHelp
	selected, first int
	anchor, panel   box
}

func (a *app) assistTyping(d *document) {
	previous := a.assist
	a.assist = nil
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
		a.assist = nil
		a.paint = true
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
	a.assist = nil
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
	a.assist = nil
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
		a.assist = nil
		a.paint = true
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
		h.selected = (h.selected + step + len(h.items)) % len(h.items)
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

func (a *app) assistanceMouse(e event) bool {
	h := a.assist
	if !a.currentAssist(h) {
		return false
	}
	if h.panel.has(e.x, e.y) && len(h.items) > 0 {
		if e.kind == evMouse || e.kind == evDown {
			if a.win != nil {
				a.win.pointer(cursorArrow)
			}
			h.selected = min(len(h.items)-1, h.first+max(0, e.y-h.panel.y-5)/a.assistRow())
			if e.kind == evDown && e.button == 1 {
				a.acceptAssistance(h)
			}
			a.paint = true
			return true
		}
		if e.kind == evWheel {
			if e.dy > 0 {
				h.selected = max(0, h.selected-1)
			} else {
				h.selected = min(len(h.items)-1, h.selected+1)
			}
			a.paint = true
			return true
		}
	}
	if e.kind == evDown || e.kind == evWheel {
		a.assist = nil
		a.paint = true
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
	row := a.assistRow()
	top, bottom := a.editorTop(), a.editorFloor()
	above, below := h.anchor.y-top, bottom-h.anchor.y-h.anchor.h
	n := min(7, max(1, len(h.items)), (max(above, below)-10)/row)
	if n < 1 {
		return
	}
	left, right := a.editorLeft(), a.editorEdge()
	width := min(480, right-left-12)
	if sig := h.signature; sig != nil {
		width = min(width, a.width(&a.ui, sig.Label+completionCounter(sig.Index, sig.Count))+24)
	}
	if width < 64 {
		return
	}
	b := box{max(left+6, min(h.anchor.x-10, right-width-6)), h.anchor.y + h.anchor.h, width, n*row + 10}
	if below < b.h || h.signature != nil && above >= b.h {
		b.y = h.anchor.y - b.h
	}
	h.panel = b
	a.panel(b, 9)
	if s := h.signature; s != nil {
		label := s.Label + completionCounter(s.Index, s.Count)
		y := b.y + 5 + row/2 + 5
		x := b.x + 11
		if a.width(&a.ui, label) <= b.w-22 {
			if before, after, ok := strings.Cut(label, s.Parameter); ok && s.Parameter != "" {
				baseline := a.drawY(y)
				pen := a.labelFrom(&a.ui, x, 0, baseline, before, a.fg)
				pen = a.labelFrom(&a.ui, x, pen, baseline, s.Parameter, a.blue)
				a.labelFrom(&a.ui, x, pen, baseline, after, a.fg)
				return
			}
		} else if s.Parameter != "" {
			arg := a.fitName(&a.ui, s.Parameter, (b.w-32)/3)
			x = a.text(x, y, arg, a.blue) + 14
		}
		a.text(x, y, a.fitName(&a.ui, label, b.x+b.w-x-10), a.fg)
		return
	}
	h.first = max(0, min(h.first, h.selected, len(h.items)-n), h.selected-n+1)
	for i, v := range h.items[h.first : h.first+n] {
		y := b.y + 5 + i*row
		if i+h.first == h.selected {
			a.fill(b.x+5, y, b.w-10, row, a.bg.mix(a.blue, 60))
		}
		label := a.fitName(&a.ui, v.Label, b.w-26)
		x := a.text(b.x+12, y+row/2+5, label, a.fg) + 14
		if room := b.x + b.w - x - 12; room > 25 {
			detail := strings.ReplaceAll(v.Detail, "\n", " ")
			a.note(x, y+row/2+4, a.fitLabel(&a.small, detail, room, ellipsisEnd), a.dim)
		}
	}
}
