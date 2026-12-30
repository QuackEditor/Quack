package main

// Panel titles and their action buttons share one row in the sidebar,
// editor and bottom dock. Reserve the same space for painting and input.
const panelHeaderHeight = 26

type panelHeader struct {
	box
	a        *app
	previous box
	mid      int
}

func panelClose(b box) box {
	if b.h <= 0 {
		return box{}
	}
	return box{b.x + b.w - panelHeaderHeight, b.y, panelHeaderHeight, b.h}
}

// Round a moving panel's origin once. Header controls and scrolled rows
// then keep the same device-pixel offsets throughout a resize.
func (p *painter) anchorPanel(header box) {
	top := p.px(header.y)
	p.shiftY = scrollShift{logical: -header.y, physical: -top}
	p.clipBand(header, top, top+p.px(header.h))
}

func (a *app) beginPanelHeader(b box) panelHeader {
	b.h = min(b.h, panelHeaderHeight)
	h := panelHeader{b, a, a.clip, b.y + b.h/2}
	a.clip = b
	a.fillBox(b, a.top)
	return h
}

// Draw the divider last so full-height buttons never cover it on hover.
func (h panelHeader) finish() {
	h.a.clip = h.box
	h.a.bottomLine(h.x, h.y+h.h, h.w, h.a.border)
	h.a.clip = h.previous
}

func (h panelHeader) finishWithClose() {
	c := panelClose(h.box)
	h.a.clip = h.box
	h.a.toolIcon(c, iconTabClose, h.a.overTool(c), false)
	h.finish()
}

// Align empty states with the first file row below a panel heading.
func (a *app) emptyPanelLabel(x, top, width int, label string) {
	baseline := top + treePad + a.sidebarStride()/2 + a.fileBaseline
	a.label(&a.italic, x+15, baseline, a.fitName(&a.italic, label, width-24), a.dim)
}
