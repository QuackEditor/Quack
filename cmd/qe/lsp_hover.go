package main

import (
	"net/url"
	"strings"
	"time"

	"qe/internal/lspbridge"
)

const hoverDelay = 350 * time.Millisecond

// There is at most one hover in flight. Moving away drops its result
// without interrupting the shared server, even during cold startup.
type hoverState struct {
	doc             *document
	version, ticket uint64
	due, leave      time.Time
	anchor          box
	pending         chan hoverResult
	card            *hoverCard
	content         lspbridge.HoverContent
	refresh         bool
	issues          []*lspbridge.Diagnostic
}

type hoverResult struct {
	ticket  uint64
	content lspbridge.HoverContent
}

type hoverCard struct {
	text               string
	runs               []lspbridge.HoverRun
	diagnostics        []hoverDiagnostic
	panel              box
	lines              []hoverLine
	top, rows          int
	step, baseline     int
	selection          cursor
	dragging, copyDown bool
	copiedUntil        time.Time
	pressedLink, over  string
}

type hoverDiagnostic struct {
	end, severity int
}

func (h *hoverState) busy() bool {
	return h.doc != nil && (!h.due.IsZero() || !h.leave.IsZero() || h.pending != nil)
}

func (a *app) dismissHover() {
	if a.lsp == nil {
		return
	}
	h := &a.lsp.hover
	if h.doc == nil {
		return
	}
	if h.card != nil {
		a.paint = true
	}
	*h = hoverState{ticket: h.ticket + 1, pending: h.pending}
}

const maxSymbolBytes = 1024

func symbolPart(t *tree, i int) bool {
	return i >= 0 && i < t.len() && (t.kind(i) == 1 || t.at(i) == '$')
}

// For a menu click on selected punctuation or whitespace, look on either
// side of the insertion point, staying inside the selection.
func selectedSymbol(t *tree, selection cursor, at int) cursor {
	at = clamp(at, selection.lo(), selection.hi())
	lo, hi := max(selection.lo(), at-maxSymbolBytes), min(selection.hi(), at+maxSymbolBytes)
	for left, right := at, at; left > lo || right < hi; {
		if left > lo {
			left = t.prev(left)
			if symbolPart(t, left) {
				return symbolSpan(t, left, false)
			}
		}
		if right < hi {
			if symbolPart(t, right) {
				return symbolSpan(t, right, false)
			}
			right = t.next(right)
		}
	}
	return cursor{}
}

// Avoid walking an arbitrarily long generated identifier on the UI thread.
func symbolSpan(t *tree, at int, allowPrevious bool) cursor {
	if !symbolPart(t, at) && allowPrevious && at > 0 {
		at = t.prev(at)
	}
	if !symbolPart(t, at) {
		return cursor{}
	}
	lo, hi := at, at
	for lo > 0 && symbolPart(t, t.prev(lo)) {
		lo = t.prev(lo)
		if at-lo > maxSymbolBytes {
			return cursor{}
		}
	}
	for symbolPart(t, hi) {
		hi = t.next(hi)
		if hi-lo > maxSymbolBytes {
			return cursor{}
		}
	}
	return cursor{lo, hi}
}

// A click uses the nearest insertion point. Hover needs the character
// under the whole pixel cell, including the right side of the final letter.
func (a *app) symbolAt(x, y int) (cursor, box, bool) {
	line, top, ok := a.textLineAt(x, y)
	if !ok {
		return cursor{}, box{}, false
	}
	d := a.doc()
	left := a.codeX() - a.horizontal.pixels(&d.col, a.cw)
	if x < left {
		return cursor{}, box{}, false
	}
	col := (x - left) / a.cw
	at := d.root.offset(line, col, d.indent.size())
	span := symbolSpan(d.root, at, false)
	if span.empty() {
		return cursor{}, box{}, false
	}
	start, _ := d.root.xy(span.lo(), d.indent.size())
	end, _ := d.root.xy(span.hi(), d.indent.size())
	anchor := box{left + start*a.cw, top, (end - start) * a.cw, a.lh}
	return span, anchor, anchor.has(x, y)
}

func (a *app) canHover() bool {
	return a.focused && a.drag == "" && a.settings == nil && a.dialog == "" && !a.popupOpen() &&
		a.scanning == nil && !a.scrolling() && a.lspAvailable() && a.doc().root.len() <= lspbridge.MaxDocument
}

