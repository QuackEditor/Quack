package main

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func (a *app) terminalEntry(item entry) {
	dir := item.name
	if !item.dir {
		dir = filepath.Dir(dir)
	}
	a.newTerminal(dir, false, false)
}
func (a *app) terminalCommand(id commandID) {
	switch id {
	case toggleTerminal:
		a.toggleTerminalPanel()
	case newTerm, localTerm, splitTerm:
		a.newTerminal("", id == localTerm, id == splitTerm)
	default:
		t := a.term
		if t == nil || t.current == nil {
			return
		}
		p := t.current.active
		switch id {
		case closeTerm:
			a.closeTerminal(t.current, p)
		case nextTerm, prevTerm:
			tabs := t.current.tabs
			i := slices.Index(tabs, p) + len(tabs)
			if id == nextTerm {
				i++
			} else {
				i--
			}
			t.current.active = tabs[i%len(tabs)]
			a.showTerminal(t.current)
		case copyTerm:
			l, h := p.selection()
			if l != h {
				a.termSend(p, tb.Request{Op: "copy", X: l.x, Y: l.y, EndX: h.x, EndY: h.y})
			}
		case pasteTerm:
			a.terminalText(p, clipboard(), true)
		}
	}
}
func (a *app) terminalText(p *termPane, s string, paste bool) {
	if len(s) > tb.MaxText {
		a.message("Paste up to 4 MiB at a time")
		return
	}
	op := "text"
	if paste {
		op = "paste"
	}
	a.termSend(p, tb.Request{Op: op, Text: s})
	a.termLive(p)
}
func (a *app) termLive(p *termPane) {
	p.row = position(p.history)
	p.anchor, p.head = termPoint{}, termPoint{}
	a.sideMotion = wheelMotion{}
	a.term.blink = time.Time{}
	a.term.dark = false
	a.paint = true
}

func terminalShortcut(m *keymap, i int) (commandID, bool) {
	if m.commands[i].id >= runTask && m.commands[i].id <= cancelTask || i == nativeCommands["Ctrl+Shift+P"] || m.commands[i].id == toggleFullscreen || m.commands[i].id == toggleZen {
		return existingKey, true
	}
	id := m.commands[i].id
	return id, id >= toggleTerminal && id <= closeTerm
}

func terminalChordStart(m *keymap, stroke string) bool {
	if !m.starts[stroke] {
		return false
	}
	prefix := stroke + " "
	for k, i := range m.keys {
		if strings.HasPrefix(k, prefix) {
			if _, ok := terminalShortcut(m, i); ok {
				return true
			}
		}
	}
	return false
}

func (a *app) terminalKey(e event) bool {
	p := a.terminalInput()
	if p == nil {
		return false
	}
	a.keys.skipText = ""
	if modifierKey(e.key) || e.altGr {
		return true
	}
	stroke := e.stroke()
	m := a.keymap()
	if first := a.keys.stroke; first != "" {
		a.keys.stroke = ""
		if e.repeat {
			a.keys.stroke = first
			a.keys.skipText = anyText
			return true
		}
		a.notice = ""
		if e.key == "Escape" {
			a.keys.skipText = anyText
			return true
		}
		if i, ok := m.keys[first+" "+stroke]; ok {
			if id, allowed := terminalShortcut(m, i); allowed {
				if id == existingKey {
					a.keys.stroke = first
					return false
				}
				a.keys.skipText = anyText
				a.terminalCommand(id)
				return true
			}
			a.keys.skipText = anyText
			a.message(m.commands[i].name + " isn't available here")
			return true
		}
		a.keys.skipText = anyText
		a.message(first + " " + stroke + " is not a shortcut")
		return true
	}
	if terminalChordStart(m, stroke) {
		a.keys.stroke = stroke
		a.keys.skipText = anyText
		a.message(stroke + " …")
		return true
	}
	if i, ok := m.keys[stroke]; ok {
		if id, allowed := terminalShortcut(m, i); allowed {
			if id == existingKey {
				return false // Let Quack handle the command palette shortcut.
			}
			a.keys.skipText = anyText
			a.terminalCommand(id)
			return true
		}
	}
	// These defaults are scoped to terminal focus. The editor uses the same
	// strokes for other actions, which must keep their usual bindings.
	var id commandID
	switch stroke {
	case "Ctrl+Shift+C":
		id = copyTerm
	case "Ctrl+Shift+V":
		id = pasteTerm
	case "Ctrl+PageUp":
		id = prevTerm
	case "Ctrl+PageDown":
		id = nextTerm
	}
	if e.command && e.key == "C" {
		id = copyTerm
	}
	if e.command && e.key == "V" {
		id = pasteTerm
	}
	if id != 0 {
		for _, c := range commands {
			if c.id == id {
				if _, custom := m.custom[c.name]; !custom {
					a.keys.skipText = anyText
					a.terminalCommand(id)
					return true
				}
			}
		}
	}
	if e.command {
		return true
	}
	if !e.ctrl && !e.alt && (len(e.key) == 1 || e.key == "Space" || len(e.key) > 0 && e.key[0] >= 128) {
		return true
	}
	a.keys.skipText = anyText
	a.termSend(p, tb.Request{Op: "key", Text: e.key, Ctrl: e.ctrl, Shift: e.shift, Alt: e.alt})
	a.termLive(p)
	return true
}

