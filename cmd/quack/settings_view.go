package main

import (
	"math"
	"strconv"
)

const fontRow = 30

func (a *app) control(id setting, b box) bool {
	s := a.settings
	s.controls = append(s.controls, settingControl{b, id})
	if !s.open && id == s.focus {
		if id == fontFamily || id == interfaceFamily || id == clearCaches || id == resetDefaults || id >= firstTheme {
			a.focusRing(b, 7)
		}
		return true
	}
	return !s.open && a.my >= a.barHeight() && b.has(a.mx, a.my)
}

func (a *app) settingsView() {
	topBar := a.barHeight()
	s := a.settings
	s.controls = s.controls[:0]
	a.fill(0, 0, a.w, a.h, a.pane)
	a.fill(0, 0, a.w, topBar, a.top)
	a.fill(0, topBar-1, a.w, 1, a.border)
	a.strip, _ = layoutBar(a.w, a.Width, topBar, false, a.frameStyle())
	back := a.backBox()
	backEnd := back.x + back.w
	right := a.strip.buttons[settingsButton].x
	a.strip.drag = box{backEnd, 0, right - backEnd, topBar}
	col := a.dim
	if a.settingsHit(a.mx, a.my) == backToEditor {
		col = a.blue
		if s.pressed == backToEditor {
			col = a.fg
		}
	}
	a.icon(iconBack, back.x+23, topBar/2, col)
	a.text(back.x+42, topBar/2+5, "Back to editor", col)
	a.drawButtons()

	w := min(810, a.w-48)
	x := (a.w - w) / 2
	previewH := 4*a.lh + 32
	columns := 2
	if w < 540 {
		columns = 1
	}
	type option struct {
		id    setting
		label string
		on    bool
	}
	editor := []option{
		{showNumbers, "Line numbers", a.prefs.LineNumbers},
		{showCurrent, "Highlight current line", a.prefs.HighlightLine},
		{fontLigatures, "Code ligatures", a.prefs.FontLigatures},
		{wordWrapSetting, "Word wrap", a.prefs.WordWrap},
		{indentGuides, "Indent guides", a.prefs.IndentGuides},
		{smoothCaretBlink, "Smooth caret blinking", a.prefs.SmoothCaretBlink},
	}
	tools := []option{
		{enableLSP, "Language servers (LSP)", a.prefs.EnableLSP},
		{semanticHighlighting, "Semantic highlighting", a.prefs.SemanticHighlighting},
	}
	scrolling := []option{
		{bounceEdges, "Overscroll bounce", a.prefs.OverscrollBounce},
		{scrollPastEnd, "Scroll past last line", a.prefs.ScrollPastEnd},
	}
	const sectionH, toggleH = 50, 44
	// A toggle and the value it controls share a row when they fit.
	pairH := 2 * toggleH / columns
	toggleRows := (len(editor) + len(tools) + len(scrolling)) / columns
	avatarH := 68
	if w < 580 {
		avatarH += 30
	}
	s.height = 458 + previewH + 3*sectionH + toggleRows*toggleH + 2*pairH + avatarH + 2*68 + 24
	if a.cadence.discrete {
		s.height += 68
	} else if s.focus >= powerSlider && s.focus <= powerUp {
		s.focus = 0
	}
	if a.win != nil && a.win.touchpadSource != "" {
		s.height += 22
	}
	view := a.pageScroll()
	a.setDragArea(a.strip.drag)
	view.bound()
	a.shiftY = view.shift(a.scale)
	y := view.origin()
	a.clip = box{0, topBar, a.w, a.h - topBar}
	a.label(&a.heading, x, y+51, "Settings", a.fg)
	action := func(id setting, left int, label string) {
		r := box{left, y + 25, 124, 34}
		a.buttonFace(r, 7, a.buttonBase(a.control(id, r)), s.pressed == id)
		a.text(r.x+(r.w-a.width(&a.ui, label))/2, r.y+22, label, a.fg)
	}
	label := "Clear caches"
	if a.clearingCaches != nil {
		label = "Clearing…"
	} else if s.cachesCleared {
		label = "Caches cleared"
	}
	action(clearCaches, x+w-260, label)
	action(resetDefaults, x+w-124, "Reset defaults")
	problem := s.problem
	if s.cacheProblem != "" {
		problem = s.cacheProblem
	}
	if problem != "" {
		a.badge(x+11, y+71, 11, iconWarning, a.red)
		a.note(x+29, y+76, a.fitName(&a.small, problem, w-29), a.red)
	}
	a.label(&a.strong, x, y+98, "Color theme", a.fg)
	gap := 12
	if w < 580 {
		gap = 8
	}
	for i := range themes {
		left := x + i*(w+gap)/len(themes)
		right := x + (i+1)*(w+gap)/len(themes) - gap
		a.themeTile(i, box{left, y + 111, right - left, 103})
	}
	a.label(&a.strong, x, y+259, "Keyboard mode", a.fg)
	bw := min(128, (w-128-2*gap)/3)
	for i, name := range keyboardModes {
		id := firstKeyboard + setting(i)
		b := box{x + w - 3*bw - 2*gap + i*(bw+gap), y + 235, bw, 38}
		bg, fg := a.buttonBase(a.control(id, b)), a.fg
		if name == a.prefs.KeyboardMode {
			bg, fg = a.blue, a.bg
		}
		a.buttonFace(b, 7, bg, s.pressed == id)
		a.iconLabel(b, keyboardModeIcons[name], name, fg)
	}
	y += 58
	stepW := clamp(w/4, 132, 180)
	field := box{x, y + 264, w - 2*(stepW+gap), 38}
	menu := field
	family := func(id setting, label, name string) {
		a.text(field.x, field.y-13, label, a.fg)
		over := a.control(id, field)
		if s.open && s.family == id {
			a.well(field, 7, a.blue, true)
			menu = field
		} else {
			a.buttonFace(field, 7, a.buttonBase(over), s.pressed == id)
		}
		if name == "" {
			name = "Default"
		}
		a.text(field.x+12, field.y+24, a.fitName(&a.ui, name, field.w-42), a.fg)
		a.icon(iconDown, field.x+field.w-18, field.y+19, a.dim)
	}
	family(interfaceFamily, "Interface font", a.sansName)
	step := box{field.x + field.w + gap, field.y, stepW, 38}
	size := a.prefs.InterfaceSize
	a.stepper(step, interfaceDown, "Interface size", strconv.Itoa(size)+" px", size > 10, size < 36)
	step.x += stepW + gap
	a.scaleStepper(step)
	step.x -= stepW + gap
	y += 76
	field.y += 76
	step.y += 76
	family(fontFamily, "Code font", a.monoName)
	a.stepper(step, sizeDown, "Code size", strconv.Itoa(a.prefs.FontSize)+" px", a.prefs.FontSize > 10, a.prefs.FontSize < 36)
	step.x += stepW + gap
	a.stepper(step, heightDown, "Line height", strconv.Itoa(a.prefs.LineHeight)+"%", a.prefs.LineHeight > 120, a.prefs.LineHeight < 200)

	preview := box{x, y + 324, w, previewH}
	a.preview(preview)
	nextY := preview.y + preview.h
	section := func(label string, items []option) {
		a.fill(x, nextY+10, w, 1, a.border)
		a.label(&a.strong, x, nextY+38, label, a.fg)
		nextY += sectionH
		for i, item := range items {
			b := box{x + i%columns*(w/columns), nextY + i/columns*toggleH, w / columns, 40}
			if item.id == semanticHighlighting && !a.prefs.EnableLSP {
				a.inactiveToggle(b, item.label, item.on)
			} else {
				a.toggleRow(b, item.id, item.label, item.on)
			}
		}
		nextY += (len(items) + columns - 1) / columns * toggleH
	}
	paired := func(id, less setting, label, detail, value string, on, lower, higher bool) {
		a.toggleRow(box{x, nextY, w / columns, 40}, id, label, on)
		b := box{x + w - 136, nextY + 1, 136, 38}
		left := max(x+w/2, b.x-16-a.width(&a.ui, detail))
		if columns == 1 {
			b.y += toggleH
			left = x + 46
		}
		color := a.fg
		if !on {
			color = a.muted
		}
		a.text(left, b.y+24, detail, color)
		a.stepper(b, less, "", value, on && lower, on && higher)
		nextY += pairH
	}
	section("Editor", editor)
	mw := a.prefs.MinimapWidth
	paired(showMinimap, mapNarrower, "Minimap", "Minimap width", strconv.Itoa(mw)+" px", a.prefs.Minimap, mw > minMapWidth, mw < maxMapWidth)
	section("Project tools", tools)
	minutes := a.prefs.FetchMinutes
	paired(autoFetchSetting, fetchLess, "Git auto-fetch", "Fetch interval", strconv.Itoa(minutes)+" min", a.prefs.AutoFetch, minutes > 1, minutes < 120)
	widthY := nextY + 4
	a.text(x, widthY+24, "Git avatars", a.fg)
	buttonY := widthY + avatarH - 68
	avatarW := min(170, (w-2*gap)/3)
	if buttonY == widthY {
		avatarW = min(170, (w-110-2*gap)/3)
	}
	for i, mode := range avatarModes {
		b := box{x + w - 3*avatarW - 2*gap + i*(avatarW+gap), buttonY, avatarW, 38}
		id := firstAvatar + setting(i)
		bg, fg := a.buttonBase(a.control(id, b)), a.fg
		if mode == a.prefs.GitAvatars {
			bg, fg = a.blue, a.bg
		}
		a.buttonFace(b, 7, bg, s.pressed == id)
		label := a.fitName(&a.ui, mode, b.w-8)
		a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+24, label, fg)
	}
	a.note(x, buttonY+56, a.fitName(&a.small, "Remote avatars use GitHub and send email hashes to Gravatar.", w), a.dim)
	nextY += avatarH
	section("Scrolling", scrolling)
	row := box{x, nextY, w, 38}
	a.scrollSlider(row, speedSlider, "Scroll speed", "0 = instant, one line per step    ·    1 = normal    ·    2 = double")
	row.y += 68
	a.scrollSlider(row, smoothSlider, "Smooth factor", "Higher values reach the target faster. At 1, scrolling is immediate.")
	if a.cadence.discrete {
		row.y += 68
		a.scrollSlider(row, powerSlider, "Adaptive power", "Higher values slow gentle swipes and boost fast ones. 0 = fixed speed.")
	}
	if a.win != nil && a.win.touchpadSource != "" {
		a.note(x, row.y+78, a.win.scrollInfo(a.cadence), a.dim)
	}
	a.shiftY = scrollShift{}
	track := box{a.w - scrollW, topBar, scrollW, view.height}
	a.drawScrollbar(view, a.w, a.drag == "settings" || !s.open && track.has(a.mx, a.my))
	if s.open {
		a.fontMenu(menu)
	}
	a.full()
}