func (a *app) scheduleHover(x, y int) {
	if !a.canHover() || x < a.codeX() {
		return
	}
	h := &a.languageClient().hover
	if h.anchor.has(x, y) {
		return
	}
	h.doc, h.version = a.doc(), a.doc().version
	h.due = time.Now().Add(hoverDelay)
}

func (a *app) tickHover(now time.Time) {
	c := a.lsp
	h := &c.hover
	if h.doc == nil {
		return
	}
	if h.doc != a.doc() || h.doc.version != h.version || !a.canHover() {
		a.dismissHover()
		return
	}
	if card := h.card; card != nil && !card.copiedUntil.IsZero() && !now.Before(card.copiedUntil) {
		card.copiedUntil = time.Time{}
		a.paint = true
	}
	if !h.leave.IsZero() && !now.Before(h.leave) {
		a.dismissHover()
		if a.editorRegion(a.mx, a.my) == editorText {
			a.scheduleHover(a.mx, a.my)
		}
		return
	}
	if h.pending != nil {
		select {
		case res := <-h.pending:
			h.pending = nil
			if res.ticket == h.ticket && strings.TrimSpace(res.content.Hover) != "" {
				h.content = res.content
				h.updateCard()
				a.paint = true
			}
		default:
			return
		}
	}
	if h.due.IsZero() || now.Before(h.due) {
		return
	}
	h.due = time.Time{}
	span, anchor, ok := a.symbolAt(a.mx, a.my)
	a.hoverDiagnostics(anchor)
	if !ok {
		return
	}
	s, err := a.lspSnapshot(lspbridge.Hover, span.lo(), "")
	if err != nil {
		return
	}
	done := make(chan hoverResult, 1)
	h.pending = done
	ticket := h.ticket
	go func() {
		reply, _ := s.run(c.ctx, c)
		done <- hoverResult{ticket, reply.HoverContent}
	}()
}

// The same boxes that draw the waves and the end-of-line message are
// their hover targets, including punctuation and empty diagnostic ranges.
func (a *app) hoverDiagnostics(symbol box) {
	h := &a.lsp.hover
	h.refresh = false
	h.anchor, h.issues = symbol, nil
	x, y := a.mx, a.my
	line := a.changes.open.sourceLine(a.editorList().index(y))
	row := a.lsp.diagnostics.rows[line]
	if row != nil && a.editorRegion(x, y) == editorText {
		lens := row.lens.has(x, y)
		if lens {
			h.anchor = row.lens
		}
		for _, span := range row.spans {
			b := span.hit
			if lens || b.has(x, y) || symbol.w > 0 && b.y == symbol.y && b.x < symbol.x+symbol.w && b.x+b.w > symbol.x {
				h.issues = append(h.issues, span.item)
				if h.anchor.w == 0 {
					h.anchor = b
				}
			}
		}
	}
	h.updateCard()
	if h.card != nil {
		a.paint = true
	}
}

func (h *hoverState) updateCard() {
	// Keep the panel stable while the user is selecting or following a link.
	if c := h.card; c != nil && (c.dragging || c.copyDown || !c.selection.empty() || c.over != "") {
		return
	}
	if h.content.Hover == "" && len(h.issues) == 0 {
		h.card = nil
		return
	}
	c := &hoverCard{text: h.content.Hover}
	var prefix strings.Builder
	for _, issue := range h.issues {
		label := "Error"
		if issue.Severity == lspbridge.Warning {
			label = "Warning"
		}
		if issue.Source != "" {
			label += " · " + issue.Source
		}
		if issue.Code != "" {
			label += " (" + issue.Code + ")"
		}
		prefix.WriteString(label + "  " + strings.ReplaceAll(strings.ReplaceAll(issue.Message, "\r", ""), "\t", "    ") + "\n")
		c.diagnostics = append(c.diagnostics, hoverDiagnostic{prefix.Len(), issue.Severity})
	}
	if prefix.Len() != 0 {
		c.text = strings.TrimSuffix(prefix.String()+c.text, "\n")
	}
	for _, run := range h.content.Runs {
		run.Start += prefix.Len()
		run.End += prefix.Len()
		c.runs = append(c.runs, run)
	}
	h.card = c
}

// Treat data received over the helper pipe as untrusted. Only explicit
// clicks on web URLs can open another application.
func (a *app) openHoverLink(link string) {
	u, err := url.Parse(link)
	if err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
		a.openExternal(link)
	}
}

