package main

import (
	"image"
	"math"
)

// Interpolate opaque theme colors before applying any transparency.
func (c ink) mix(other ink, amount uint8) ink {
	t := int(amount)
	channel := func(shift uint) ink {
		a, b := int(c>>shift&255), int(other>>shift&255)
		return ink((a*(255-t)+b*t+127)/255) << shift
	}
	return channel(16) | channel(8) | channel(0)
}

// Rounded controls share a small disk per radius in the glyph atlas.
func (p *painter) rounded(b box, r int, c ink) {
	r = min(r, b.w/2, b.h/2, len(p.disks)-1)
	if r <= 0 {
		p.fill(b.x, b.y, b.w, b.h, c)
		return
	}
	disk := p.disk(r)
	d := p.drawRect(b)
	// At fractional scales the two halves can round up to one pixel
	// more than the box. Trim the middle so translucent caps never stack.
	n := min(disk.w/2, d.w/2, d.h/2)
	p.emit(d.x+n, d.y, d.w-2*n, d.h, -1, 0, c)
	for i := 0; i <= 1; i++ {
		x := d.x + i*(d.w-n)
		u := disk.x + i*(disk.w-n)
		p.emit(x, d.y+n, n, d.h-2*n, -1, 0, c)
		p.emit(x, d.y, n, n, u, disk.y, c)
		p.emit(x, d.y+d.h-n, n, n, u, disk.y+disk.h-n, c)
	}
}

func (p *painter) disk(r int) box {
	if p.disks[r].w == 0 {
		p.disks[r] = p.cacheMask(diskMask(p.px(r), false))
	}
	return p.disks[r]
}

// Cache a disk by its width in physical pixels.
func (p *painter) sizedDisk(size int) box {
	b, ok := p.sizedDisks[size]
	if !ok {
		if p.sizedDisks == nil {
			p.sizedDisks = make(map[int]box)
		}
		b = p.cacheMask(diskMaskSize(size, false))
		p.sizedDisks[size] = b
	}
	return b
}

// Fill a box inside a border. Insetting the logical box would round each
// edge on its own and leave some sides thinner at fractional scales, so
// take one physical width off every side and corner.
func (p *painter) outlined(b box, r int, edge, fill ink) {
	p.bordered(b, r, 1, edge, fill)
}

// Return the area inside the border and its radius in physical pixels.
func (p *painter) bordered(b box, r, width int, edge, fill ink) (box, int) {
	d, n, pen := p.drawRect(b), p.px(r), max(1, p.px(width))
	p.roundedPixels(d, n, edge)
	d, n = d.inset(pen), max(0, n-pen)
	p.roundedPixels(d, n, fill)
	return d, n
}

// Grow a box by the same physical width on every side.
func (p *painter) halo(b box, r, width int, c ink) {
	n := max(1, p.px(width))
	p.roundedPixels(p.drawRect(b).inset(-n), p.px(r)+n, c)
}

func (p *painter) roundedPixels(d box, r int, c ink) {
	r = max(0, min(r, d.w/2, d.h/2))
	p.emit(d.x+r, d.y, d.w-2*r, d.h, -1, 0, c)
	if r == 0 {
		return
	}
	disk := p.sizedDisk(2 * r)
	for i := 0; i <= 1; i++ {
		x, u := d.x+i*(d.w-r), disk.x+i*r
		p.emit(x, d.y+r, r, d.h-2*r, -1, 0, c)
		p.emit(x, d.y, r, r, u, disk.y, c)
		p.emit(x, d.y+d.h-r, r, r, u, disk.y+r, c)
	}
}

// These four quads multiply the final framebuffer by the disk's coverage.
// Use physical bounds so fractional scaling can't leave a one-pixel seam.
func (p *painter) windowCorners() {
	d := p.disk(windowRadius)
	r := d.w / 2
	for y := 0; y <= 1; y++ {
		for x := 0; x <= 1; x++ {
			p.list = append(p.list, quad{
				uint16(x * (p.win.pixelW - r)), uint16(y * (p.win.pixelH - r)),
				uint16(r), uint16(r), int16(d.x + x*r), int16(d.y + y*r), 0,
			})
		}
	}
}