func (a *app) scrollSlider(b box, id setting, label, hint string) {
	s := a.settings
	control := a.prefs.scrollControl(id)
	value := *control.value
	if s.pressed == id {
		value = s.dragFactor
	}
	c := a.blue
	a.text(b.x, b.y+24, label, a.fg)
	a.note(b.x, b.y+56, hint, a.dim)
	steps := box{b.x + b.w - 136, b.y, 136, b.h}
	track := box{b.x + 152, b.y, steps.x - b.x - 180, b.h}
	s.factorTrack = track
	active := a.control(id, box{track.x - 10, b.y, track.w + 20, b.h})
	v := (value - control.low) / (control.high - control.low)
	if id == speedSlider {
		v = value / 2
		if value > 1 {
			v = (1 + (value-1)/(maxScrollSpeed-1)) / 2
		}
	}
	x := track.x + int(math.Round(v*float64(track.w)))
	y := b.y + b.h/2
	a.well(box{track.x, y - 3, track.w, 6}, 3, a.thumb, false)
	a.rounded(box{track.x, y - 2, x - track.x, 4}, 2, c)
	if active || s.pressed == id {
		a.rounded(box{x - 12, y - 12, 24, 24}, 12, c.opacity(75))
	}
	a.buttonFace(box{x - 9, y - 9, 18, 18}, 9, c, s.pressed == id)
	a.stepper(steps, id+1, "", strconv.FormatFloat(value, 'f', 2, 64), value > control.low, value < control.high)
}

