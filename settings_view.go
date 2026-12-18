package main

import (
	"image"
	"math"
	"strconv"
)

const fontRow = 30

// Rounded controls share a small disk per radius in the glyph atlas.
func (p *painter) rounded(b box, r int, c ink) {
	disk := p.disks[r]
	if disk.w == 0 {
		n := 2 * p.px(r)
		img := image.NewAlpha(image.Rect(0, 0, n, n))
		for i := range img.Pix {
			x, y := float64(i%n-n/2)+0.5, float64(i/n-n/2)+0.5
			img.Pix[i] = uint8(255 * min(1.0, max(0.0, float64(n)/2+0.5-math.Hypot(x, y))))
		}
		disk = p.cacheMask(img)
		p.disks[r] = disk
	}
	d := p.drawRect(b)
	n := disk.w / 2
	p.emit(d.x+n, d.y, d.w-2*n, d.h, -1, 0, c)
	for i := 0; i <= 1; i++ {
		x := d.x + i*(d.w-n)
		p.emit(x, d.y+n, n, d.h-2*n, -1, 0, c)
		p.emit(x, d.y, n, n, disk.x+i*n, disk.y, c)
		p.emit(x, d.y+d.h-n, n, n, disk.x+i*n, disk.y+n, c)
	}
}

func (b box) inset(d int) box { return box{b.x + d, b.y + d, b.w - 2*d, b.h - 2*d} }

func (a *app) control(id setting, b box) bool {
	s := a.settings
	s.controls = append(s.controls, settingControl{b, id})
	return id == s.focus || !s.open && a.my >= bar && b.has(a.mx, a.my)
}

func (a *app) settingsView() {
	s := a.settings
	s.controls = s.controls[:0]
	a.fill(0, 0, a.w, a.h, a.pane)
	a.fill(0, 0, a.w, bar, a.top)
	a.fill(0, bar-1, a.w, 1, a.border)
	a.strip, _ = layoutBar(a.w, a.Width, false, a.win.frame != nil)
	right := a.strip.buttons[settingsButton].x
	a.strip.drag = box{backEnd, 0, right - backEnd, bar}
	a.win.setDragArea(a.strip.drag)
	a.drawLogo()
	col := a.dim
	if a.settingsHit(a.mx, a.my) == backToEditor {
		col = a.blue
	}
	a.icon(iconBack, logoWidth+23, bar/2, col)
	a.text(logoWidth+42, 26, "Back to editor", col)
	a.drawButtons()

	w := min(810, a.w-48)
	x := (a.w - w) / 2
	previewH := 4*a.lh + 32
	columns := 2
	if w < 540 {
		columns = 1
	}
	toggles := []struct {
		id    setting
		label string
		on    bool
	}{
		{showNumbers, "Line numbers", a.prefs.LineNumbers},
		{showCurrent, "Highlight current line", a.prefs.HighlightLine},
		{fontLigatures, "Code ligatures", a.prefs.FontLigatures},
		{indentGuides, "Indent guides", a.prefs.IndentGuides},
		{bounceEdges, "Overscroll bounce", a.prefs.OverscrollBounce},
		{scrollPastEnd, "Scroll past last line", a.prefs.ScrollPastEnd},
		{showMinimap, "Minimap", a.prefs.Minimap},
		{smoothWheel, "Smooth scrolling", a.prefs.SmoothScroll},
	}
	toggleRows := (len(toggles) + columns - 1) / columns
	s.height = 344 + previewH + toggleRows*44 + 96 + 28
	view := a.pageScroll()
	view.bound()
	a.shiftY = view.shift(a.scale)
	y := view.origin()
	a.clip = box{0, bar, a.w, a.h - bar}
	a.label(&a.heading, x, y+51, "Settings", a.fg)
	r := box{x + w - 124, y + 25, 124, 34}
	col = a.dim
	if a.control(resetDefaults, r) {
		a.rounded(r, 5, a.hover)
		col = a.fg
	}
	a.text(r.x+10, r.y+22, "Reset defaults", col)
	if s.problem != "" {
		a.note(x, y+76, s.problem, a.red)
	}
	a.text(x, y+98, "Color theme", a.fg)
	gap := 12
	if w < 580 {
		gap = 8
	}
	for i := range themes {
		left := x + i*(w+gap)/len(themes)
		right := x + (i+1)*(w+gap)/len(themes) - gap
		a.themeTile(i, box{left, y + 111, right - left, 103})
	}
	stepW := clamp(w/4, 132, 180)
	field := box{x, y + 264, w - 2*(stepW+gap), 38}
	a.text(x, y+251, "Font family", a.fg)
	edge := a.border
	if a.control(fontFamily, field) || s.open {
		edge = a.blue
	}
	a.rounded(field, 5, edge)
	a.rounded(field.inset(1), 4, a.bg)
	name := a.monoName
	if name == "" {
		name = "Default"
	}
	old := a.clip
	a.clip.w = field.x + field.w - 30
	a.text(field.x+12, field.y+24, name, a.fg)
	a.clip = old
	a.icon(iconDown, field.x+field.w-18, field.y+19, a.dim)
	step := box{field.x + field.w + gap, field.y, stepW, 38}
	a.stepper(step, sizeDown, "Font size", strconv.Itoa(a.prefs.FontSize)+" px", a.prefs.FontSize > 10, a.prefs.FontSize < 36)
	step.x += stepW + gap
	a.stepper(step, heightDown, "Line height", strconv.Itoa(a.prefs.LineHeight)+"%", a.prefs.LineHeight > 120, a.prefs.LineHeight < 200)

	preview := box{x, y + 324, w, previewH}
	a.preview(preview)
	toggle := box{x, preview.y + preview.h + 20, w / columns, 40}
	for i, item := range toggles {
		b := toggle
		b.x += i % columns * b.w
		b.y += i / columns * 44
		a.toggleRow(b, item.id, item.label, item.on)
	}
	widthY := toggle.y + toggleRows*44 + 8
	a.text(x, widthY+24, "Minimap width", a.fg)
	mw := a.prefs.MinimapWidth
	a.stepper(box{x + w - 136, widthY, 136, 38}, mapNarrower, "", strconv.Itoa(mw)+" px", mw > minMapWidth, mw < maxMapWidth)
	a.scrollSlider(box{x, widthY + 48, w, 38})
	a.shiftY = scrollShift{}
	if top, h := view.thumb(); h > 0 {
		a.fill(a.w-9, top, 5, h, a.thumb)
	}
	if s.open {
		a.fontMenu(field)
	}
	a.full()
}

