package main

import "math"

// Controls come in two families. Tool controls are flat, square and compact,
// for bars, headings and rows: status bar, sidebar, comparisons, Find. Only the
// new tab button and closeButton are round, and inlineFace has soft corners.
// Action buttons are raised, for dialogs and panels.

const (
	actionRadius = 6
	inlineRadius = 4
	toolHeight   = 22
	chevronWidth = 14
)

// Tint with the text color, so a control looks the same on every surface.
func (p *painter) toolRest() ink  { return p.fg.opacity(16) }
func (p *painter) toolHover() ink { return p.fg.opacity(38) }

// A popup, dialog or drag owns the pointer over everything behind it.
func (a *app) overTool(b box) bool {
	return b.has(a.mx, a.my) && a.drag == "" && !a.popupOpen() && !a.confirming()
}

func (p *painter) toolInk(over, on bool) ink {
	switch {
	case on:
		return p.filterText()
	case over:
		return p.fg
	}
	return p.dim
}

// Only the pointer fills a control. Something switched on or open gets just a
// blue underline.
func (p *painter) toolFace(b box, over, on bool) {
	if over {
		p.fillBox(b, p.toolHover())
	}
	p.underline(b, on)
}

func (p *painter) underline(b box, on bool) {
	if on {
		// Leave the final device pixel for the panel divider.
		p.controlUnderline(b, 1, p.blue)
	}
}

// Use the thicker rounding of the two-unit Git Changes indicator at
// fractional scales. Its height must not depend on the control's position.
func (p *painter) controlUnderline(b box, insetPx int, color ink) {
	r := p.drawRect(b)
	h := int(math.Ceil(2 * float64(p.scale)))
	p.emit(r.x, r.y+r.h-insetPx-h, r.w, h, -1, 0, color)
}

// The round hover of the new tab button and of every small close button.
func (p *painter) roundFace(b box) {
	n := min(b.w, b.h) &^ 1
	p.rounded(box{b.x + (b.w-n)/2, b.y + (b.h-n)/2, n, n}, n/2, p.toolHover())
}

// A close button looks the same on a tab, a field, a panel or an
// expanded change.
func (p *painter) closeButton(b box, over bool) {
	x, y := b.x+b.w/2, b.y+b.h/2
	if over {
		p.roundFace(box{x - 10, y - 10, 20, 20})
	}
	p.icon(iconTabClose, x, y, p.toolInk(over, false))
}

// Buttons that sit beside text, rather than fill a bar, have soft corners.
func (p *painter) inlineFace(b box) { p.rounded(b, inlineRadius, p.toolHover()) }

// An icon alone needs no fill until the pointer reaches it.
func (p *painter) toolIcon(b box, icon symbol, over, on bool) {
	p.toolFace(b, over, on)
	p.iconIn(b, icon, p.toolInk(over, on))
}

// A control beside text, with soft corners and the same states as toolIcon.
func (p *painter) inlineIcon(b box, icon symbol, over, on bool) {
	if over {
		p.inlineFace(b)
	}
	p.underline(b, on)
	p.iconIn(b, icon, p.toolInk(over, on))
}

// A copy button turns into a green check for a moment after copying.
func (p *painter) copyIcon(over, copied bool) (symbol, ink) {
	if copied {
		return iconCheck, p.green
	}
	return iconDuplicate, p.toolInk(over, false)
}

// The arrow of a heading that shows or hides the rows below it.
func foldIcon(open bool) symbol {
	if open {
		return iconDown
	}
	return iconRight
}

// Center a square face for an icon inside its larger click target.
func (b box) toolSquare() box {
	n := min(24, b.w, b.h-4)
	return box{b.x + (b.w-n)/2, b.y + (b.h-n)/2, n, n}
}

func (p *painter) toolText(b box, label string, menu bool, c ink) {
	p.toolLabel(b, -1, label, menu, c)
}

const (
	toolIconSpace     = 20
	minToolLabelWidth = toolIconSpace + 36
)

// Hover fills the hit target, but the active line follows the visible label.
func (a *app) toolTab(b box, id symbol, label string, on bool) {
	a.toolTabWithBadge(b, id, label, on, "")
}

const tabBadgeGap = 6

