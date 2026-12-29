package main

import (
	"fmt"
	"hash/crc32"
	"path"
	"slices"
)

// Interpolate between neighboring hues, including the last and first.
func rainbow(stops []ink, step, count int) ink {
	at := step * len(stops)
	i := at / count
	return stops[i].mix(stops[(i+1)%len(stops)], uint8(at%count*255/count))
}

// The yellow and green stops need less intensity than blue and violet
// to keep similar contrast with light text around the entire wheel.
var projectHues = [...]ink{0x942f42, 0x904321, 0x735714, 0x49631d, 0x22643c, 0x156353,
	0x125e6c, 0x235388, 0x414396, 0x633995, 0x81337b, 0x922c5b}

func projectColor(name string) ink {
	return rainbow(projectHues[:], int(crc32.ChecksumIEEE([]byte(name))%360), 360)
}

type statusPalette struct {
	root      string
	automatic ink
	theme     *palette
	colors    palette
}

// Keep the chosen background exact. Bring each accent toward the more
// legible of black and white only as far as needed, including on hover.
func readableStatus(theme *palette, bg ink) palette {
	text, opposite := ink(0xffffff), ink(0)
	if contrast(bg, opposite) > contrast(bg, text) {
		text, opposite = opposite, text
	}
	p := *theme
	p.top, p.fg, p.bg = bg, text, opposite
	p.border = bg.mix(text, 60)
	p.hover = bg.mix(text, 32)
	if contrast(p.hover, text) < 6 {
		p.hover = bg.mix(opposite, 52)
	}
	readable := func(c ink) ink {
		for amount := 0; amount < 255; amount += 16 {
			v := c.mix(text, uint8(amount))
			if contrast(bg, v) >= 4.5 && contrast(p.hover, v) >= 4.5 {
				return v
			}
		}
		return text
	}
	p.dim = readable(bg.mix(text, 190))
	p.muted = p.dim
	for _, c := range []*ink{&p.blue, &p.teal, &p.purple, &p.green, &p.gold, &p.red, &p.gitNew, &p.gitChanged} {
		*c = readable(*c)
	}
	return p
}

func (a *app) statusPalette() *palette {
	cache := &a.statusColors
	var bg ink
	choice := a.colorChoice()
	switch {
	case choice > 0 && choice < colorDefault:
		bg = statusSwatches[choice-1]
	case a.prefs.AutoStatusColor:
		if cache.root != a.root || cache.automatic == 0 {
			name := a.title()
			if a.remote != nil {
				name = path.Base(a.remote.root)
			}
			cache.root, cache.automatic = a.root, projectColor(name)
		}
		bg = cache.automatic
	case a.StatusColor != nil && choice != colorDefault:
		bg = *a.StatusColor & 0xffffff
	default:
		return a.palette
	}
	if cache.theme != a.palette || cache.colors.top != bg {
		cache.theme, cache.colors = a.palette, readableStatus(a.palette, bg)
	}
	return &cache.colors
}

const (
	colorColumns = 18
	colorRows    = 9
	colorCell    = 14
	colorDefault = colorColumns*colorRows + 1
	colorGrid    = 1
	colorReset   = 2
	colorMode    = 3
)

var statusSwatches = func() [colorColumns * colorRows]ink {
	var colors [colorColumns * colorRows]ink
	for x := range colorColumns {
		hue := rainbow([]ink{0xff0000, 0xffff00, 0x00ff00, 0x00ffff, 0x0000ff, 0xff00ff}, x, colorColumns)
		muted := rainbow(projectHues[:], x, colorColumns)
		column := [colorRows]ink{
			hue.mix(0xffffff, 200), hue.mix(0xffffff, 150), hue.mix(0xffffff, 100), hue.mix(0xffffff, 50),
			hue, hue.mix(muted, 128), muted, muted.mix(0, 108),
			ink(0xffffff).mix(0, uint8(255*x/(colorColumns-1))),
		}
		for y, shade := range column {
			colors[y*colorColumns+x] = shade
		}
	}
	return colors
}()