func (a *app) themeTile(i int, b box) {
	t := &themes[i]
	selected := a.prefs.Theme == t.name
	edge, n := a.border, 1
	id := firstTheme + setting(i)
	if a.control(id, b) {
		edge = a.dim
	}
	if selected {
		edge, n = a.blue, 2
		a.rounded(b.inset(-3), 12, edge.opacity(38))
	}
	if a.settings.pressed == id {
		b.y++
	} else {
		a.rounded(box{b.x, b.y + 2, b.w, b.h}, 9, ink(0).opacity(70))
	}
	a.rounded(b, 9, edge)
	a.rounded(b.inset(n), 9-n, t.bg)
	a.light(b.inset(n), 9-n, t.blue.opacity(45))
	// A miniature code sample uses each theme's own syntax colors.
	unit := (b.w - 26) / 25
	x, y := b.x+13, b.y+12
	for j, c := range []ink{t.purple, t.function, t.green, t.teal, t.gold} {
		offset := 0
		if j > 0 && j < 4 {
			offset = 3 * unit
		}
		w := []int{6, 9, 5, 8, 7}[j] * unit
		a.rounded(box{x + offset, y + j*10, w, 4}, 2, c)
		a.rounded(box{x + offset + w + 4, y + j*10, []int{11, 5, 10, 4, 0}[j] * unit, 4}, 2, []ink{t.function, t.gold, t.dim, t.green, t.fg}[j])
	}
	a.rounded(box{b.x + n, b.y + 66, b.w - 2*n, b.h - 66 - n}, 7, t.pane)
	a.fill(b.x+n, b.y+66, b.w-2*n, 8, t.pane)
	a.fill(b.x+n, b.y+66, b.w-2*n, 1, t.border)
	if selected {
		a.buttonFace(box{b.x + b.w - 29, b.y + 73, 21, 21}, 10, t.blue, false)
		a.icon(iconCheck, b.x+b.w-19, b.y+83, t.bg)
	}
	if b.w < 132 {
		a.note(b.x+9, b.y+88, t.name, t.fg)
	} else {
		a.text(b.x+13, b.y+89, t.name, t.fg)
	}
}

