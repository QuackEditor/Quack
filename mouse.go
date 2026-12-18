package main

import "time"

func (a *app) at(x, y int) int {
	d := a.doc()
	line := min(a.changes.open.sourceLine(a.editorList().index(y)), d.root.lines()-1)
	col := max(0, x-a.codeX()+a.wheel.pixels(&d.col, a.cw)+a.cw/2) / a.cw
	return d.root.offset(line, col, d.indent.size())
}
func (a *app) inputPos(f *input, x int) {
	pos := 0
	x += f.scroll
	face := a.inputFace(f)
	for pos < len(f.text) {
		n, w := a.labelUnit(face, f.text[pos:])
		if x < w/2 {
			break
		}
		x -= w
		pos += n
	}
	f.at = pos
}
func (a *app) mouse(e event) {
	x, y := e.x, e.y
	wasOnBar := a.my < bar
	wasX, wasY := a.mx, a.my
	a.mx = x
	a.my = y
	if a.tabRow.drag != nil {
		switch {
		case e.kind == evMouse:
			a.moveTabDrag(time.Now())
		case e.kind == evUp && e.button == 1:
			a.endTabDrag(true)
		}
		return
	}
	if a.settings == nil && a.statusMouse(e, wasY) {
		return
	}
	doubleClick := e.button == 1 && e.clicks == 2
	if e.kind == evDown {
		quick := a.quickClick
		a.quickClick = ""
		if logoArea.has(x, y) {
			return
		}
		// Quick Open hides its results on the first click. Don't send
		// the second click to the tree row that just appeared under it.
		if doubleClick && quick != "" && quick == a.activeName() && x < a.Width && y >= bar {
			a.keepPreview()
			return
		}
	}
	if a.settings == nil && (a.dialog == "close" || a.dialog == "goto" || a.findOpen()) && a.dialogMouse(e, wasX, wasY) {
		return
	}
	if e.kind == evWheel {
		a.scroll(e)
		return
	}
	if a.settings != nil {
		a.settingsMouse(e)
		return
	}
	if e.kind == evUp {
		if a.drag == "minimap" {
			a.paint = true
		}
		a.drag = ""
		if e.button == 1 && a.pressed != noButton {
			a.releaseButton(x, y)
		}
		return
	}
	d := a.doc()
	if e.kind == evMouse {
		icon := cursorArrow
		hit, virtual := a.gutterHit(x, y)
		onMap := d != nil && x >= a.codeRight() && x < a.w-scrollW && y >= bar && y < a.contentBottom()
		switch {
		case a.drag == "" && e.resizeCursor != 0:
			icon = e.resizeCursor
		case a.drag == "split" || abs(x-a.Width) < 4:
			icon = cursorWE
		case logoArea.has(x, y) || a.strip.drag.has(x, y):
			icon = cursorArrow
		case y < bar && x < a.Width && (x < a.Width-32 || !a.searchMode()):
			icon = cursorText
		case hit != nil || onMap || a.drag == "minimap":
			icon = cursorHand
		case virtual:
			icon = cursorArrow
		case y >= bar && x >= a.Width && x < a.w-scrollW:
			icon = cursorText
		case x < a.Width || y < bar:
			icon = cursorHand
		}
		a.win.pointer(icon)
		switch a.drag {
		case "split":
			a.Width = clamp(x, 150, a.w-280)
		case "select":
			if d != nil {
				s := a.editorList()
				if y < bar {
					s.moveTo(s.offset() + y - bar)
				} else if y >= a.contentBottom() {
					s.moveTo(s.offset() + y - a.contentBottom() + 1)
				}
				d.carets[len(d.carets)-1].Head = a.at(x, y)
			}
		case "scroll":
			a.dragList(a.editorList(), y)
		case "minimap":
			a.dragMap(y)
		case "sideScroll":
			a.dragList(a.sidebarList(), y)
		case "search":
			a.inputPos(&a.search, x-a.searchBox().x-1)
		case "":
			if x > a.Width && y >= bar && !wasOnBar {
				if d != nil && a.mapWidth() > 0 && onMap != (wasX >= a.codeRight() && wasX < a.w-scrollW && wasY < a.contentBottom()) {
					a.paint = true
				}
				if len(a.changes.hunks) > 0 {
					prior, _ := a.gutterHit(wasX, wasY)
					a.paint = a.paint || prior != hit
				}
				return
			}
		}
		a.paint = true
		return
	}
	if e.kind != evDown {
		return
	}
	// Hit-test against the frame under the pointer before clearing bounce.
	defer a.stopScroll()
	a.paint = true
	button := a.strip.hit(x, y)
	if button >= settingsButton {
		if e.button == 1 {
			a.pressed = button
		}
		return
	}
	if a.dialog != "" {
		if a.dialog == "close" || a.dialog == "conflict" {
			return
		}
		r := a.dialogBox()
		if r.has(x, y) {
			a.focus = "dialog"
			f := a.form()
			a.inputPos(f, x-r.x-100)
			f.anchor = f.at
			if e.clicks >= 2 {
				f.set(f.text)
			}
			return
		}
		a.dialog = ""
		a.focus = "code"
	}
	if abs(x-a.Width) < 4 {
		a.drag = "split"
		return
	}
	if x < a.Width {
		if y < bar {
			if x >= a.Width-32 && a.searchMode() {
				a.clearSearch()
				return
			}
			a.focus = "search"
			a.inputPos(&a.search, x-a.searchBox().x-1)
			if !e.shift {
				a.search.anchor = a.search.at
			}
			if e.clicks >= 2 {
				a.search.set(a.search.text)
			}
			a.drag = "search"
			return
		}
		s := a.sidebarList()
		if y >= bar+s.height || y < bar-s.visualOffset() {
			return
		}
		if x >= a.Width-scrollW && s.limit() > 0 {
			a.startDrag(s, y, "sideScroll")
			return
		}
		i := s.index(y)
		if a.searchMode() {
			if i >= len(a.results) {
				return
			}
			path, quick := a.results[i].path, a.quick
			a.jump(i)
			if a.activeName() == path {
				if doubleClick {
					a.keepPreview()
				} else if quick && e.button == 1 {
					a.quickClick = path
				}
			}
			return
		}
		if i >= len(a.entries) {
			return
		}
		if e.button == 3 {
			a.treeSelect = i
			a.rename(a.entries[i].name)
			return
		}
		item := a.entries[i]
		a.openEntry(i)
		if doubleClick && !item.dir && a.activeName() == item.name {
			a.keepPreview()
		}
		return
	}
	if y < bar {
		if area, ok := a.tabAt(x, y); ok {
			if e.button == 2 || e.button == 1 && area.closeBox().has(x, y) {
				a.removeTab(area.idx, false)
			} else {
				a.activate(area.idx)
				if doubleClick {
					a.keepPreview()
				}
				if e.button == 1 && len(a.Tabs) > 1 {
					a.tabRow.drag = &tabDrag{press: x, grab: x - area.x}
				}
			}
			return
		}
		if e.button == 1 {
			a.pressed = button
		}
		return
	}
	if d == nil {
		return
	}
	a.focus = "code"
	if x >= a.w-scrollW {
		a.startDrag(a.editorList(), y, "scroll")
		return
	}
	if x >= a.codeRight() {
		if e.button == 1 {
			a.startMapDrag(y)
		}
		return
	}
	if h, handled := a.gutterHit(x, y); handled {
		if e.button == 1 && h != nil {
			a.toggleHunk(h)
		}
		return
	}
	if doubleClick {
		a.keepPreview()
	}
	pos := a.at(x, y)
	if e.clicks >= 3 || x < a.codeX()-8 {
		line := d.root.prefix(pos).lines
		d.set(cursor{d.root.start(line), d.root.start(line + 1)})
	} else if e.clicks == 2 {
		d.set(d.root.wordAt(pos))
	} else if e.alt {
		d.lastType = time.Time{}
		for i, c := range d.carets {
			if c.Head == pos {
				if len(d.carets) > 1 {
					d.carets = append(d.carets[:i], d.carets[i+1:]...)
				}
				return
			}
		}
		d.carets = append(d.carets, point(pos))
	} else if e.shift {
		d.carets[len(d.carets)-1].Head = pos
	} else {
		d.set(point(pos))
	}
	if e.clicks == 1 {
		a.drag = "select"
	}
}
func (a *app) dialogMouse(e event, oldX, oldY int) bool {
	l := a.dialogLayout()
	inside := l.panel.has(e.x, e.y)
	modal := a.dialog == "close"
	id := l.hit(e.x, e.y)
	if a.disabledPart(id) {
		id = noPart
	}
	switch e.kind {
	case evWheel:
		return modal || inside
	case evMouse:
		if a.drag == "dialogInput" {
			field := queryField
			if a.focus == "replacement" {
				field = replaceField
			}
			a.inputPos(a.form(), e.x-l.textBox(field).x-1)
			a.paint = true
			return true
		}
		if l.panel.has(oldX, oldY) || inside || a.dialogPressed != noPart {
			a.paint = true
		}
		if inside || modal && e.y >= bar {
			icon := cursorArrow
			if id == queryField || id == replaceField {
				icon = cursorText
			} else if id != noPart {
				icon = cursorHand
			}
			a.win.pointer(icon)
			return true
		}
	case evDown:
		if !inside {
			return modal && a.strip.hit(e.x, e.y) < minimizeButton
		}
		if e.button != 1 {
			return true
		}
		a.stopScroll()
		a.paint = true
		if id == queryField || id == replaceField {
			a.focus = "dialog"
			if id == replaceField {
				a.focus = "replacement"
			}
			f := a.form()
			a.inputPos(f, e.x-l.textBox(id).x-1)
			if !e.shift {
				f.anchor = f.at
			}
			if e.clicks >= 2 {
				f.set(f.text)
			}
			a.drag = "dialogInput"
		} else {
			a.dialogPressed = id
		}
		return true
	case evUp:
		if e.button == 1 && a.dialogPressed != noPart {
			pressed := a.dialogPressed
			a.dialogPressed = noPart
			a.paint = true
			if id == pressed {
				a.dialogAction(id)
			}
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