func (b box) inset(d int) box { return box{b.x + d, b.y + d, b.w - 2*d, b.h - 2*d} }

type lightProfile struct{ radius, height int }

// A smooth falloff and a thin highlight along the curved upper edge.
// Only the two caps depend on x. Repeat the center strip at any width,
// just like the tabs. Colors stay in the draw list, so theme changes
// reuse these masks and never require new texture uploads.
func lightMask(k lightProfile, dpi scale) *image.Alpha {
	w, h := k.radius*2+96, k.height
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	r := float64(k.radius)
	for y := 0; y < h; y++ {
		v := float64(y) + .5
		t := v / float64(h)
		glow := .43 * (1 - t*t*(3-2*t))
		for x := 0; x < w; x++ {
			u := float64(min(x, w-1-x)) + .5
			dist := min(u, v, float64(h)-v)
			if u < r && dist < r {
				dy := max(0., r-min(v, float64(h)-v))
				dist = r - math.Hypot(r-u, dy)
			}
			coverage := min(1., max(0., dist+.5))
			rim := min(1., max(0., float64(dpi)+.5-dist))
			rim *= max(0., 1-v/max(r, 2*float64(dpi)))
			m.Pix[y*w+x] = uint8(255*coverage*(glow+(1-glow)*rim) + .5)
		}
	}
	return m
}

func (p *painter) light(b box, r int, c ink) {
	p.lightPixels(p.drawRect(b), p.px(r), c)
}

func (p *painter) lightPixels(d box, r int, c ink) {
	h := min(d.h, p.px(56))
	if d.w <= 0 || h <= 0 {
		return
	}
	cap := min(r, d.w/2, h/2)
	key := lightProfile{cap, h}
	m, ok := p.lights[key]
	if !ok {
		m = p.cacheMask(lightMask(key, p.scale))
		if p.lights == nil {
			p.lights = make(map[lightProfile]box)
		}
		p.lights[key] = m
	}
	if cap > 0 {
		p.emit(d.x, d.y, cap, h, m.x, m.y, c)
		p.emit(d.x+d.w-cap, d.y, cap, h, m.x+m.w-cap, m.y, c)
	}
	for i := cap; i < d.w-cap; i += m.w - 2*cap {
		p.emit(d.x+i, d.y, min(d.w-cap-i, m.w-2*cap), h, m.x+cap, m.y, c)
	}
}

// One soft shadow for all floating panels. Tile the four edges between
// the corners, skipping the entire area hidden behind the panel.
const shadowPad = 12

func shadowMask(dpi scale) *image.Alpha {
	corner := dpi.px(shadowPad + 11)
	w := 2*corner + 96
	m := image.NewAlpha(image.Rect(0, 0, w, w))
	distance := func(x int) float64 {
		return max(0, float64(corner-min(x, w-1-x))-.5)
	}
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			d := math.Hypot(distance(x), distance(y))
			t := min(1., max(0., (float64(corner)-d)/(18*float64(dpi))))
			m.Pix[y*w+x] = uint8(255*t*t*(3-2*t) + .5)
		}
	}
	return m
}

func (p *painter) shadow(b box) {
	if p.panelShadow.w == 0 {
		p.panelShadow = p.cacheMask(shadowMask(p.scale))
	}
	b.y += 4
	d, m := p.drawRect(b.inset(-shadowPad)), p.panelShadow
	n := p.px(shadowPad + 11)
	c := ink(0).opacity(90)
	for i := 0; i < 2; i++ {
		x, u := d.x+i*(d.w-n), m.x+i*(m.w-n)
		y, v := d.y+i*(d.h-n), m.y+i*(m.h-n)
		p.emit(x, d.y, n, n, u, m.y, c)
		p.emit(x, d.y+d.h-n, n, n, u, m.y+m.h-n, c)
		for j := n; j < d.w-n; j += m.w - 2*n {
			p.emit(d.x+j, y, min(d.w-n-j, m.w-2*n), n, m.x+n, v, c)
		}
		for j := n; j < d.h-n; j += m.h - 2*n {
			p.emit(x, d.y+j, n, min(d.h-n-j, m.h-2*n), u, m.y+n, c)
		}
	}
}