func (a *app) stepper(b box, id setting, label, value string, lower, higher bool) {
	a.text(b.x, b.y-13, label, a.fg)
	a.well(b, 7, a.border, false)
	for i, icon := range []symbol{iconMinus, iconPlus} {
		k := box{b.x + i*(b.w-36), b.y, 36, b.h}
		on := (lower || higher) && a.control(id+setting(i), k)
		c := a.fg
		if i == 0 && !lower || i == 1 && !higher {
			c = a.thumb
		} else {
			a.buttonFace(k.inset(3), 5, a.buttonBase(on), a.settings.pressed == id+setting(i))
			if on {
				c = a.blue
			}
		}
		a.icon(icon, k.x+18, b.y+19, c)
	}
	color := a.fg
	if !lower && !higher {
		color = a.muted
	}
	a.text(b.x+(b.w-a.width(&a.ui, value))/2, b.y+24, value, color)
}

// The next step, and whether the window can use it.
func (a *app) nextScale(up bool) (int, bool) {
	if a.win == nil || scaleOverride() > 0 {
		return a.prefs.Scale, false
	}
	s, now := a.settings, a.win.layoutScale.percent()
	if s.autoScale == 0 {
		s.autoScale = a.win.autoScale()
	}
	from := a.prefs.Scale
	if from > 0 {
		from = now // smaller than the setting when the display is
	}
	next := stepScale(from, s.autoScale, up)
	if next == 0 {
		return 0, true
	}
	want := scale(next) / 100
	return next, next != now && (!up || want.fit(a.win.displayArea()) == want)
}

func (a *app) scaleStepper(b box) {
	value := "Auto"
	if v := scaleOverride(); v > 0 {
		value = strconv.Itoa(scale(v).percent()) + "%"
	} else if a.prefs.Scale > 0 && a.win != nil {
		value = strconv.Itoa(a.win.layoutScale.percent()) + "%"
	}
	_, lower := a.nextScale(false)
	_, higher := a.nextScale(true)
	a.stepper(b, scaleDown, "Scale", value, lower, higher)
}

