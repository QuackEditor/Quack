package main

import (
	"sort"
	"strconv"
	"strings"
)

type commandPalette struct {
	submit        func(string)
	choose        func(int)
	field         input
	hint          string
	profile       string
	focus         string
	all, matches  []command
	gitNames      []string
	selected, top int
	wheel         float64
	pressed       menuPress
	keyboard      bool
}

func (a *app) openCommands() {
	p := &commandPalette{focus: a.focus, hint: "Type a command"}
	d := a.doc()
	for _, c := range commands {
		if (c.id == restoreHead || c.id == restoreIndex) && (a.remote != nil || a.comparison != nil) {
			continue
		}
		if a.remote != nil {
			switch c.id {
			case nextChange, prevChange, toggleChange:
				if a.comparison == nil {
					continue
				}
			case copyOriginal, changedFiles, openFolder, nextChangedFile, prevChangedFile:
				continue
			}
		}
		if c.available(d) && (c.key != "W" || a.current() != nil) {
			if c.id == existingKey && !d.binary() && (c.key == "C" || c.key == "X") {
				c.name += " Selection or Current Line"
			}
			if d.binary() && c.key == "G" {
				c.name = "Go to Hex Offset or Percentage"
			} else if d.binary() && c.id == copyLocation {
				c.name = "Copy Binary Location"
			}
			p.all = append(p.all, c)
		}
	}
	if a.prefs.EnableLSP {
		p.all = append(p.all, command{name: "Disable LSP", id: toggleLSP})
		label := "Enable Semantic Highlighting"
		if a.prefs.SemanticHighlighting {
			label = "Disable Semantic Highlighting"
		}
		p.all = append(p.all, command{name: label, id: toggleSemantic})
		if a.lspAvailable() {
			for _, action := range symbolActions {
				c := action.command
				c.name = "LSP: " + c.name
				p.all = append(p.all, c)
			}
		}
	} else {
		p.all = append(p.all, command{name: "Enable LSP", id: toggleLSP})
	}
	if a.prefs.customKeys() {
		p.all = append(p.all, command{"Refresh Files", "R", ctrl, existingKey})
	}
	if len(a.usage.count) > 0 {
		sort.SliceStable(p.all, func(i, j int) bool { return max(1, a.usage.count[p.all[i]]) > max(1, a.usage.count[p.all[j]]) })
	}
	for i, t := range a.Tabs {
		n := strconv.Itoa(i + 1)
		p.all = append(p.all, command{"Switch to Tab " + n + " · " + t.Name, n, ctrl, tabNumber})
	}
	a.showPicker(p)
}

func (a *app) showPicker(p *commandPalette) {
	p.profile = a.prefs.KeyboardMode
	p.filter()
	a.picker = p
	a.focus = "commands"
	a.drag = ""
	a.paint = true
}

func (p *commandPalette) filter() {
	p.keyboard = true
	q := strings.ToLower(strings.TrimSpace(p.field.text))
	p.selected, p.top, p.wheel, p.pressed = 0, 0, 0, 0
	p.matches = p.matches[:0]
	if p.gitNames != nil {
		// Match like Quick Open. Limit results only after filtering the
		// sorted snapshot so a narrower query can reach every path.
		for _, name := range p.gitNames {
			if q == "" || subsequence(strings.ToLower(name), q) {
				p.matches = append(p.matches, command{name: name, id: pickGitFile})
				if len(p.matches) == maxResults {
					break
				}
			}
		}
		return
	}
	var exact, other, fuzzy []command
	keyQuery := strings.ReplaceAll(q, " ", "")
	byKey := strings.Contains(keyQuery, "+") || strings.HasPrefix(keyQuery, "f") || p.profile == vimMode && keyQuery != ""
	for _, c := range p.all {
		name := strings.ToLower(c.name)
		if byKey && c.key != "" && c.id != pickerChoice {
			shortcut := strings.ReplaceAll(strings.ToLower(profileShortcut(p.profile, c.shortcut())), " ", "")
			if shortcut == keyQuery {
				exact = append(exact, c)
				continue
			}
			if strings.HasPrefix(shortcut, keyQuery) {
				other = append(other, c)
				continue
			}
		}
		switch {
		case name == q:
			exact = append(exact, c)
		case strings.HasPrefix(name, q):
			p.matches = append(p.matches, c)
		case strings.Contains(name, q):
			other = append(other, c)
		case subsequence(name, q):
			fuzzy = append(fuzzy, c)
		}
	}
	if len(exact) > 0 {
		p.matches = append(exact, p.matches...)
	}
	p.matches = append(p.matches, other...)
	p.matches = append(p.matches, fuzzy...)
}

