package main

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

// Something switched on or open gets a fill and a blue underline.
func (p *painter) toolFace(b box, over, on bool) {
	if on {
		p.fillBox(b, p.active)
	}
	if over {
		p.fillBox(b, p.toolHover())
	}
	if on {
		p.fill(b.x+5, b.y+b.h-2, b.w-10, 2, p.blue)
	}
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

// Copy buttons that sit beside text, rather than fill a bar, have soft corners.
func (p *painter) inlineFace(b box) { p.rounded(b, inlineRadius, p.toolHover()) }

// An icon alone needs no fill until the pointer reaches it.
func (p *painter) toolIcon(b box, icon symbol, over, on bool) {
	p.toolFace(b, over, on)
	p.icon(icon, b.x+b.w/2, b.y+b.h/2, p.toolInk(over, on))
}

// Center a square face for an icon inside its larger click target.
func (b box) toolSquare() box {
	n := min(24, b.w, b.h-4)
	return box{b.x + (b.w-n)/2, b.y + (b.h-n)/2, n, n}
}

func (p *painter) toolText(b box, label string, menu bool, c ink) {
	end := 0
	if menu && b.w >= 8+chevronWidth+p.width(&p.small, label) {
		end = chevronWidth
	}
	label = p.fitName(&p.small, label, b.w-8-end)
	w := p.width(&p.small, label)
	x := b.x + (b.w-w-end)/2
	p.note(x, b.y+b.h/2+4, label, c)
	if end > 0 {
		p.icon(iconDown, x+w+end/2+2, b.y+b.h/2, c)
	}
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
