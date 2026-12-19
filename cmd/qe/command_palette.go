package main

import (
	"strconv"
	"strings"
)

type commandPalette struct {
	field         input
	focus         string
	all, matches  []command
	selected, top int
	wheel         float64
	dragging      bool
}

func (a *app) openCommands() {
	p := &commandPalette{focus: a.focus}
	d := a.doc()
	for _, c := range commands {
		if c.available(d) {
			if d.binary() && c.key == "G" {
				c.name = "Go to Hex Offset or Percentage"
			} else if d.binary() && c.id == copyLocation {
				c.name = "Copy Binary Location"
			}
			p.all = append(p.all, c)
		}
	}
	for i, t := range a.Tabs {
		n := strconv.Itoa(i + 1)
		p.all = append(p.all, command{"Switch to Tab " + n + " · " + t.Name, n, ctrl, tabNumber})
	}
	p.filter()
	a.picker = p
	a.focus = "commands"
	a.drag = ""
	a.paint = true
}

func (p *commandPalette) filter() {
	q := strings.ToLower(strings.TrimSpace(p.field.text))
	p.selected, p.top, p.wheel = 0, 0, 0
	p.matches = p.matches[:0]
	var other, fuzzy []command
	for _, c := range p.all {
		name := strings.ToLower(c.name)
		switch {
		case strings.HasPrefix(name, q):
			p.matches = append(p.matches, c)
		case strings.Contains(name, q):
			other = append(other, c)
		case subsequence(name, q):
			fuzzy = append(fuzzy, c)
		}
	}
	p.matches = append(p.matches, other...)
	p.matches = append(p.matches, fuzzy...)
}

func (a *app) finishCommands(run bool) {
	p := a.picker
	a.picker = nil
	a.focus = p.focus
	a.paint = true
	if run && len(p.matches) > 0 {
		c := p.matches[p.selected]
		if c.id != newFile && c.id != newFolder {
			a.focus = "code"
		}
		a.runCommand(c)
	}
}

const commandHeight = 32

type commandLayout struct {
	panel, field, list box
	rows               int
}

func (a *app) commandLayout() commandLayout {
	p := a.picker
	y := bar + min(28, a.h/24)
	rows := max(1, min(10, (a.h-y-80)/commandHeight, len(p.matches)))
	w := min(558, a.w-32)
	b := box{(a.w - w) / 2, y, w, 64 + rows*commandHeight}
	p.selected = clamp(p.selected, 0, max(0, len(p.matches)-1))
	p.top = clamp(p.top, max(0, p.selected-rows+1), min(p.selected, max(0, len(p.matches)-rows)))
	return commandLayout{b, box{b.x + 36, b.y + 9, w - 106, 32}, box{b.x + 8, b.y + 56, w - 16, rows * commandHeight}, rows}
}

func (a *app) paletteKey(e event) {
	p := a.picker
	switch e.key {
	case "Escape":
		a.finishCommands(false)
	case "Return", "Keypad Enter":
		if len(p.matches) > 0 {
			a.finishCommands(true)
		}
	case "Up", "Down", "PageUp", "PageDown":
		if n := len(p.matches); n > 0 {
			switch e.key {
			case "Up":
				p.selected = (p.selected + n - 1) % n
			case "Down":
				p.selected = (p.selected + 1) % n
			case "PageUp":
				p.selected = max(0, p.selected-a.commandLayout().rows)
			case "PageDown":
				p.selected = min(n-1, p.selected+a.commandLayout().rows)
			}
			a.commandLayout()
		}
	default:
		before := p.field.text
		p.field.key(e)
		if before != p.field.text {
			p.filter()
		}
	}
}

func (a *app) paletteMouse(e event) {
	p := a.picker
	l := a.commandLayout()
	a.mx, a.my = e.x, e.y
	row := l.list.has(e.x, e.y) && len(p.matches) > 0
	field := l.field.has(e.x, e.y)
	i := p.top + (e.y-l.list.y)/commandHeight
	switch e.kind {
	case evWheel:
		p.wheel -= e.dy * wheelPixels / commandHeight
		delta := int(p.wheel)
		p.wheel -= float64(delta)
		p.top = clamp(p.top+delta, 0, max(0, len(p.matches)-l.rows))
		p.selected = clamp(p.selected, p.top, p.top+l.rows-1)
		if row {
			p.selected = p.top + (e.y-l.list.y)/commandHeight
		}
	case evMouse:
		icon := cursorArrow
		if p.dragging || field {
			icon = cursorText
			if p.dragging {
				a.inputPos(&p.field, e.x-l.field.x-1)
			}
		} else if row {
			icon = cursorHand
			p.selected = i
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
	case evDown:
		if e.button != 1 {
			return
		}
		if !l.panel.has(e.x, e.y) {
			a.finishCommands(false)
		} else if row {
			p.selected = i
			a.finishCommands(true)
		} else if field {
			a.inputPos(&p.field, e.x-l.field.x-1)
			if !e.shift {
				p.field.anchor = p.field.at
			}
			if e.clicks >= 2 {
				p.field.set(p.field.text)
			}
			p.dragging = true
		}
	case evUp:
		p.dragging = false
	}
	a.paint = true
}

func (c command) shortcut() string {
	if c.id == tabNumber && !isTabNumber(c.key) {
		return ""
	}
	s := ""
	if c.mod&ctrl != 0 {
		s += "Ctrl+"
	}
	if c.mod&alt != 0 {
		s += "Alt+"
	}
	if c.mod&shift != 0 {
		s += "Shift+"
	}
	if c.key == "Return" {
		return s + "Enter"
	}
	return s + c.key
}

func (a *app) drawCommands() {
	p := a.picker
	l := a.commandLayout()
	b := l.panel
	a.full()
	a.panel(b, 12)
	a.icon(iconRight, b.x+21, b.y+25, a.blue)
	a.inputBox(&p.field, l.field, "Type a command", true)
	n := len(p.matches)
	count := strconv.Itoa(n)
	if n > 0 {
		count = strconv.Itoa(p.selected+1) + " / " + count
	}
	a.note(b.x+b.w-18-a.width(&a.small, count), b.y+29, count, a.dim)
	a.fill(b.x+12, b.y+49, b.w-24, 1, a.border)
	if n == 0 {
		a.text(l.list.x+12, l.list.y+21, "No matching commands", a.dim)
		return
	}
	for j := 0; j < l.rows; j++ {
		i := p.top + j
		c := p.matches[i]
		r := box{l.list.x, l.list.y + j*commandHeight, l.list.w, commandHeight}
		keyColor := a.dim
		if i == p.selected {
			a.rounded(r, 6, a.active)
			keyColor = a.blue
		}
		width := r.w - 24
		if key := c.shortcut(); key != "" {
			w := a.width(&a.small, key) + 12
			x := r.x + r.w - 10 - w
			a.rounded(box{x, r.y + 6, w, 20}, 4, a.fg.opacity(14))
			a.note(x+6, r.y+20, key, keyColor)
			width -= w + 10
		}
		a.text(r.x+12, r.y+21, a.fitName(&a.ui, c.name, width), a.fg)
	}
}