func (c *hoverCard) copy(text string) {
	if text != "" && copyText(text) {
		c.copiedUntil = time.Now().Add(time.Second)
	}
}

func (a *app) hoverHit(c *hoverCard, x, y int) (int, string) {
	row := c.top + clamp((y-c.panel.y-hoverPadY)/c.step, 0, c.rows-1)
	line := c.lines[row]
	x -= c.panel.x + hoverPadX + line.indent
	at := line.start
	for _, cell := range line.cells {
		if x < 0 {
			return at, ""
		}
		if x < cell.width {
			if x >= cell.width/2 {
				at = cell.end
			}
			return at, cell.link
		}
		at = cell.end
		x -= cell.width
	}
	return at, ""
}

func (a *app) hoverMouse(e event) bool {
	h := &a.lsp.hover
	if h.doc == nil {
		return false
	}
	c := h.card
	if c != nil && c.rows > 0 && (c.panel.has(e.x, e.y) || c.dragging || c.copyDown) {
		h.leave = time.Time{}
		a.mx, a.my = e.x, e.y
		if e.kind == evWheel && e.dy != 0 {
			step := 3
			if e.dy > 0 {
				step = -step
			}
			c.top = clamp(c.top+step, 0, len(c.lines)-c.rows)
		}
		button := c.copyButton().has(e.x, e.y)
		body := !button && e.y >= c.panel.y+hoverPadY && e.y < c.panel.y+hoverPadY+c.rows*c.step
		at, link := a.hoverHit(c, e.x, e.y)
		if !body {
			link = ""
		}
		c.over = link
		switch e.kind {
		case evMouse:
			icon := cursorArrow
			if body {
				icon = cursorText
			}
			if link != "" || button {
				icon = cursorHand
			}
			if a.win != nil {
				a.win.pointer(icon)
			}
			if c.dragging {
				c.selection.Head = at
			}
		case evDown:
			if e.button == 1 {
				c.copyDown, c.pressedLink = button, link
				if body {
					c.selection = point(at)
					c.dragging = true
					if e.clicks == 2 && link == "" {
						c.selection = wordAt(&input{text: c.text}, at)
						c.dragging = false
						c.copy(c.text[c.selection.lo():c.selection.hi()])
					}
				}
			}
		case evUp:
			if e.button == 1 {
				if c.dragging {
					c.selection.Head = at
					if !c.selection.empty() {
						c.copy(c.text[c.selection.lo():c.selection.hi()])
					} else if body && link != "" && c.pressedLink == link {
						a.openHoverLink(link)
					}
				} else if c.copyDown && button {
					c.copy(c.text)
				}
				c.dragging, c.copyDown, c.pressedLink = false, false, ""
			}
		}
		a.paint = true
		return true
	}
	if e.kind == evMouse && h.anchor.has(e.x, e.y) {
		h.leave = time.Time{}
		if c != nil && c.over != "" {
			c.over = ""
			a.paint = true
		}
		return false
	}
	if e.kind == evMouse && c != nil {
		// Allow a short diagonal crossing between the word and panel.
		if h.leave.IsZero() {
			h.leave = time.Now().Add(180 * time.Millisecond)
		}
		a.mx, a.my = e.x, e.y
		return true
	}
	a.dismissHover()
	return false
}

func (a *app) drawHover() {
	h := &a.lsp.hover
	if h.refresh && h.doc != nil && h.due.IsZero() && (h.anchor.w == 0 || h.anchor.has(a.mx, a.my)) {
		_, anchor, _ := a.symbolAt(a.mx, a.my)
		a.hoverDiagnostics(anchor)
	}
	c := h.card
	if c == nil || !a.canHover() {
		return
	}
	if c.lines == nil {
		a.layoutHover(c, h.anchor)
		if c.rows == 0 {
			a.dismissHover()
			return
		}
	}
	a.full()
	a.panel(c.panel, 7)
	a.drawHoverLines(c)
	button := c.copyButton()
	icon, color := iconDuplicate, a.dim
	if button.has(a.mx, a.my) {
		a.rounded(button, 5, a.blue.opacity(32))
		color = a.blue
	}
	if !c.copiedUntil.IsZero() {
		icon, color = iconCheck, a.green
	}
	a.icon(icon, button.x+button.w/2, button.y+button.h/2, color)
}