func (a *app) finishCommands(run bool) {
	p := a.picker
	a.picker = nil
	a.drag = ""
	a.focus = p.focus
	a.paint = true
	if run && p.submit != nil {
		a.focus = "code"
		p.submit(p.field.text)
		return
	}
	if run && len(p.matches) > 0 {
		c := p.matches[p.selected]
		if c.id != newFile && c.id != newFolder {
			a.focus = "code"
		}
		if p.choose != nil {
			i, _ := strconv.Atoi(c.key)
			p.choose(i)
			return
		}
		a.usedCommand(c)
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
	y := a.barHeight() + min(28, a.h/24)
	extra := max(0, a.fieldLine()+8-34)
	rows := max(1, min(10, (a.h-y-80-extra)/commandHeight, len(p.matches)))
	w := min(558, a.w-32)
	b := box{(a.w - w) / 2, y, w, 64 + extra + rows*commandHeight}
	p.selected = clamp(p.selected, 0, max(0, len(p.matches)-1))
	p.top = clamp(p.top, max(0, p.selected-rows+1), min(p.selected, max(0, len(p.matches)-rows)))
	return commandLayout{b, box{b.x + 36, b.y + 10, w - 106, 32 + extra}, box{b.x + 8, b.y + 56 + extra, w - 16, rows * commandHeight}, rows}
}

func (a *app) paletteKey(e event) {
	p := a.picker
	p.keyboard, p.pressed = true, 0
	switch e.key {
	case "Escape":
		a.finishCommands(false)
	case "Return", "Keypad Enter":
		if len(p.matches) > 0 || p.submit != nil && p.field.text != "" {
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
		p.keyboard = false
		p.wheel -= e.dy * a.prefs.wheelDistance(e, commandHeight) / commandHeight
		delta := int(p.wheel)
		p.wheel -= float64(delta)
		p.top = clamp(p.top+delta, 0, max(0, len(p.matches)-l.rows))
		p.selected = clamp(p.selected, p.top, p.top+l.rows-1)
		if row {
			p.selected = p.top + (e.y-l.list.y)/commandHeight
		}
	case evMouse:
		icon := cursorArrow
		if field {
			icon = cursorText
		} else if row {
			p.keyboard = false
			p.selected = i
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
	case evDown, evUp:
		if e.kind == evDown && !l.panel.has(e.x, e.y) {
			a.finishCommands(false)
			return
		}
		id := 0
		if row {
			id = i + 1
		}
		if p.pressed.clicked(e, id) {
			p.selected = i
			a.finishCommands(true)
		} else if e.kind == evDown && e.button == 1 {
			if field {
				a.clickInput(&p.field, l.field, e)
			} else if row {
				p.selected = i
			}
		}
	}
	a.paint = true
}

func (c command) shortcut() string {
	if c.id == pickerChoice {
		return ""
	}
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
	mid := l.field.y + l.field.h/2
	a.well(box{b.x + 10, b.y + 9, b.w - 20, l.field.h + 2}, 7, a.blue, true)
	a.icon(iconRight, b.x+21, mid, a.blue)
	a.inputBox(&p.field, l.field, p.hint, true)
	n := len(p.matches)
	count := strconv.Itoa(n)
	if n > 0 {
		count = strconv.Itoa(p.selected+1) + " / " + count
	}
	a.note(b.x+b.w-18-a.width(&a.small, count), mid+4, count, a.dim)
	a.divider(b.x+12, l.list.y-7, b.w-24)
	if n == 0 {
		message := "No matching commands"
		if p.submit != nil {
			message = p.hint + " · Enter to confirm"
		}
		if p.gitNames != nil {
			message = "No matching files"
		}
		a.text(l.list.x+12, l.list.y+21, message, a.dim)
		return
	}
	for j := 0; j < l.rows; j++ {
		i := p.top + j
		c := p.matches[i]
		r := box{l.list.x, l.list.y + j*commandHeight, l.list.w, commandHeight}
		keyColor := a.dim
		if i == p.selected {
			a.menuHighlight(r, a.blue, p.keyboard, int(p.pressed) == i+1)
			keyColor = a.blue
		}
		width := r.w - 24
		if key := profileShortcut(p.profile, c.shortcut()); key != "" {
			w := a.keycap(r.x+r.w-10, r.y+16, key, keyColor)
			width -= w + 10
		}
		a.text(r.x+12, r.y+21, a.fitName(&a.ui, c.name, width), a.fg)
	}
}