func (a *app) scrollSlider(b box) {
	s := a.settings
	value := a.prefs.ScrollFactor
	if s.pressed == factorSlider {
		value = s.dragFactor
	}
	c := a.blue
	if !a.prefs.SmoothScroll {
		c = a.dim
	}
	a.text(b.x, b.y+24, "Smoothing factor", a.fg)
	steps := box{b.x + b.w - 136, b.y, 136, b.h}
	track := box{b.x + 152, b.y, steps.x - b.x - 180, b.h}
	s.factorTrack = track
	active := a.control(factorSlider, box{track.x - 10, b.y, track.w + 20, b.h})
	x := track.x + int(math.Round(value*float64(track.w)))
	y := b.y + b.h/2
	a.fill(track.x, y-2, track.w, 4, a.thumb)
	a.fill(track.x, y-2, x-track.x, 4, c)
	if active || s.pressed == factorSlider {
		a.rounded(box{x - 10, y - 10, 20, 20}, 10, c)
	}
	a.rounded(box{x - 7, y - 7, 14, 14}, 7, a.fg)
	a.stepper(steps, factorDown, "", strconv.FormatFloat(value, 'f', 2, 64), value > 0, value < 1)
}

func (a *app) themeTile(i int, b box) {
	t := &themes[i]
	selected := a.prefs.Theme == t.name
	edge, n := a.border, 1
	if a.control(firstTheme+setting(i), b) {
		edge = a.dim
	}
	if selected {
		edge, n = a.blue, 2
	}
	a.rounded(b, 7, edge)
	a.rounded(b.inset(n), 7-n, t.bg)
	// A miniature code sample uses each theme's own syntax colors.
	unit := (b.w - 26) / 25
	x, y := b.x+13, b.y+12
	for j, c := range []ink{t.purple, t.function, t.green, t.teal, t.gold} {
		offset := 0
		if j > 0 && j < 4 {
			offset = 3 * unit
		}
		w := []int{6, 9, 5, 8, 7}[j] * unit
		a.fill(x+offset, y+j*10, w, 4, c)
		a.fill(x+offset+w+4, y+j*10, []int{11, 5, 10, 4, 0}[j]*unit, 4, []ink{t.function, t.gold, t.dim, t.green, t.fg}[j])
	}
	a.fill(b.x+n, b.y+66, b.w-2*n, 1, t.border)
	if selected {
		a.icon(iconCheck, b.x+b.w-17, b.y+84, t.blue)
	}
	if b.w < 132 {
		a.note(b.x+9, b.y+88, t.name, t.fg)
	} else {
		a.text(b.x+13, b.y+89, t.name, t.fg)
	}
}

