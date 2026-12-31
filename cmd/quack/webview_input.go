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

// Translate Ombrine's CSS cursor names to Quack's native SDL shapes.
func webCursor(name string) int {
	switch name {
	case "text", "vertical-text":
		return cursorText
	case "pointer":
		return cursorHand
	case "move", "all-scroll", "grab", "grabbing":
		return cursorMove
	case "ew-resize", "e-resize", "w-resize", "col-resize":
		return cursorWE
	case "ns-resize", "n-resize", "s-resize", "row-resize":
		return cursorNS
	case "nwse-resize", "nw-resize", "se-resize":
		return cursorNWSE
	case "nesw-resize", "ne-resize", "sw-resize":
		return cursorNESW
	default:
		return cursorArrow
	}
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

// DOM key names. SDL delivers committed text separately.
var webKeys = map[string]string{
	"Backspace": "Backspace", "Tab": "Tab", "Return": "Enter", "Keypad Enter": "Enter",
	"Delete": "Delete", "Home": "Home", "End": "End", "Left": "ArrowLeft", "Right": "ArrowRight", "Up": "ArrowUp", "Down": "ArrowDown", "PageUp": "PageUp", "PageDown": "PageDown",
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
	// Let Ombrine handle navigation and deletion with the original modifiers,
	// including Ctrl for words and Ctrl+Shift for word selection.
	if k, ok := webKeys[e.key]; ok {
		v.send(p.id, fmt.Sprintf("key %s %d", k, webModifiers(e)))
	}
	return true
}

func (a *app) focusWeb(slot int) {
	a.stopScroll()
	a.dismissHover()
	a.completion = nil
	a.focus, a.web.focus, a.paint = "web", slot, true
}

// Pointer kinds shared with the renderer.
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

func (a *app) webDividerAt(x, y int) bool {
	v := &a.web
	// The tab's close button owns its full width up to the divider.
	tab := v.panes[webTab]
	tabHeader := tab != nil && tab.area.w > 0 && x < a.w && y < tab.area.y
	return v.width > 0 && abs(x-a.w) <= splitGrab && y >= a.barHeight() && y < a.contentBottom() && !tabHeader
}

func (a *app) webMouse(e event) bool {
	v := &a.web
	if a.popupOrDialog() || a.drag != "" && a.drag != "web" && a.drag != "webResize" {
		return false
	}
	if a.drag == "webResize" || a.drag == "" && a.webDividerAt(e.x, e.y) {
		v.resizeHover = a.drag == ""
		// The grab area overlaps both the editor and the WebView.
		v.leave()
		a.mx, a.my = -1, -1
		if a.win != nil {
			a.win.pointer(cursorWE)
		}
		if e.kind == evDown && e.button == 1 {
			if e.clicks == 2 {
				a.resizeWebSide(defaultWebSideWidth)
				v.resizeHover = false
			} else {
				a.drag = "webResize"
			}
		}
		if e.kind == evMouse && a.drag == "webResize" {
			a.resizeWebSide(a.windowWidth() - e.x)
			if p := v.panes[webSide]; p != nil && p.resizing {
				return true // the incoming frame schedules the paint
			}
		}
		a.paint = true
		if e.kind == evUp {
			a.drag = ""
		}
		return true
	}
	// The grab areas extend a few pixels into the tab, including the
	// divider itself. Leave an existing page drag captured by the page.
	if p := v.panes[webTab]; p != nil && p.area.w > 0 && a.drag == "" &&
		(a.onSplit(e.x) || a.problemsHandle().has(e.x, e.y)) {
		v.leave()
		return false
	}
	if p := v.hover; p != nil && !p.area.has(e.x, e.y) && a.drag == "" {
		v.leave()
	}
	if v.width > 0 && v.panes[webSide] == nil && a.drag == "" {
		b := a.rightSidebarLayout()
		if b.has(e.x, e.y) {
			l := a.sidebarCommandLayout(b)
			i := l.hit(e.x, e.y)
			if e.kind == evWheel && l.scroll.limit() > 0 {
				a.scroll(e)
			}
			b.h = webBar
			close := panelClose(b)
			if a.win != nil {
				icon := cursorArrow
				if close.has(e.x, e.y) || i >= 0 {
					icon = cursorHand
				}
				a.win.pointer(icon)
			}
			if e.kind == evDown && e.button == 1 {
				if close.has(e.x, e.y) {
					a.togglePanel(rightPanelButton)
				} else if l.track.has(e.x, e.y) {
					a.dragButton = e.button
					a.startDrag(l.scrollbar(), e.y, "sidebarCommands")
				} else if i >= 0 {
					a.runCommand(a.extensions.sidebarCommands[i].command)
				}
			}
			a.paint = true
			return true
		}
	}
	for slot, p := range v.panes {
		if p == nil || p.area.w == 0 {
			continue
		}
		b := p.area
		_, move, close, action := p.controls()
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
			if v.state == "ready" {
				a.win.pointer(p.cursor)
			} else if v.state == "error" && action.has(e.x, e.y) {
				a.win.pointer(cursorHand)
			} else {
				a.win.pointer(cursorArrow)
			}
		}
		if v.state != "ready" {
			a.paint = true
			if v.state == "error" && action.has(e.x, e.y) && e.kind == evDown && e.button == 1 {
				v.start()
			}
			return true
		}
		// Ombrine hit tests in surface pixels. Ombrine applies page zoom itself.
		x := a.px(e.x) + e.xOffsetPx - p.pixels.x
		y := a.px(e.y) + e.yOffsetPx - p.pixels.y
		if p.viewport.w != p.pixels.w || p.viewport.h != p.pixels.h {
			x = x * p.viewport.w / p.pixels.w
			y = y * p.viewport.h / p.pixels.h
		}
		if v.hover != p {
			// Ombrine frames replay the last editor draw list. Rebuild it once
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
			if e.continuous {
				mods |= 8
			}
			distance := a.prefs.wheelDistance(e, 18)
			dx, dy = e.dx*distance, -e.dy*distance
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
	if e.kind == evDown && a.focus == "web" && !a.panelResizePress(e) {
		a.focus, a.paint = "code", true
	}
	return false
}