func (a *app) toolTabWithBadge(b box, id symbol, label string, on bool, badge string) {
	// The sidebar divider and its resize corner take presses ahead of tabs.
	over := a.overTool(b) && !a.onSplit(a.mx)
	a.toolFace(b, over, false)
	if badge != "" {
		b.w -= tabBadgeGap + a.modeBadgeWidth(badge)
	}
	content := a.toolLabel(b, id, label, false, a.toolInk(over, on))
	if badge != "" {
		content.w += tabBadgeGap + a.modeBadgeWidth(badge)
		a.modeBadge(content.x+content.w, b.y+b.h/2, badge, a.fg.opacity(15))
	}
	a.underline(content, on && content.w > 0)
}

func (p *painter) toolLabel(b box, id symbol, label string, menu bool, c ink) box {
	if id >= 0 {
		if b.w < 16 {
			return box{}
		}
		if !menu && b.w < minToolLabelWidth {
			p.iconIn(b, id, c)
			return box{b.x + b.w/2 - 7, b.y, 14, b.h}
		}
		b.x += toolIconSpace
		b.w -= toolIconSpace
	}
	end := 0
	if menu && b.w >= 8+chevronWidth {
		end = chevronWidth
	}
	label = p.fitName(&p.small, label, b.w-8-end)
	w := p.width(&p.small, label)
	x := b.x + (b.w-w-end)/2
	if id >= 0 {
		p.icon(id, x-13, b.y+b.h/2, c)
	}
	p.note(x, b.y+b.h/2+4, label, c)
	if end > 0 {
		p.icon(iconDown, x+w+end/2+2, b.y+b.h/2, c)
	}
	left := x
	if id >= 0 {
		left -= toolIconSpace
	}
	return box{left, b.y, x + w + end - left, b.h}
}

// A labeled control keeps a faint fill so it reads as a button. Those that
// open a list end in a chevron.
func (p *painter) toolButton(b box, label string, menu, over bool) {
	if !over {
		p.fillBox(b, p.toolRest())
	}
	p.toolFace(b, over, false)
	p.toolText(b, label, menu, p.fg)
}

type actionKind uint8

const (
	plainAction actionKind = iota
	primaryAction
	dangerAction
	disabledAction
)

func chosenAction(on bool) actionKind {
	if on {
		return primaryAction
	}
	return plainAction
}

// Draw a raised button and return the color for its label.
func (p *painter) actionFace(b box, r int, kind actionKind, over, pressed bool) ink {
	switch kind {
	case primaryAction:
		base := p.blue
		if over {
			base = base.mix(p.fg, 42)
		}
		p.accentFace(b, r, base, pressed)
		return p.bg
	case dangerAction:
		base, fg := p.bg.mix(p.red, 35), p.red
		if over {
			base, fg = p.red, p.bg
		}
		p.buttonFace(b, r, base, pressed)
		return fg
	case disabledAction:
		p.outlined(b, r, p.border, p.pane)
		return p.muted
	}
	p.buttonFace(b, r, p.buttonBase(over), pressed)
	return p.fg
}

// A raised button with its label in the middle.
func (p *painter) actionButton(b box, label string, kind actionKind, over, pressed bool) {
	fg := p.actionFace(b, actionRadius, kind, over, pressed)
	p.textIn(b, p.fitName(&p.ui, label, b.w-8), fg)
}

func (p *painter) iconIn(b box, icon symbol, c ink) { p.icon(icon, b.x+b.w/2, b.y+b.h/2, c) }

func (p *painter) textIn(b box, label string, c ink) {
	p.text(b.x+(b.w-p.width(&p.ui, label))/2, b.y+b.h/2+5, label, c)
}

// Small text that ends at the right edge. Return where it starts.
func (p *painter) noteRight(right, y int, label string, c ink) int {
	x := right - p.width(&p.small, label)
	p.note(x, y, label, c)
	return x
}

func (p *painter) noteCenter(x, y int, label string, c ink) {
	p.note(x-p.width(&p.small, label)/2, y, label, c)
}

// The title of a small panel, with a hint that ends at the right edge.
func (p *painter) panelHeading(b box, right int, title, hint string, c ink) {
	p.text(b.x+16, b.y+26, title, p.fg)
	p.noteRight(right, b.y+25, hint, c)
}

// A row that names an action and shows its keys at the right.
func (p *painter) commandRow(r box, left int, label, keys string, on, keyboard, pressed bool) {
	if on {
		p.menuHighlight(r, p.blue, keyboard, pressed)
	}
	mid, width := r.y+r.h/2, r.x+r.w-12-left
	if keys != "" {
		width -= p.shortcutAtRight(r.x+r.w-10, mid, width*2/3, keys, p.fg, on, pressed) + 10
	}
	p.text(left, mid+5, p.fitName(&p.ui, label, width), p.fg)
}
