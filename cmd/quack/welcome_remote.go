package main

func (a *app) drawRemoteDialog() {
	l := a.dialogLayout()
	b := l.panel
	a.drawModal(l)
	a.badge(b.x+36, b.y+31, 15, iconQuickOpen, a.teal)
	a.label(&a.dialogTitle, b.x+61, b.y+37, "Open remote", a.fg)
	a.dialogField(l, queryField, "ssh://user@host/path/to/project")
	hint, color, label := a.remotePrompt()
	a.note(b.x+23, b.y+b.h-76, a.fitName(&a.small, hint, b.w-46), color)
	a.dialogButton(closeCancel, l.parts[closeCancel], "Cancel")
	a.dialogButton(connectRemote, l.parts[connectRemote], label)
}

func (a *app) remotePrompt() (string, ink, string) {
	hint, color := "Use your SSH key or agent and an absolute folder path.", a.dim
	label := "Open"
	if a.welcome.pending != nil {
		hint, label = "Connecting over SSH…", "Opening…"
	} else if a.welcome.message != "" {
		hint, color = a.welcome.message, a.red
	}
	return hint, color, label
}

func (a *app) dismissRemote() {
	w := a.welcome
	if w.cancelRemote != nil {
		w.cancelRemote()
	}
	w.message = ""
	a.dialog, a.focus, a.drag = "", "code", ""
	a.dialogPressed, a.closeFocus = noPart, noPart
	a.field = input{}
	a.blink = caretBlink{}
	a.paint = true
}

func (a *app) remoteDialogEvent(e event) int {
	w := a.welcome
	switch e.kind {
	case evKey:
		a.blink.restart()
		a.drag = ""
		switch {
		case e.ctrl && e.key == "Q":
			a.quit = true
		case e.key == "Escape" || e.ctrl && e.key == "W":
			a.dismissRemote()
		case w.pending != nil:
			return 0
		case e.key == "Tab":
			order := []dialogPart{queryField, closeCancel, connectRemote}
			if a.disabledPart(connectRemote) {
				order = order[:2]
			}
			i := 0
			if a.focus == "button" {
				i = 1
				if a.closeFocus == connectRemote {
					i = 2
				}
			}
			step := 1
			if e.shift {
				step = len(order) - 1
			}
			a.closeFocus = order[(i+step)%len(order)]
			a.focus = "button"
			if a.closeFocus == queryField {
				a.focus = "dialog"
			}
		case e.key == "Return" || e.key == "Keypad Enter" || e.key == "Space" && a.focus == "button":
			if a.focus == "button" && a.closeFocus == closeCancel {
				a.dismissRemote()
			} else {
				return welcomeRemote
			}
		case a.focus == "dialog":
			before := a.field.text
			a.field.key(e)
			if a.field.text != before {
				w.message = ""
			}
		}
	case evText:
		if a.focus == "dialog" && !(a.field.text == "" && e.key == " ") {
			a.field.insert(e.key)
			w.message = ""
			a.blink.restart()
		}
	case evMouse, evDown, evUp:
		oldX, oldY := a.mx, a.my
		a.mx, a.my = e.x, e.y
		if a.drag == "input" {
			if e.kind == evMouse {
				a.dragInput(&a.field, e.x)
				a.paint = true
				return 0
			}
			a.drag = ""
		}
		if e.kind == evDown {
			a.blink.restart()
		}
		if e.kind == evUp && a.pressed != noButton {
			a.releaseButton(e.x, e.y)
			return 0
		}
		id := 0
		if !a.dialogMouse(e, oldX, oldY, func(part dialogPart) {
			switch part {
			case closeCancel:
				a.dismissRemote()
			case connectRemote:
				id = welcomeRemote
			}
		}) {
			button := a.strip.hit(e.x, e.y)
			if e.kind == evDown && e.button == 1 {
				a.pressed = button
			} else if e.kind == evMouse {
				a.paint = true
				if button != noButton {
					a.win.pointer(cursorHand)
				} else {
					a.win.pointer(cursorArrow)
				}
			}
		}
		return id
	}
	return 0
}
