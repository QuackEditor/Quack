package main

import "time"

const (
	logoWidth       = 50
	backEnd         = logoWidth + 155
	fullSearchWidth = 210
)

var logoArea = box{0, 0, logoWidth, bar}

func (a *app) drawLogo() {
	a.icon(iconDuck, logoWidth/2+1, bar/2, duckYellow)
	a.icon(iconBeak, logoWidth/2+1, bar/2, duckOrange)
	a.fill(logoWidth-1, 11, 1, bar-22, a.border)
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
	return box{left, 0, right - left, bar}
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
func layoutBar(width, sidebar int, dirty, custom bool) (barLayout, int) {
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
		add(saveAllButton, 34)
		add(saveButton, 34)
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
	hover := noButton
	for id, b := range a.strip.buttons {
		if b.w == 0 {
			continue
		}
		button := barButton(id)
		x := b.x + b.w/2
		color := a.dim
		over := a.tabRow.drag == nil && b.has(a.mx, a.my) && (!a.confirming() || button >= minimizeButton)
		face := box{b.x + 2, 7, b.w - 4, bar - 14}
		if button == saveButton || button == saveAllButton {
			over = over && a.drag == "" && a.picker == nil && a.treeMenu == nil && !a.status.menu
			if over && a.focused && a.pressed == noButton {
				hover = button
			}
			a.drawSaveButton(button, face, over)
			continue
		}
		if over {
			fill := a.hover
			color = a.fg
			if a.pressed == button {
				fill = a.active
			}
			if button == closeButton {
				fill, color = a.red.opacity(36), a.red
				if a.pressed == button {
					fill = a.red.opacity(65)
				}
			}
			a.rounded(face, 5, fill)
		}
		if button == settingsButton && a.settings != nil {
			color = a.blue
		}
		switch button {
		case settingsButton:
			a.icon(iconGear, x, bar/2, color)
		case minimizeButton:
			a.icon(iconMinimize, x, bar/2, color)
		case maximizeButton:
			icon := iconMaximize
			if a.win.maximized() {
				icon = iconRestore
			}
			a.icon(icon, x, bar/2, color)
		case closeButton:
			a.icon(iconClose, x, bar/2, color)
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

func (a *app) drawSaveButton(id barButton, b box, over bool) {
	icon, base, color := iconSave, a.buttonBase(over), a.fg
	if id == saveAllButton {
		icon, base, color = iconSaveAll, a.bg.mix(a.blue, 40), a.blue
		if over {
			base, color = a.blue, a.bg
		}
	} else if !a.current().dirty() {
		base, color, over = a.top, a.muted, false
	}
	a.buttonFace(b, 6, base, over && a.pressed == id)
	a.icon(icon, b.x+b.w/2, b.y+b.h/2, color)
}

func (a *app) drawSaveHint() {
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
	a.panel(box{x, bar + 4, w, 30}, 7)
	a.note(x+10, bar+23, label, a.fg)
	a.keycap(x+w-8, bar+19, shortcut, a.dim)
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
