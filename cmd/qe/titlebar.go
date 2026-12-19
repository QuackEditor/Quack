package main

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
	compact := width-sidebar < 410
	size := clamp((width-sidebar-188)/4, 28, 40)
	if custom {
		add(closeButton, size)
		add(maximizeButton, size)
		add(minimizeButton, size)
	}
	add(settingsButton, size)
	if dirty {
		if compact {
			add(saveAllButton, 58)
			add(saveButton, 42)
		} else {
			add(saveAllButton, 76)
			add(saveButton, 56)
		}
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
	for id, b := range a.strip.buttons {
		if b.w == 0 {
			continue
		}
		button := barButton(id)
		x := b.x + b.w/2
		color := a.dim
		over := a.tabRow.drag == nil && b.has(a.mx, a.my) && (!a.confirming() || button >= minimizeButton)
		face := box{b.x + 2, 6, b.w - 4, bar - 12}
		if button == saveButton || button == saveAllButton || over {
			base := a.buttonBase(over)
			color = a.fg
			if button == saveAllButton {
				base, color = a.bg.mix(a.blue, 46), a.blue
				if over {
					base, color = a.blue, a.bg
				}
			} else if button == closeButton {
				base, color = a.red, a.bg
			}
			a.buttonFace(face, 7, base, over && a.pressed == button)
		} else if button == settingsButton && a.settings != nil {
			color = a.blue
			a.highlight(face, 7, a.blue)
		}
		switch button {
		case settingsButton:
			a.icon(iconGear, x, bar/2, color)
		case saveButton, saveAllButton:
			label := "Save"
			if button == saveAllButton {
				label = "Save all"
			}
			if b.w == 42 || b.w == 58 {
				a.note(x-a.width(&a.small, label)/2, 25, label, color)
			} else {
				a.text(x-a.width(&a.ui, label)/2, 26, label, color)
			}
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