func (a *app) colorLayout() statusMenuLayout {
	l := statusMenuLayout{panel: a.statusPopup(a.status.color, 224)}
	x, y := l.panel.x+18, l.panel.y
	l.buttons[colorMode] = box{x + 148, y + 8, 104, 30}
	l.buttons[colorGrid] = box{x, y + 44, colorColumns * colorCell, colorRows * colorCell}
	l.buttons[colorReset] = box{x + 124, y + 182, 128, 30}
	return l
}

// The whole grid is one press target so dragging previews the final swatch.
func (a *app) colorChoice() int {
	if a.status.menu != statusColor {
		return 0
	}
	if a.status.focus != 0 {
		return a.status.focus
	}
	l := a.colorLayout()
	b := l.buttons[colorGrid]
	if b.has(a.mx, a.my) {
		return 1 + (a.my-b.y)/colorCell*colorColumns + (a.mx-b.x)/colorCell
	}
	if l.buttons[colorReset].has(a.mx, a.my) {
		return colorDefault
	}
	return 0
}

func (a *app) statusColorMode() string {
	if a.prefs.AutoStatusColor {
		return "Automatic"
	}
	if a.StatusColor != nil {
		return "Manual"
	}
	return "Off"
}

func (a *app) setAutoStatusColor(enabled bool) {
	if a.prefs.AutoStatusColor != enabled {
		p := a.prefs
		p.AutoStatusColor = enabled
		a.applyPreferences(p)
	}
}

func (a *app) drawColorMenu() {
	l := a.colorLayout()
	a.panel(l.panel, 10)
	grid, reset := l.buttons[colorGrid], l.buttons[colorReset]
	a.text(grid.x, l.panel.y+28, "Status bar color", a.fg)
	choice := a.colorChoice()
	mode := l.buttons[colorMode]
	a.actionButton(mode, a.statusColorMode(), plainAction, mode.has(a.mx, a.my), a.status.pressed == colorMode)
	bg := a.statusPalette().top
	var selected box
	for i, c := range statusSwatches {
		b := box{grid.x + i%colorColumns*colorCell, grid.y + i/colorColumns*colorCell, colorCell, colorCell}
		a.fillBox(b, c)
		if c == bg {
			selected = b
		}
	}
	if selected.w != 0 {
		a.fillBox(selected.inset(-2), 0)
		a.bordered(selected.inset(-1), 0, 2, 0xffffff, bg)
	}
	a.outlined(box{grid.x, reset.y + 5, 20, 20}, 4, a.border, bg)
	a.note(grid.x+28, reset.y+19, fmt.Sprintf("#%06X", bg), a.fg)
	if a.status.focus == colorDefault {
		a.focusRing(reset, actionRadius)
	}
	a.actionButton(reset, "Use default", plainAction, choice == colorDefault, a.status.pressed == colorReset)
}

func (a *app) chooseStatusColor(choice int) {
	a.status.menu, a.status.focus = 0, 0
	if choice == colorDefault {
		a.StatusColor = nil
	} else {
		c := statusSwatches[choice-1]
		a.StatusColor = &c
		a.setAutoStatusColor(false)
	}
	if a.state != "" {
		a.checkpointSoon()
	}
}

func (a *app) colorKey(e event) {
	s := &a.status
	choice := a.colorChoice()
	if choice == 0 && a.StatusColor != nil {
		choice = slices.Index(statusSwatches[:], *a.StatusColor) + 1
	}
	switch e.key {
	case "Escape":
		s.menu = 0
	case "Space", "Return", "Keypad Enter":
		if choice != 0 {
			if e.key == "Space" {
				a.keys.skipText = e.key
			}
			a.chooseStatusColor(choice)
		}
	case "Tab":
		s.focus = colorDefault
		if choice == colorDefault {
			s.focus = 1
		}
	case "Left":
		s.focus = max(1, choice-1)
	case "Right":
		s.focus = min(colorDefault, choice+1)
	case "Up":
		s.focus = max(1, choice-colorColumns)
	case "Down":
		s.focus = min(colorDefault, max(1, choice)+colorColumns)
	}
}