func (a *app) stepper(b box, id setting, label, value string, lower, higher bool) {
	a.text(b.x, b.y-13, label, a.fg)
	a.rounded(b, 5, a.border)
	a.rounded(b.inset(1), 4, a.bg)
	for i, icon := range []symbol{iconMinus, iconPlus} {
		k := box{b.x + i*(b.w-36), b.y, 36, b.h}
		on := a.control(id+setting(i), k)
		c := a.dim
		if i == 0 && !lower || i == 1 && !higher {
			c = a.thumb
		} else if on {
			a.rounded(k.inset(2), 4, a.hover)
			c = a.blue
		}
		a.icon(icon, k.x+18, b.y+19, c)
	}
	a.text(b.x+(b.w-a.width(&a.ui, value))/2, b.y+24, value, a.fg)
}

func (a *app) toggleRow(b box, id setting, label string, on bool) {
	c := a.dim
	if a.control(id, b) {
		c = a.blue
	}
	track := box{b.x, b.y + 10, 36, 20}
	fill, knob := a.thumb, a.fg
	if on {
		fill, knob = a.blue, a.bg
	}
	a.rounded(track, 10, fill)
	dot := box{track.x + 3, track.y + 3, 14, 14}
	if on {
		dot.x += 16
	}
	a.rounded(dot, 7, knob)
	a.text(b.x+46, b.y+25, label, c)
}

func (a *app) preview(b box) {
	a.rounded(b, 7, a.border)
	a.rounded(b.inset(1), 6, a.bg)
	old := a.clip
	a.clip.x, a.clip.w = b.x+12, b.w-24
	for i, line := range []string{"const greet = name => {", "    const message = \"Hello 🦆\"", "    if (name != null) print(message, name)", "}"} {
		y := b.y + 16 + i*a.lh
		baseline := y + (a.lh+a.prefs.FontSize)/2 - 2
		if i == 1 && a.prefs.HighlightLine {
			a.fill(b.x, y, b.w, a.lh, a.lineBG)
		}
		x := b.x + 20
		if a.prefs.LineNumbers {
			c := a.muted
			if i == 1 {
				c = a.fg
			}
			a.char(&a.code, rune('1'+i), x, baseline, c)
			x += a.cw + 18
		}
		if a.prefs.IndentGuides {
			a.drawGuides(x, y, 4, indentDepth([]byte(line), 4))
		}
		a.codeText([]byte(line), x, x, baseline, 4, syntax{}, true)
	}
	a.clip = old
}

func (a *app) fontMenu(field box) {
	s := a.settings
	above, below := field.y-bar-12, a.h-field.y-field.h-12
	n := min(8, len(s.fonts), max(1, max(above, below)/fontRow))
	b := box{field.x, field.y + field.h + 5, field.w, n * fontRow}
	if below < b.h {
		b.y = field.y - 5 - b.h
	}
	s.menu = b
	list := a.fontList()
	list.bound()
	a.rounded(b.inset(-2), 5, a.thumb)
	a.rounded(b, 4, a.top)
	current := s.currentFont(a.prefs.FontFile)
	old := a.clip
	a.clip = box{b.x, b.y, b.w - 8, b.h}
	a.shiftY = list.shift(a.scale)
	for i := list.index(bar - 1); i < len(s.fonts); i++ {
		r := box{b.x, b.y + i*fontRow - list.visualOffset(), b.w, fontRow}
		if r.y > b.y+b.h {
			break
		}
		c := a.fg
		if i == current {
			c = a.blue
		}
		if b.has(a.mx, a.my) && r.has(a.mx, a.my) || s.focus == fontFamily && i == s.fontIndex {
			a.fill(r.x, r.y, r.w, r.h, a.active)
		}
		a.text(r.x+12, r.y+20, s.fonts[i].name, c)
	}
	a.shiftY = scrollShift{}
	a.clip = old
	if y, h := list.thumb(); h > 0 {
		a.fill(b.x+b.w-6, b.y+y-bar, 4, h, a.muted)
	}
}
