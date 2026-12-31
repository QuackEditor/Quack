package main

import (
	"fmt"
	"math"
	"strconv"
)

const fontRow = keyRow

func (a *app) control(id setting, b box) bool {
	s := a.settings
	s.controls = append(s.controls, settingControl{b, id})
	if !s.open && id == s.focus {
		if id == fontFamily || id == interfaceFamily || id == themeFamily || id == clearCaches || id >= firstTheme && id != preferenceFilter && id != shortcutFilter && id != extensionFilter && id < firstShortcut {
			a.focusRing(b, actionRadius)
		}
		return true
	}
	return !s.open && a.picker == nil && a.my >= a.barHeight() && b.has(a.mx, a.my) && (id < firstShortcut || a.my >= s.keys.listTop)
}

const (
	settingsTop = 22
	warningH    = 34
	settingsEnd = 18
)

// Only the centered content scrolls. Its left edge and width are shared by
// measurement, painting and hit testing.
type settingsColumn struct {
	x, y, w int
}

func (c settingsColumn) gap() int {
	if c.w < 580 {
		return 8
	}
	return 12
}

func (a *app) settingsView() {
	s := a.settings
	// Wheel scrolling can move another row under a stationary pointer.
	if s.previewHover != 0 || s.logoHover != 0 {
		a.hoverAppearance(a.settingsHit(a.mx, a.my))
	}
	a.previewFont()
	topBar := a.barHeight()
	s.controls = s.controls[:0]
	s.values = s.values[:0]
	a.fill(0, 0, a.w, a.h, a.pane)
	a.fill(0, 0, a.w, topBar, a.top)
	a.bottomLine(0, topBar, a.w, a.border)
	var end int
	if a.settingsWindow() {
		a.strip = barLayout{}
		end = a.w
		switch a.frameStyle() {
		case customFrame:
			end -= 44
			a.strip.buttons[closeButton] = box{end, 0, 44, topBar}
		case macFrame:
			end -= logoWidth
		}
		a.strip.drag.x = end - 44
	} else {
		a.strip, _ = layoutTitleActions(a.w, a.Width, topBar, false, a.frameStyle(), false)
		end = a.strip.buttons[settingsButton].x
	}
	a.layoutSettingsTabs()
	left := s.tabs.view.x + s.tabs.view.w
	a.strip.drag = box{left, 0, end - left, topBar}
	if !a.settingsWindow() {
		col := a.dim
		if a.settingsHit(a.mx, a.my) == backToEditor {
			col = a.blue
			if s.pressed == backToEditor {
				col = a.fg
			}
		}
		back := a.backBox()
		a.icon(iconBack, back.x+23, topBar/2, col)
		if !s.tabs.narrow {
			label := "Back to editor"
			if a.welcome != nil {
				label = "Back to start"
			}
			a.text(back.x+42, topBar/2+5, label, col)
		}
	}
	a.drawSettingsTabs()
	a.drawButtons()

	w := min(810, a.w-48)
	c := settingsColumn{x: (a.w - w) / 2, w: w}
	s.height = s.top() + settingsEnd
	switch s.group {
	case preferencesSettings:
		c = a.preferenceNavigation()
		a.preferenceRows()
		s.height += a.layoutPreferences(c, false)
	case shortcutSettings:
		s.height += a.shortcutsHeight(c)
	case extensionsSettings:
		s.height += a.extensionsHeight(c)
	}
	if !a.cadence.discrete && s.focus >= powerSlider && s.focus <= powerUp {
		s.focus = 0
	}
	view := a.pageScroll()
	a.setDragArea(a.strip.drag)
	view.bound()
	a.shiftY = view.shift(a.scale)
	c.y = view.origin()
	a.clip = box{0, view.header, a.w, view.height}
	a.settingsWarning(c)
	c.y += s.top()
	switch s.group {
	case preferencesSettings:
		a.layoutPreferences(c, true)
	case shortcutSettings:
		a.shortcutSettings(c)
	case extensionsSettings:
		a.extensionSettings(c)
	}
	a.shiftY = scrollShift{}
	track := box{a.w - scrollW, view.header, scrollW, view.height}
	a.drawScrollbar(view, a.w, a.drag == "settings" || !s.open && track.has(a.mx, a.my))
	if s.open {
		a.fontMenu(s.preferences.menu)
	}
	a.full()
}

// A failed save or cleanup shows above every group.
func (s *settingsPage) warning() string {
	if s.cacheProblem != "" {
		return s.cacheProblem
	}
	return s.problem
}

func (s *settingsPage) top() int {
	if s.warning() != "" {
		return settingsTop + warningH
	}
	return settingsTop
}

func (a *app) settingsWarning(c settingsColumn) {
	if problem := a.settings.warning(); problem != "" {
		a.badge(c.x+11, c.y+settingsTop+7, 11, iconWarning, a.red)
		a.note(c.x+29, c.y+settingsTop+12, a.fitName(&a.small, problem, c.w-29), a.red)
	}
}

func (a *app) settingsSlider(b box, id setting) {
	s := a.settings
	control := a.prefs.sliderControl(id)
	value := a.sliderValue(control)
	if s.pressed == id {
		value = s.dragFactor
	}
	c := a.blue
	steps := box{b.x + b.w - stepWidth, b.y, stepWidth, b.h}
	track := box{b.x + 10, b.y, steps.x - b.x - 30, b.h}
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
	a.accentFace(box{x - 9, y - 9, 18, 18}, 9, c, s.pressed == id)
	labelValue := strconv.FormatFloat(value, 'f', 2, 64)
	switch id {
	case slantSlider:
		labelValue = strconv.Itoa(int(value)) + "°"
	case curveSlider:
		labelValue = strconv.Itoa(int(value)) + "%"
	}
	a.stepper(steps, id+1, labelValue, value > control.low, value < control.high)
}

