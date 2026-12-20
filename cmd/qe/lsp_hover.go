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
	raw             string
	refresh         bool
	issues          []*lspbridge.Diagnostic
}

type hoverResult struct {
	ticket uint64
	text   string
}

type hoverLink struct {
	span cursor
	url  string
}

type hoverCard struct {
	text                       string
	links                      []hoverLink
	diagnostics                []hoverDiagnostic
	panel                      box
	lines                      []cursor
	top, rows                  int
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
			if res.ticket == h.ticket && strings.TrimSpace(res.text) != "" {
				h.raw = res.text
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
		done <- hoverResult{ticket, reply.Hover}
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
	if h.raw == "" && len(h.issues) == 0 {
		h.card = nil
		return
	}
	c := parseHover(h.raw)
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
		for i := range c.links {
			link := &c.links[i]
			link.span = cursor{link.span.lo() + prefix.Len(), link.span.hi() + prefix.Len()}
		}
		c.text = strings.TrimSuffix(prefix.String()+c.text, "\n")
	}
	h.card = c
}

// Markdown is inert. Recognize links to web pages only, never command,
// file or editor URLs. Store byte offsets in the displayed text so soft
// wraps do not introduce newlines into a copied selection.
func parseHover(raw string) *hoverCard {
	c := &hoverCard{}
	var out strings.Builder
	code := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(strings.ReplaceAll(line, "\t", "    "), " \r")
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			code = !code
			continue
		}
		if line == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		if code {
			out.WriteString(line)
			continue
		}
		// TypeScript's DOM docs frequently combine bold and inline code.
		for _, marker := range []string{"**", "`"} {
			if strings.Count(line, marker) >= 2 {
				line = strings.ReplaceAll(line, marker, "")
			}
		}
		for len(line) > 0 {
			i := strings.IndexAny(line, "[h")
			if i < 0 {
				out.WriteString(line)
				break
			}
			out.WriteString(line[:i])
			line = line[i:]
			label, dest, n := hoverURL(line)
			if n == 0 {
				out.WriteByte(line[0])
				line = line[1:]
				continue
			}
			start := out.Len()
			out.WriteString(label)
			c.links = append(c.links, hoverLink{cursor{start, out.Len()}, dest})
			line = line[n:]
		}
	}
	c.text = out.String()
	return c
}

func hoverURL(s string) (label, dest string, n int) {
	if s[0] == '[' {
		mid := strings.IndexAny(s[1:], "[]") + 1
		if mid < 2 || !strings.HasPrefix(s[mid:], "](") {
			return "", "", 0
		}
		level := 1
		for i := mid + 2; i < len(s); i++ {
			if s[i] == '(' {
				level++
			}
			if s[i] == ')' {
				level--
			}
			if level == 0 {
				label, dest, n = s[1:mid], s[mid+2:i], i+1
				break
			}
		}
	} else if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		n = strings.IndexAny(s, " \t<>[]`\"")
		if n < 0 {
			n = len(s)
		}
		dest = strings.TrimRight(s[:n], ".,:;!)")
		label, n = dest, len(dest)
	}
	if dest == "" {
		return "", "", 0
	}
	u, err := url.Parse(dest)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", 0
	}
	return label, dest, n
}

func (c *hoverCard) copyButton() box { return box{c.panel.x + c.panel.w - 94, c.panel.y + 4, 87, 27} }

func (a *app) hoverHit(c *hoverCard, x, y int) (int, string) {
	row := c.top + clamp((y-c.panel.y-39)/a.fieldLine(), 0, c.rows-1)
	line := c.lines[row]
	x -= c.panel.x + 16
	at := line.lo()
	for at < line.hi() {
		n, w := a.labelUnit(&a.ui, c.text[at:line.hi()])
		if x < w {
			link := ""
			if x >= 0 {
				for _, l := range c.links {
					if at >= l.span.lo() && at < l.span.hi() {
						link = l.url
						break
					}
				}
			}
			if x >= w/2 {
				at += n
			}
			return at, link
		}
		at += n
		x -= w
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
		body := e.y >= c.panel.y+39 && e.y < c.panel.y+39+c.rows*a.fieldLine()
		button := c.copyButton().has(e.x, e.y)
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
				c.copyDown = button
				if body {
					c.selection = point(at)
					c.dragging, c.pressedLink = true, link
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
					} else if link != "" && c.pressedLink == link {
						a.openExternal(link)
					}
				} else if c.copyDown && button {
					c.copied = copyText(c.text)
				}
				c.dragging, c.copyDown = false, false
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

func (a *app) layoutHover(c *hoverCard, anchor box) {
	maxW := min(550, a.w-16)
	width := 234
	for start := 0; start < len(c.text); {
		at, w, space := start, 0, -1
		for at < len(c.text) && c.text[at] != '\n' {
			n, advance := a.labelUnit(&a.ui, c.text[at:])
			if at > start && w+advance > maxW-32 {
				if space > start {
					at = space
				}
				break
			}
			if c.text[at] == ' ' {
				space = at + 1
			}
			at, w = at+n, w+advance
		}
		c.lines = append(c.lines, cursor{start, at})
		width = max(width, a.width(&a.ui, c.text[start:at])+32)
		start = at
		if start < len(c.text) && c.text[start] == '\n' {
			start++
		}
		if len(c.lines) >= 512 {
			break
		}
	}
	width = min(width, maxW)
	above, below := anchor.y-a.barHeight()-5, a.contentBottom()-anchor.y-anchor.h-5
	c.rows = min(12, len(c.lines), max(1, (max(above, below)-49)/a.fieldLine()))
	height := 49 + c.rows*a.fieldLine()
	y := anchor.y + anchor.h
	if height > below {
		y = anchor.y - height
	}
	c.panel = box{clamp(anchor.x-8, 8, a.w-width-8), max(a.barHeight(), y), width, height}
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
	b, step := c.panel, a.fieldLine()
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
	a.note(b.x+40, b.y+23, a.fitName(&a.small, hint, b.w-142), a.dim)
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
	for i, line := range c.lines[c.top : c.top+c.rows] {
		y, x := b.y+39+i*step, b.x+16
		l, r := max(line.lo(), c.selection.lo()), min(line.hi(), c.selection.hi())
		if l < r {
			a.fill(x+a.width(&a.ui, c.text[line.lo():l]), y, a.width(&a.ui, c.text[l:r]), step, a.selection)
		}
		color := a.fg
		if i+c.top == 0 || len(c.diagnostics) > 0 && line.lo() == c.diagnostics[len(c.diagnostics)-1].end {
			color = a.blue
		}
		for _, issue := range c.diagnostics {
			if line.lo() < issue.end {
				color = a.diagnosticColor(issue.severity)
				break
			}
		}
		at := line.lo()
		for _, link := range c.links {
			l, r := max(at, link.span.lo()), min(line.hi(), link.span.hi())
			if l >= r {
				continue
			}
			x = a.text(x, y+step*3/4, c.text[at:l], color)
			end := a.text(x, y+step*3/4, c.text[l:r], a.blue)
			a.fill(x, y+step*3/4+2, end-x, 1, a.blue)
			x, at = end, r
		}
		a.text(x, y+step*3/4, c.text[at:line.hi()], color)
	}
}