func (p *termPane) selection() (termPoint, termPoint) {
	l, h := p.anchor, p.head
	if h.y < l.y || h.y == l.y && h.x < l.x {
		return h, l
	}
	return l, h
}
func (a *app) terminalAt(x, y int) *termSection {
	for _, section := range a.term.sections {
		if section.active.area.has(x, y) {
			return section
		}
	}
	return nil
}
func (a *app) blurTerminal() {
	if a.focus == "terminal" {
		a.focus, a.paint = "code", true
	}
}

func (t *terminalPanel) dividerAt(x, y, bottom int) int {
	for i := 1; i < len(t.sections); i++ {
		b := t.sections[i].strip
		if y >= b.y && y < bottom && abs(x-b.x) <= splitGrab {
			return i
		}
	}
	return 0
}

func (a *app) terminalDividerMouse(e event) bool {
	t := a.term
	if a.drag != "termSplit" && (a.drag != "" || len(t.sections) < 2) {
		return false
	}
	bar := a.terminalBar()
	if a.drag == "termSplit" {
		if e.kind == evUp && e.button == 1 {
			a.drag = ""
			a.paint = true
		} else if e.kind == evMouse && t.divider > 0 && t.divider < len(t.sections) && bar.w > 0 {
			left, right := t.sections[t.divider-1].strip, t.sections[t.divider].strip
			minimum := min(minTerminalWidth, bar.w/len(t.sections))
			x := clamp(e.x-a.grab, left.x+minimum, right.x+right.w-minimum)
			if x != right.x {
				// Pin the other edges where they are, including any that
				// were constrained by a narrow window.
				for i, section := range t.sections {
					edge := section.strip.x
					if i == t.divider {
						edge = x
					}
					section.start = float64(edge-bar.x) / float64(bar.w)
				}
				t.layoutSections(bar)
				a.paint = true
			}
		}
		return true
	}
	if e.kind != evMouse && (e.kind != evDown || e.button != 1) {
		return false
	}
	i := t.dividerAt(e.x, e.y, a.contentBottom())
	if i == 0 {
		return false
	}
	if a.win != nil {
		a.win.pointer(cursorWE)
	}
	if e.kind == evDown {
		a.drag, a.grab, t.divider = "termSplit", e.x-t.sections[i].strip.x, i
	}
	a.paint = true
	return true
}

func (a *app) termSelectionPoint(p *termPane, s scrollList, x, y int) termPoint {
	y = clamp(y, s.top(), s.top()+s.height-1)
	return termPoint{clamp((x-p.area.x-7+a.cw/2)/a.cw, 0, p.cols), clamp((y-p.gridOrigin(s))/s.stride, 0, s.count-1)}
}

func (p *termPane) scrollbarAt(x, y int) bool {
	b := p.area
	return b.has(x, y) && x >= b.x+b.w-scrollW
}

func (a *app) terminalScrollbarAt(x, y int) *termPane {
	for _, section := range a.term.sections {
		if p := section.active; p != nil && p.scrollbarAt(x, y) && a.termScroll(p).limit() > 0 {
			return p
		}
	}
	return nil
}