func (a *app) logoColors(c settingsColumn) {
	var choices [len(logoAccents)]int
	n := 0
	for i := range logoAccents {
		if a.logoChoice(i) == i {
			choices[n] = i
			n++
		}
	}
	selected := a.logoChoice(logoColorIndex(a.prefs.LogoColor))
	shown := selected
	step := min(60, (c.w-156)/n)
	duck := iconDuck
	if step < 48 {
		duck = iconMacDuck
	}
	for j, i := range choices[:n] {
		b := box{c.x + c.w - (n-j)*step + 8, c.y, step - 8, 44}
		id := firstLogoColor + setting(i)
		over := a.control(id, b)
		if over {
			shown = i
		}
		if i == selected {
			a.bordered(b, 8, 2, a.blue, a.active)
		} else if over {
			a.rounded(b, 8, a.hover)
		}
		a.coloredLogo(duck, b.x+b.w/2, b.y+b.h/2, i)
	}
	label := logoAccents[shown].label
	if shown != 0 {
		// Theme packs can map a named role to a completely different hue.
		if a.prefs.Pack.ID != "" {
			label = "Theme accent"
		}
		label += fmt.Sprintf("  ·  #%06X", a.syntaxColors()[logoAccents[shown].syntax])
	}
	a.text(c.x, c.y+15, "Logo color", a.fg)
	a.note(c.x, c.y+35, a.fitName(&a.small, label, c.w-n*step), a.dim)
}

func (a *app) stepper(b box, id setting, value string, lower, higher bool) {
	a.well(b, actionRadius, a.border, false)
	const buttonW = 33
	for i, icon := range []symbol{iconMinus, iconPlus} {
		k := box{b.x + i*(b.w-buttonW), b.y, buttonW, b.h}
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
		a.icon(icon, k.x+buttonW/2, b.y+b.h/2, c)
	}
	color := a.fg
	if !lower && !higher {
		color = a.muted
	} else {
		center := box{b.x + buttonW, b.y, b.w - 2*buttonW, b.h}
		a.settings.values = append(a.settings.values, settingControl{center, id})
	}
	a.textIn(b, value, color)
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
	a.stepper(b, scaleDown, value, lower, higher)
}

func (a *app) toggleSwitch(track box, on, over, pressed bool) {
	fill, knob := a.thumb, a.fg
	if on {
		fill, knob = a.blue, a.bg
	}
	if over {
		a.halo(track, 10, 2, a.blue.opacity(53))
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

func (a *app) pickerSearch(field box) {
	s := a.settings
	mid := field.y + field.h/2
	a.icon(iconSearch, field.x+19, mid, a.dim)
	hint := strconv.Itoa(len(s.fonts))
	placeholder := "Search fonts…"
	const keys = "     ↑↓ Preview     Enter Apply     Esc Cancel"
	if s.searchingThemes() {
		placeholder = "Search themes…"
	}
	if field.w-a.width(&a.small, hint+keys) >= 240 {
		hint += keys
	}
	right := a.noteRight(field.x+field.w-14, mid+4, hint, a.dim)
	s.keys.filterBox = box{field.x + 36, field.y + 3, right - field.x - 50, field.h - 6}
	a.inputBox(&s.keys.filter, s.keys.filterBox, placeholder, true)
}

func (a *app) fontMenu(field box) {
	topBar := a.settingsTop()
	s := a.settings
	above, below := field.y-topBar-12, a.h-field.y-field.h-12
	// Prefer a shorter menu below the field to keep the preview visible.
	room := below
	if below < 3*fontRow {
		room = max(above, below)
	}
	n := max(1, min(8, len(s.fonts), room/fontRow))
	b := box{field.x, field.y + field.h + 5, field.w, n * fontRow}
	if below < b.h {
		b.y = field.y - 5 - b.h
	}
	s.menu = b
	list := a.fontList()
	list.bound()
	a.panel(b.inset(-4), 9)
	if len(s.fonts) == 0 {
		message := "No matching fonts"
		if s.searchingThemes() {
			message = "No matching themes"
		}
		a.text(b.x+14, b.y+fontRow/2+5, message, a.dim)
		return
	}
	current := s.currentFont(s.selectedPath(&a.prefs))
	old := a.clip
	a.clip = b
	if list.limit() > 0 {
		a.clip.w -= scrollW
	}
	a.shiftY = list.shift(a.scale)
	highlight := s.previewIndex()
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
		if i == highlight {
			a.menuHighlight(row, a.blue, true, s.pressed == firstFont+setting(i))
		}
		if i == current {
			a.icon(iconCheck, r.x+17, r.y+r.h/2, c)
		}
		a.text(r.x+33, r.y+r.h/2+5, a.fitName(&a.ui, s.fonts[i].name, r.w-50), c)
	}
	a.shiftY = scrollShift{}
	a.clip = old
	a.drawScrollbar(list, b.x+b.w, a.drag == "fonts" || b.has(a.mx, a.my) && a.mx >= b.x+b.w-scrollW)
}