func (a *app) toggleRow(b box, id setting, label string, on bool) {
	c := a.fg
	over := a.control(id, b)
	if over {
		c = a.blue
	}
	track := box{b.x, b.y + 10, 36, 20}
	a.toggleSwitch(track, on, over, a.settings.pressed == id)
	a.text(b.x+46, b.y+25, label, c)
}

// Semantic highlighting comes from a language server. Without one, show
// what it needs. The knob keeps the saved choice.
func (a *app) inactiveToggle(b box, label string, on bool) {
	a.switchFace(box{b.x, b.y + 10, 36, 20}, on, false, a.border, a.muted)
	x := a.text(b.x+46, b.y+25, label, a.dim) + 12
	hints := []string{"Requires LSP"}
	if on {
		hints = []string{"Saved on · LSP off", "Requires LSP"}
	}
	for _, hint := range hints {
		if x+a.width(&a.small, hint) < b.x+b.w {
			a.note(x, b.y+24, hint, a.muted)
			return
		}
	}
}

func (a *app) toggleSwitch(track box, on, over, pressed bool) {
	fill, knob := a.thumb, a.fg
	if on {
		fill, knob = a.blue, a.bg
	}
	if over {
		a.rounded(track.inset(-2), 12, a.blue.opacity(53))
	}
	a.switchFace(track, on, pressed, fill, knob)
}

func (a *app) switchFace(track box, on, pressed bool, fill, knob ink) {
	a.rounded(track, 10, fill)
	a.light(track, 10, ink(0).opacity(95))
	dot := box{track.x + 2, track.y + 2, 16, 16}
	if on {
		dot.x += 16
	}
	a.buttonFace(dot, 8, knob, pressed)
}

func (a *app) preview(b box) {
	a.rounded(b, 8, a.border)
	a.rounded(b.inset(1), 7, a.bg)
	a.light(box{b.x + 1, b.y + 1, b.w - 2, 15}, 7, ink(0).opacity(45))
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
		a.codeText([]byte(line), x, x, baseline, 4, syntax{kind: jsCode}, true)
	}
	a.clip = old
}

func (a *app) fontMenu(field box) {
	topBar := a.barHeight()
	s := a.settings
	above, below := field.y-topBar-12, a.h-field.y-field.h-12
	n := min(8, len(s.fonts), max(1, max(above, below)/fontRow))
	b := box{field.x, field.y + field.h + 5, field.w, n * fontRow}
	if below < b.h {
		b.y = field.y - 5 - b.h
	}
	s.menu = b
	list := a.fontList()
	list.bound()
	a.panel(b.inset(-4), 9)
	current := s.currentFont(*a.prefs.fontPath(s.family))
	old := a.clip
	a.clip = b
	if list.limit() > 0 {
		a.clip.w -= scrollW
	}
	a.shiftY = list.shift(a.scale)
	for i := list.index(b.y - 1); i < len(s.fonts); i++ {
		r := box{b.x, list.origin() + i*fontRow, a.clip.w, fontRow}
		if r.y > b.y+b.h {
			break
		}
		c := a.fg
		if i == current {
			c = a.blue
		}
		row := box{r.x + 1, r.y, r.w - 2, r.h}
		keyboard := s.focus == fontFamily && i == s.fontIndex
		if keyboard || row.has(a.mx, a.my) && b.has(a.mx, a.my) {
			a.menuHighlight(row, a.blue, keyboard, s.pressed == firstFont+setting(i))
		}
		if i == current {
			a.icon(iconCheck, r.x+17, r.y+15, c)
		}
		a.text(r.x+33, r.y+20, a.fitName(&a.ui, s.fonts[i].name, r.w-50), c)
	}
	a.shiftY = scrollShift{}
	a.clip = old
	a.drawScrollbar(list, b.x+b.w, a.drag == "fonts" || b.has(a.mx, a.my) && a.mx >= b.x+b.w-scrollW)
}
