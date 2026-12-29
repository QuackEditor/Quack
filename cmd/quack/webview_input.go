package main

import "fmt"

func (a *app) webInput() *webPane {
	if a.focus != "web" || a.popupOrDialog() {
		return nil
	}
	p := a.web.panes[a.web.focus]
	if p == nil {
		return nil
	}
	return p
}

func webModifiers(e event) int {
	m := 0
	if e.ctrl {
		m |= 1
	}
	if e.shift {
		m |= 2
	}
	if e.alt {
		m |= 4
	}
	return m
}

// XKB hardware codes and keysyms for the WPE keyboard event API. Committed
// characters arrive separately through SDL's layout-aware text input.
var webKeys = map[string][2]int{
	"Backspace": {22, 0xff08}, "Tab": {23, 0xff09}, "Return": {36, 0xff0d}, "Keypad Enter": {104, 0xff8d},
	"Delete": {119, 0xffff}, "Home": {110, 0xff50}, "End": {115, 0xff57},
	"Left": {113, 0xff51}, "Up": {111, 0xff52}, "Right": {114, 0xff53}, "Down": {116, 0xff54},
	"PageUp": {112, 0xff55}, "PageDown": {117, 0xff56},
}

func (a *app) webKey(e event) bool {
	p := a.webInput()
	if p == nil {
		return false
	}
	v := &a.web
	a.keys.skipText = ""
	if e.ctrl && !e.altGr {
		switch e.key {
		case "P", "Tab", "Q", ",", "N", "S":
			return false
		case "W":
			if v.focus == webSide {
				a.closeWeb(p)
			} else {
				a.closePage()
			}
		case "V":
			text := clipboard()
			if len(text) > 1<<20 {
				a.message("Paste up to 1 MiB at a time")
			} else {
				v.sendText(p, "text", text)
			}
		case "C":
			v.send(p.id, "copy")
		case "A":
			v.send(p.id, "edit SelectAll")
		case "Z":
			if e.shift {
				v.send(p.id, "edit Redo")
			} else {
				v.send(p.id, "edit Undo")
			}
		default:
			if isTabNumber(e.key) {
				return false
			}
		}
	} else if e.key == "Escape" {
		a.focus, a.paint = "code", true
		return true
	}
	// Let WebKit handle navigation and deletion with the original modifiers,
	// including Ctrl for words and Ctrl+Shift for word selection.
	if k, ok := webKeys[e.key]; ok {
		v.send(p.id, fmt.Sprintf("key %d %d %d", k[0], k[1], webModifiers(e)))
	}
	return true
}

func (a *app) focusWeb(slot int) {
	a.stopScroll()
	a.dismissHover()
	a.completion = nil
	a.focus, a.web.focus, a.paint = "web", slot, true
}

// WPE pointer event types in WPEEvent.h.
const (
	webDown = 1 + iota
	webUp
	webMove
	webEnter
	webLeave
	webScroll
)

func (v *webViews) leave() {
	if p := v.hover; p != nil {
		v.send(p.id, fmt.Sprintf("pointer %d 0 0 0 -1 -1 0 0", webLeave))
		v.hover = nil
	}
}

