package main

import (
	"fmt"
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
	text                       string
	mdn                        string
	runs                       []lspbridge.HoverRun
	diagnostics                []hoverDiagnostic
	panel                      box
	lines                      []hoverLine
	top, rows, step            int
	selection                  cursor
	dragging, copyDown, copied bool
	pressedLink, over          string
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

// Avoid walking an arbitrarily long generated identifier on the UI thread.
func symbolSpan(t *tree, at int, allowPrevious bool) cursor {
	part := func(i int) bool { return i >= 0 && i < t.len() && (t.kind(i) == 1 || t.at(i) == '$') }
	if !part(at) && allowPrevious && at > 0 {
		at = t.prev(at)
	}
	if !part(at) {
		return cursor{}
	}
	lo, hi := at, at
	for lo > 0 && part(t.prev(lo)) {
		lo = t.prev(lo)
		if at-lo > 1024 {
			return cursor{}
		}
	}
	for part(hi) {
		hi = t.next(hi)
		if hi-lo > 1024 {
			return cursor{}
		}
	}
	return cursor{lo, hi}
}

// A click uses the nearest insertion point. Hover needs the character
// under the whole pixel cell, including the right side of the final letter.
func (a *app) symbolAt(x, y int) (cursor, box, bool) {
	d := a.doc()
	if d == nil || d.binary() || x < a.codeX() || x >= a.codeRight() || a.editorRegion(x, y) != editorText {
		return cursor{}, box{}, false
	}
	list := a.editorList()
	row := list.index(y)
	line := a.changes.open.sourceLine(row)
	if y < list.origin() || line >= d.root.lines() || a.changes.open.viewRow(line) != row {
		return cursor{}, box{}, false
	}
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
	anchor := box{left + start*a.cw, list.origin() + row*a.lh, (end - start) * a.cw, a.lh}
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
	c := &hoverCard{text: h.content.Hover, mdn: h.content.MDN}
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

func (c *hoverCard) mdnButton() box { return box{c.panel.x + c.panel.w - 193, c.panel.y + 5, 91, 25} }

func (c *hoverCard) copyButton() box { return box{c.panel.x + c.panel.w - 94, c.panel.y + 4, 87, 27} }

func (a *app) hoverHit(c *hoverCard, x, y int) (int, string) {
	row := c.top + clamp((y-c.panel.y-39)/c.step, 0, c.rows-1)
	line := c.lines[row]
	x -= c.panel.x + 18 + line.indent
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
		body := e.y >= c.panel.y+39 && e.y < c.panel.y+39+c.rows*c.step
		button := c.copyButton().has(e.x, e.y)
		mdn := c.mdn != "" && c.mdnButton().has(e.x, e.y)
		at, link := a.hoverHit(c, e.x, e.y)
		if mdn {
			link = c.mdn
		} else if !body {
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
		case evWheel:
			if e.dy != 0 {
				step := 3
				if e.dy > 0 {
					step = -step
				}
				c.top = clamp(c.top+step, 0, max(0, len(c.lines)-c.rows))
			}
		case evDown:
			if e.button == 1 {
				c.copied = false
				c.copyDown, c.pressedLink = button, link
				if body {
					c.selection = point(at)
					c.dragging = true
					if e.clicks == 2 && link == "" {
						c.selection = wordAt(&input{text: c.text}, at)
						c.dragging = false
						c.copied = copyText(c.text[c.selection.lo():c.selection.hi()])
					}
				}
			}
		case evUp:
			if e.button == 1 {
				if c.dragging {
					c.selection.Head = at
					if !c.selection.empty() {
						c.copied = copyText(c.text[c.selection.lo():c.selection.hi()])
					} else if body && link != "" && c.pressedLink == link {
						a.openHoverLink(link)
					}
				} else if mdn && c.pressedLink == link {
					a.openHoverLink(link)
				} else if c.copyDown && button {
					c.copied = copyText(c.text)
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
	b := c.panel
	a.full()
	a.panel(b, 9)
	if len(c.diagnostics) > 0 {
		a.badge(b.x+21, b.y+18, 10, iconWarning, a.diagnosticColor(c.diagnostics[0].severity))
	} else {
		a.badge(b.x+21, b.y+18, 10, iconInfo, a.blue)
	}
	hint := "Drag to copy"
	if len(c.lines) > c.rows {
		hint = fmt.Sprintf("%d–%d of %d", c.top+1, c.top+c.rows, len(c.lines))
	}
	if c.over != "" {
		hint = c.over
	}
	hintWidth := b.w - 142
	if c.mdn != "" {
		button := c.mdnButton()
		tint := a.blue.opacity(25)
		if button.has(a.mx, a.my) {
			tint = a.blue.opacity(50)
		}
		a.rounded(button, 5, tint)
		label := "MDN Docs ↗"
		a.note(button.x+(button.w-a.width(&a.small, label))/2, b.y+22, label, a.blue)
		hintWidth -= 99
	}
	a.note(b.x+40, b.y+23, a.fitName(&a.small, hint, hintWidth), a.dim)
	button := c.copyButton()
	if button.has(a.mx, a.my) {
		a.rounded(button, 5, a.hover)
	}
	caption, icon := "Copy all", iconDuplicate
	if c.copied {
		caption, icon = "Copied", iconCheck
	}
	a.icon(icon, button.x+13, button.y+14, a.blue)
	a.note(button.x+27, b.y+23, caption, a.fg)
	a.divider(b.x+12, b.y+35, b.w-24)
	a.drawHoverLines(c)
}
