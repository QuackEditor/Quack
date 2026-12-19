package main

import "time"

const (
	logoWidth       = 50
	backEnd         = logoWidth + 155
	fullSearchWidth = 210
)

func logoArea(height int) box { return box{0, 0, logoWidth, height} }

func (a *app) drawLogo() {
	topBar := a.barHeight()
	a.icon(iconDuck, logoWidth/2+1, topBar/2, duckYellow)
	a.icon(iconBeak, logoWidth/2+1, topBar/2, duckOrange)
	a.fill(logoWidth-1, 11, 1, topBar-22, a.border)
}

// Keep room for the query on narrow sidebars. Mouse selection and
// drawing must use the same text origin, including inputBox's inset.
func (a *app) searchBox() box {
	left := logoWidth + 34
	if a.Width < fullSearchWidth {
		left = logoWidth + 11
	}
	right := a.Width - 10
	if a.searchMode() {
		right = a.Width - 32
	}
	return box{left, 0, right - left, a.barHeight()}
}

func (a *app) clearBox() box {
	if !a.searchMode() {
		return box{}
	}
	return box{a.Width - 32, 0, 32 - splitGrab, a.barHeight()}
}

// While a popup owns clicks, the controls behind it should not highlight.
func (a *app) popupOpen() bool {
	if a.settings != nil {
		return a.settings.open
	}
	return a.treeMenu != nil || a.picker != nil || a.status.menu || a.naming != nil || a.dialog == "goto"
}

// SDL handles the draggable title regions before it delivers a mouse event.
func (a *app) setDragArea(area box) {
	if a.popupOpen() {
		area = box{}
	}
	a.win.setDragArea(area)
}

type barButton int

const (
	noButton barButton = iota
	saveButton
	saveAllButton
	settingsButton
	minimizeButton
	maximizeButton
	closeButton
	buttonCount
)

type barLayout struct {
	buttons [buttonCount]box
	drag    box
}

// Lay out actions from the right. Keep a grip even when the tabs overflow.
func layoutBar(width, sidebar, bar int, dirty, custom bool) (barLayout, int) {
	var b barLayout
	end := width
	add := func(id barButton, w int) {
		end -= w
		b.buttons[id] = box{end, 0, w, bar}
	}
	size := clamp((width-sidebar-188)/4, 28, 40)
	if custom {
		add(closeButton, size)
		add(maximizeButton, size)
		add(minimizeButton, size)
	}
	add(settingsButton, size)
	if dirty {
		add(saveAllButton, size)
		add(saveButton, size)
	}
	grip := 0
	if custom {
		grip = min(44, max(24, end-sidebar-96))
	}
	b.drag = box{end - grip, 0, grip, bar}
	return b, max(0, end-sidebar-grip)
}

func (b barLayout) hit(x, y int) barButton {
	for id, area := range b.buttons {
		if area.has(x, y) {
			return barButton(id)
		}
	}
	return noButton
}

func (a *app) drawButtons() {
	topBar := a.barHeight()
	hover := noButton
	for id, b := range a.strip.buttons {
		if b.w == 0 {
			continue
		}
		button := barButton(id)
		x := b.x + b.w/2
		color := a.dim
		over := a.tabRow.drag == nil && a.drag == "" && !a.popupOpen() && b.has(a.mx, a.my) && (!a.confirming() || button >= minimizeButton)
		save := button == saveButton || button == saveAllButton
		if save && over && a.focused && a.pressed == noButton {
			hover = button
		}
		if over {
			fill := a.hover
			color = a.fg
			if a.pressed == button {
				fill = a.active
			}
			if button == closeButton {
				fill, color = 0xc13e50, 0xffffff
				if a.pressed == button {
					fill = 0x9c3040
				}
			}
			if save {
				a.rounded(box{b.x + 2, topBar/2 - 14, b.w - 4, 28}, 5, fill)
			} else {
				a.fill(b.x, b.y, b.w, b.h, fill)
			}
		} else if button == settingsButton && a.settings != nil {
			color = a.blue
		}
		switch button {
		case saveButton:
			a.icon(iconSave, x, topBar/2, color)
		case saveAllButton:
			a.icon(iconSaveAll, x, topBar/2, color)
		case settingsButton:
			a.icon(iconGear, x, topBar/2, color)
		case minimizeButton:
			a.icon(iconMinimize, x, topBar/2, color)
		case maximizeButton:
			icon := iconMaximize
			if a.win.maximized() {
				icon = iconRestore
			}
			a.icon(icon, x, topBar/2, color)
		case closeButton:
			a.icon(iconClose, x, topBar/2, color)
		}
	}
	// Arm one repaint on entry. Moving within a button keeps its deadline.
	if hover != a.saveHover {
		a.saveHover, a.saveHintAt = hover, time.Time{}
		if hover != noButton {
			a.saveHintAt = time.Now().Add(400 * time.Millisecond)
		}
	}
}

func (a *app) drawSaveHint() {
	topBar := a.barHeight()
	if a.saveHover == noButton || !a.saveHintAt.IsZero() {
		return
	}
	label, shortcut := "Save", "Ctrl+S"
	if a.saveHover == saveAllButton {
		label, shortcut = "Save all", "Ctrl+Shift+S"
	}
	button := a.strip.buttons[a.saveHover]
	w := a.width(&a.small, label) + a.width(&a.small, shortcut) + 42
	x := min(button.x+button.w/2-w/2, a.w-w-8)
	a.panel(box{x, topBar + 4, w, 30}, 7)
	a.note(x+10, topBar+23, label, a.fg)
	a.keycap(x+w-8, topBar+19, shortcut, a.dim)
}

func (a *app) releaseButton(x, y int) {
	id := a.pressed
	a.pressed = noButton
	a.paint = true
	if id != a.strip.hit(x, y) {
		return
	}
	switch id {
	case settingsButton:
		a.toggleSettings()
	case minimizeButton:
		a.win.minimize()
	case maximizeButton:
		a.win.toggleMaximize()
	case closeButton:
		a.quit = true
	case saveButton, saveAllButton:
		a.saveFiles(id == saveAllButton)
	}
}