func (p *painter) panel(b box, r int) {
	p.shadow(b)
	d, n := p.bordered(b, r, 1, p.bg.mix(p.fg, 46), p.bg.mix(p.fg, 5))
	p.lightPixels(d, n, ink(0xffffff).mix(p.blue, 120).opacity(35))
}

// A raised face casts a short shadow. Reverse the light when pressed.
func (p *painter) buttonFace(b box, r int, base ink, pressed bool) {
	shadow := b
	shadow.y++
	if pressed {
		d, n := p.bordered(b, r, 1, base.mix(0, 80), base)
		p.lightPixels(d, n, ink(0).opacity(105))
		return
	}
	p.rounded(shadow, r, ink(0).opacity(58))
	d, n := p.bordered(b, r, 1, base.mix(0, 52), base)
	p.lightPixels(d, n, ink(0xffffff).opacity(62))
}

// Primary controls look like glossy keys: a dark lower lip, a lit upper edge
// and a sheen over the top half. Pressing one drops it onto its shadow.
func (p *painter) accentFace(b box, r int, base ink, pressed bool) {
	if pressed {
		p.buttonFace(b, r, base.mix(0, 22), true)
		return
	}
	shadow := b
	shadow.y += 2
	p.rounded(shadow, r, ink(0).opacity(80))
	p.rounded(b, r, base.mix(0, 115))
	face := b.inset(1)
	p.rounded(face, r-1, base.mix(0, 48))
	face.h -= 2
	p.rounded(face, r-1, base)
	p.light(face, r-1, ink(0xffffff).opacity(135))
	sheen := face.inset(1)
	sheen.h /= 2
	p.rounded(sheen, r-2, ink(0xffffff).opacity(38))
}

func (p *painter) iconLabel(b box, icon symbol, label string, fg ink) {
	x := b.x + b.w/2 - (p.width(&p.ui, label)+28)/2
	y := b.y + b.h/2
	p.icon(icon, x+10, y, fg)
	p.text(x+28, y+5, label, fg)
}

func (p *painter) buttonBase(hover bool) ink {
	if hover {
		return p.bg.mix(p.fg, 38)
	}
	return p.bg.mix(p.fg, 17)
}

func (p *painter) focusRing(b box, r int) {
	p.halo(b, r, 3, p.blue)
	p.halo(b, r, 1, p.bg)
}

func (p *painter) well(b box, r int, edge ink, focused bool) {
	if focused {
		p.halo(b, r, 2, edge.opacity(38))
	}
	d, n := p.bordered(b, r, 1, edge, p.top)
	p.lightPixels(d, n, ink(0).opacity(43))
}

func (p *painter) highlight(b box, r int, accent ink) {
	d, n := p.bordered(b, r, 1, p.bg.mix(accent, 100), p.bg.mix(accent, 34))
	p.lightPixels(d, n, accent.opacity(79))
}

func (p *painter) menuHighlight(b box, accent ink, keyboard, pressed bool) {
	switch {
	case keyboard:
		p.highlight(b, 6, accent)
	case pressed:
		p.rounded(b, 6, p.active)
	default:
		// Panels are lighter than the sidebar. Lift the fill so the row
		// stands out as much as a hovered file.
		p.rounded(b, 6, p.hover.mix(p.fg, 13))
	}
}

func (p *painter) badge(x, y, r int, id symbol, accent ink) {
	p.highlight(box{x - r, y - r, 2 * r, 2 * r}, r, accent)
	p.icon(id, x, y, accent)
}

// The Vim or Emacs mode. Keys are drawn in keycaps.go.
func (p *painter) modeBadgeWidth(label string) int {
	return p.width(&p.small, label) + 12
}

func (p *painter) modeBadge(right, mid int, label string, fill ink) int {
	w := p.modeBadgeWidth(label)
	b := box{right - w, mid - 10, w, 20}
	p.rounded(b, 4, fill)
	p.note(b.x+6, mid+4, label, p.blue)
	return w
}

func (p *painter) divider(x, y, w int) {
	p.topLine(x, y, w, p.border)
}