func (a *app) webMouse(e event) bool {
	v := &a.web
	if a.popupOrDialog() || a.drag != "" && a.drag != "web" && a.drag != "webResize" {
		return false
	}
	// The tab's close button owns its full width up to the divider.
	tab := v.panes[webTab]
	tabHeader := tab != nil && tab.area.w > 0 && e.x < a.w && e.y < tab.area.y
	if a.drag == "webResize" || a.drag == "" && v.width > 0 && abs(e.x-a.w) <= splitGrab && e.y >= a.barHeight() && !tabHeader {
		v.resizeHover = a.drag == ""
		// The grab area overlaps both the editor and the WebView.
		v.leave()
		a.mx, a.my, a.paint = -1, -1, true
		if a.win != nil {
			a.win.pointer(cursorWE)
		}
		if e.kind == evDown && e.button == 1 {
			if e.clicks == 2 {
				v.requested = 0 // reserveWebSide restores the default width.
				v.resizeHover = false
			} else {
				a.drag = "webResize"
			}
		}
		if e.kind == evMouse && a.drag == "webResize" {
			v.requested = max(230, a.w+v.width-e.x)
		}
		if e.kind == evUp {
			a.drag = ""
		}
		return true
	}
	if p := v.hover; p != nil && !p.area.has(e.x, e.y) && a.drag == "" {
		v.leave()
	}
	for slot, p := range v.panes {
		if p == nil || p.area.w == 0 {
			continue
		}
		b := p.area
		_, move, close, action, guide := p.controls(v.sandboxHelp)
		if a.drag == "" && e.y >= b.y-webBar && e.y < b.y && e.x >= b.x && e.x < b.x+b.w {
			if a.win != nil {
				a.win.pointer(cursorHand)
			}
			a.paint = true
			if e.kind == evDown && e.button == 1 {
				if close.has(e.x, e.y) {
					if slot == webTab {
						a.closePage()
					} else {
						a.closeWeb(p)
					}
				} else if move.has(e.x, e.y) {
					if err := a.moveWeb(p); err != nil {
						a.message(err.Error())
					}
				} else if v.state == "ready" {
					a.focusWeb(slot)
				}
			}
			return true
		}
		if a.drag == "web" && v.focus != slot || a.drag == "" && !b.has(e.x, e.y) {
			continue
		}
		if a.win != nil {
			if v.state != "ready" && (action.has(e.x, e.y) || guide.has(e.x, e.y)) {
				a.win.pointer(cursorHand)
			} else {
				a.win.pointer(cursorArrow)
			}
		}
		if v.state != "ready" {
			a.paint = true
			if guide.has(e.x, e.y) && e.kind == evDown && e.button == 1 {
				// The WebView and its sandbox are local even for SSH projects.
				a.openOnDesktop(webSandboxGuide)
			}
			if action.has(e.x, e.y) && e.kind == evDown && e.button == 1 {
				switch v.state {
				case "offer":
					v.start(true)
				case "download", "error":
					v.start(false)
				}
			}
			return true
		}
		// WPE hit tests in surface pixels. WebKit applies page zoom itself.
		x := a.px(e.x) + e.xOffsetPx - p.pixels.x
		y := a.px(e.y) + e.yOffsetPx - p.pixels.y
		if p.viewport.w != p.pixels.w || p.viewport.h != p.pixels.h {
			x = x * p.viewport.w / p.pixels.w
			y = y * p.viewport.h / p.pixels.h
		}
		if v.hover != p {
			// WebKit frames replay the last editor draw list. Rebuild it once
			// on entry to clear hover from the previous control.
			a.paint = true
			v.hover = p
			v.send(p.id, fmt.Sprintf("pointer %d 0 0 0 %d %d 0 0", webEnter, x, y))
		}
		kind, clicks, mods := webMove, 0, webModifiers(e)
		var dx, dy float64
		switch e.kind {
		case evDown:
			if e.button < 1 || e.button > 3 {
				return true
			}
			a.focusWeb(slot)
			a.drag, a.dragButton = "web", e.button
			kind, clicks = webDown, max(e.clicks, 1)
			// Deliver focus before the click so the page can focus an input.
			if !p.focused {
				v.send(p.id, "focus 1")
				p.focused = true
			}
		case evUp:
			if a.drag != "web" || a.dragButton != e.button {
				return true
			}
			a.drag, kind = "", webUp
		case evWheel:
			kind = webScroll
			distance := a.prefs.wheelDistance(e, 18)
			dx, dy = -e.dx*distance, e.dy*distance
		case evMouse:
			if e.settled {
				return true
			}
		default:
			return true
		}
		if a.drag == "web" {
			mods |= 1 << (7 + a.dragButton)
		}
		if kind != webMove || len(v.client.out) < 32 {
			v.send(p.id, fmt.Sprintf("pointer %d %d %d %d %d %d %.3f %.3f", kind, mods, e.button, clicks, x, y, dx, dy))
		}
		return true
	}
	if e.kind == evDown && a.focus == "web" {
		a.focus, a.paint = "code", true
	}
	return false
}