func (a *app) terminalMouse(e event) bool {
	if a.popupOrDialog() {
		return false
	}
	if a.terminalDividerMouse(e) {
		return true
	}
	if a.drag != "" && a.drag != "termSelect" && a.drag != "termReport" {
		return false
	}
	t := a.term
	if bar := a.terminalBar(); bar.has(e.x, e.y) && a.drag == "" {
		if t.current == nil {
			over := panelClose(bar).has(e.x, e.y)
			if e.kind == evMouse {
				if a.win != nil {
					cursor := cursorArrow
					if over {
						cursor = cursorHand
					}
					a.win.pointer(cursor)
				}
				a.paint = true
			} else if e.kind == evDown && e.button == 1 && over {
				a.terminalCommand(newTerm)
			} else if e.kind == evDown && e.button == 3 {
				a.terminalMenu(e)
			}
			return true
		}
		section := t.sections[0]
		for _, candidate := range t.sections[1:] {
			if e.x < candidate.strip.x {
				break
			}
			section = candidate
		}
		if len(t.sections) > 1 {
			bar = section.strip
		}
		var hit *termPane
		for _, tab := range section.tabs {
			if e.x < bar.x+termTabSpace(bar) && tab.header.has(e.x, e.y) {
				hit = tab
				break
			}
		}
		if e.kind == evMouse && a.win != nil {
			cursor := cursorArrow
			if hit != nil || termTool(bar, 0).has(e.x, e.y) || termTool(bar, 1).has(e.x, e.y) {
				cursor = cursorHand
			}
			a.win.pointer(cursor)
		}
		if e.kind == evDown {
			if e.button == 3 {
				t.current = section
				a.terminalMenu(e)
				return true
			}
			for i, id := range []commandID{splitTerm, newTerm} {
				if termTool(bar, i).has(e.x, e.y) {
					t.current = section
					a.terminalCommand(id)
					return true
				}
			}
			if hit != nil {
				if e.button == 2 || hit.close.has(e.x, e.y) {
					a.closeTerminal(section, hit)
				} else {
					section.active = hit
					a.showTerminal(section)
				}
			} else if e.button == 1 {
				a.blurTerminal()
			}
		}
		if e.kind == evWheel && len(section.tabs) > 1 && e.dy != 0 {
			t.current = section
			if e.dy > 0 {
				a.terminalCommand(prevTerm)
			} else {
				a.terminalCommand(nextTerm)
			}
		}
		if e.kind == evMouse {
			a.paint = true
		}
		return true
	}
	section := a.terminalAt(e.x, e.y)
	if a.drag != "" {
		section = t.current
	}
	if section == nil || a.onSplit(e.x) && a.drag == "" {
		if e.kind == evDown && e.button == 1 && !a.panelResizePress(e) {
			a.blurTerminal()
		}
		return false
	}
	p := section.active
	b := p.area
	s := a.termScroll(p)
	overScroll := p.scrollbarAt(e.x, e.y) && s.limit() > 0
	if e.kind == evDown {
		a.stopScroll()
		a.focus = "terminal"
		t.current = section
		a.paint = true
		if overScroll {
			a.dragButton = e.button
			a.startDrag(s, e.y, "problemScroll")
			return true
		}
	}
	x := clamp((e.x-b.x-7)/a.cw, 0, p.cols-1)
	y := clamp((e.y-p.gridOrigin(s))/a.lh, 0, s.count-1)
	if a.drag == "termReport" || p.frame.Mouse && !e.shift && a.drag == "" {
		q := tb.Request{X: x, Y: clamp(y-p.history, 0, p.rows-1), Button: e.button, Ctrl: e.ctrl, Alt: e.alt}
		switch e.kind {
		case evWheel:
			q.Op = "wheel"
			q.Button = 4
			if e.dy < 0 {
				q.Button = 5
			}
		case evDown:
			q.Op = "press"
			a.drag = "termReport"
			a.dragButton = e.button
		case evUp:
			q.Op = "release"
			a.drag = ""
		case evMouse:
			if a.win != nil {
				a.win.pointer(cursorArrow)
			}
			q.Op = "motion"
			if a.drag == "termReport" {
				q.Button = a.dragButton
			}
		}
		a.termSend(p, q)
		return true
	}
	at := a.termSelectionPoint(p, s, e.x, e.y)
	switch e.kind {
	case evDown:
		if e.button == 3 {
			a.terminalMenu(e)
			return true
		}
		if e.ctrl {
			i := y - p.history + p.frame.Offset + tb.Overscan
			if i >= 0 && i < len(p.lines) {
				if p.task != "" && a.taskLink(p.lines[i]) {
					return true
				}
				for _, r := range p.lines[i] {
					if r.Link != "" && x >= r.X && x < r.X+r.Width {
						a.openWebLink(r.Link)
						return true
					}
				}
			}
		}
		p.anchor, p.head = at, at
		a.drag = "termSelect"
	case evMouse:
		if a.win != nil {
			icon := cursorText
			if overScroll && a.drag == "" {
				icon = cursorArrow
			}
			a.win.pointer(icon)
		}
		if a.drag == "termSelect" {
			p.head = at
			a.paint = true
		}
	case evUp:
		if a.drag == "termSelect" {
			p.head = at
			a.drag = ""
			a.paint = true
		}
	case evWheel:
		if p.frame.Alt {
			key := "Up"
			if e.dy < 0 {
				key = "Down"
			}
			a.termSend(p, tb.Request{Op: "key", Text: key})
		} else {
			a.scroll(e)
		}
	}
	return true
}
func (a *app) terminalMenu(e event) {
	a.clearTerminalDrag()
	add := choice(iconPlus, "New Terminal", func() { a.terminalCommand(newTerm) })
	local := choice(iconTerminal, "New Local Terminal", func() { a.terminalCommand(localTerm) })
	if a.term.current == nil {
		a.showRevisionMenu(e, add, local)
		return
	}
	a.showRevisionMenu(e,
		choice(iconClipboard, "Copy", func() { a.terminalCommand(copyTerm) }),
		choice(iconClipboard, "Paste", func() { a.terminalCommand(pasteTerm) }),
		add, local,
		choice(iconPanelRight, "Split Terminal", func() { a.terminalCommand(splitTerm) }),
		choice(iconTabClose, "Close Terminal", func() { a.terminalCommand(closeTerm) }))
}
