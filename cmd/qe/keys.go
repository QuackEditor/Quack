package main

import (
	"context"
	"strconv"
	"strings"
	"time"
)

type input struct {
	text               string
	at, anchor, scroll int
}

func (i *input) set(s string) { i.text = s; i.anchor = 0; i.at = len(s); i.scroll = 0 }
func (i *input) insert(s string) {
	a, b := min(i.at, i.anchor), max(i.at, i.anchor)
	s = strings.NewReplacer("\n", "", "\r", "", "\x00", "").Replace(s)
	i.text = i.text[:a] + s + i.text[b:]
	i.at = a + len(s)
	i.anchor = i.at
}
func (i *input) key(e event) {
	a, b := min(i.at, i.anchor), max(i.at, i.anchor)
	if e.ctrl {
		switch e.key {
		case "A":
			i.set(i.text)
		case "V":
			i.insert(clipboard())
		case "X", "C":
			if a != b {
				copyText(i.text[a:b])
				if e.key == "X" {
					i.insert("")
				}
			}
		}
		return
	}
	prev, next := previousUnit(i.text[:i.at]), nextUnit(i.text[i.at:])
	switch e.key {
	case "Left":
		if a != b && !e.shift {
			i.at = a
		} else {
			i.at -= prev
		}
	case "Right":
		if a != b && !e.shift {
			i.at = b
		} else {
			i.at += next
		}
	case "Home":
		i.at = 0
	case "End":
		i.at = len(i.text)
	case "Backspace":
		if a == b {
			i.anchor -= prev
		}
		i.insert("")
	case "Delete":
		if a == b {
			i.anchor += next
		}
		i.insert("")
	default:
		return
	}
	if !e.shift {
		i.anchor = i.at
	}
}
func (a *app) form() *input {
	switch a.focus {
	case "search":
		return &a.search
	case "replacement":
		return &a.replacement
	case "dialog":
		return &a.field
	}
	return nil
}
func (a *app) typed(s string) {
	if p := a.picker; p != nil {
		p.field.insert(s)
		p.filter()
		return
	}
	if a.settings != nil || a.status.menu {
		return
	}
	if a.suppressText {
		a.suppressText = false
		return
	}
	if a.dialog == "close" || a.dialog == "conflict" {
		return
	}
	if f := a.form(); f != nil {
		f.insert(s)
		if a.focus == "search" {
			a.scheduleSearch()
		}
		return
	}
	if a.focus == "code" {
		if d := a.doc(); d.binary() {
			a.typeBytes(s)
		} else if d != nil {
			d.typeText(s, true)
			a.editDone()
		}
	}
}
func (a *app) gotoPosition(n, col int) {
	defer a.remember(a.location())
	a.closeHunk()
	d := a.doc()
	if d == nil {
		return
	}
	if d.binary() {
		s := a.editorList()
		d.set(point(clamp(n-1, 0, d.root.len()-1)))
		d.row = position(max(0, d.hexOffset()/d.hexCols-s.height/a.lh/3))
		a.reveal()
		return
	}
	if n >= d.root.lines() && d.src != nil && d.src.ready != nil {
		a.targetLine, a.targetColumn = n, col
		return
	}
	a.targetLine = 0
	n = clamp(n-1, 0, d.root.lines()-1)
	d.set(point(d.root.offset(n, col-1, d.indent.size())))
	d.row = position(max(0, n-a.visibleRows()/3))
	a.reveal()
}
func (a *app) find(replace, all bool) {
	d := a.doc()
	s := a.field.text
	if d == nil || s == "" || replace && d.binary() {
		return
	}
	q := []byte(s)
	if replace {
		c := d.main()
		if all {
			var ops []change
			scan(context.Background(), d.root, q, 0, d.root.len(), func(i int) bool {
				ops = append(ops, change{i, i + len(q), a.replacement.text})
				return len(ops) <= 100000
			})
			if len(ops) > 100000 {
				a.message("Too many matches to replace at once")
				return
			}
			if len(ops) > 0 {
				d.apply(ops, false)
				a.editDone()
			}
			a.message(strconv.Itoa(len(ops)) + " replacements")
			return
		}
		if c.hi()-c.lo() == len(q) && string(d.root.read(c.lo(), c.hi())) == s {
			d.typeText(a.replacement.text, false)
			a.editDone()
		}
	}
	a.searchFile(s, false)
}
func (a *app) querySelection() string {
	d := a.doc()
	if d == nil {
		return ""
	}
	c := d.main()
	if c.hi()-c.lo() >= 256 {
		return ""
	}
	s := string(d.root.read(c.lo(), c.hi()))
	if strings.ContainsAny(s, "\r\n") || d.binary() && !printableASCII(s) {
		return ""
	}
	return s
}
func (a *app) prompt(mode string) {
	a.closeHunk()
	d := a.doc()
	if d == nil || d.binary() && mode == "replace" {
		return
	}
	s := ""
	if mode == "goto" {
		if d.binary() {
			s = "0x" + strconv.FormatInt(int64(d.hexOffset()), 16)
		} else {
			s = strconv.Itoa(d.root.prefix(d.main().Head).lines + 1)
		}
	}
	if mode == "find" || mode == "replace" {
		s = a.querySelection()
	}
	a.field.set(s)
	a.replacement.set("")
	a.focus = "dialog"
	a.dialog = mode
	if a.findOpen() {
		// Leave the byte headings and first row visible while typing.
		a.findBottom = d.binary()
		a.uncoverMatch()
	}
}
func (a *app) modalKey(e event) bool {
	if a.dialog == "" {
		return false
	}
	if e.key == "Escape" {
		a.dialogPressed = noPart
		a.drag = ""
		a.dialogAction(dismissPanel)
		return true
	}
	if a.findOpen() && e.key == "F3" {
		if e.shift {
			a.dialogAction(prevMatch)
		} else {
			a.dialogAction(nextMatch)
		}
		return true
	}
	if a.dialog == "close" {
		switch e.key {
		case "S":
			a.dialogAction(closeSave)
		case "Return", "Keypad Enter", "Space":
			a.dialogAction(a.closeFocus)
		case "Tab", "Left", "Right":
			step := dialogPart(1)
			if e.key == "Left" || e.key == "Tab" && e.shift {
				step = -1
			}
			a.closeFocus = closeDiscard + (a.closeFocus-closeDiscard+step+3)%3
		case "D":
			a.dialogAction(closeDiscard)
		}
		return true
	}
	if a.findOpen() && e.ctrl && (e.key == "H" || e.key == "F") {
		a.focus = "dialog"
		if e.key == "H" && !a.doc().binary() {
			a.dialog = "replace"
			a.uncoverMatch()
		}
		a.field.set(a.field.text)
		return true
	}
	if a.dialog == "conflict" {
		d := a.doc()
		if d == nil || len(d.conflict) == 0 {
			a.dialog = ""
			a.focus = "code"
			return true
		}
		item := d.conflict[0]
		switch e.key {
		case "C":
			if d.binary() {
				copyText(hexText(item.Add))
			} else {
				copyText(string(item.Add))
			}
			a.message("Edit copied")
		case "I", "D":
			if e.key == "I" && d.binary() {
				if !a.overwriteBytes(item.Add) {
					return true
				}
			} else if e.key == "I" {
				d.typeText(string(item.Add), false)
			}
			d.conflict = d.conflict[1:]
			a.dialog = ""
			a.focus = "code"
			a.editDone()
			a.store()
		}
		return true
	}
	if e.key == "Tab" && a.dialog == "replace" {
		if a.focus == "replacement" {
			a.focus = "dialog"
		} else {
			a.focus = "replacement"
		}
		return true
	}
	if e.key == "Return" || e.key == "Keypad Enter" {
		switch a.dialog {
		case "goto":
			a.dialogAction(jumpLine)
		case "find", "replace":
			switch {
			case e.ctrl && a.dialog == "replace":
				a.dialogAction(replaceEvery)
			case e.shift:
				a.dialogAction(prevMatch)
			case a.focus == "replacement":
				a.dialogAction(replaceOne)
			default:
				a.dialogAction(nextMatch)
			}
		case "rename":
			if err := a.finishRename(); err != nil {
				a.message(err.Error())
			}
		}
		return true
	}
	a.form().key(e)
	return true
}
func (a *app) navigate(e event) {
	d := a.doc()
	t := d.root
	d.lastType = time.Time{}
	for i, c := range d.carets {
		at := c.Head
		x, y := t.xy(at, d.indent.size())
		switch e.key {
		case "Left":
			if !c.empty() && !e.shift && !e.ctrl {
				at = c.lo()
			} else if e.ctrl {
				at = t.wordLeft(at)
			} else {
				at = t.prev(at)
			}
		case "Right":
			if !c.empty() && !e.shift && !e.ctrl {
				at = c.hi()
			} else if e.ctrl {
				at = t.wordRight(at)
			} else {
				at = t.next(at)
			}
		case "Home":
			if e.ctrl {
				at = 0
			} else {
				start := t.start(y)
				at = start
				for (t.at(at) == ' ' || t.at(at) == '\t') && at < start+4096 {
					at++
				}
				if at == c.Head {
					at = start
				}
			}
		case "End":
			if e.ctrl {
				at = t.len()
			} else {
				at = t.end(y)
			}
		case "Up", "Down", "PageUp", "PageDown":
			n := 1
			if strings.HasPrefix(e.key, "Page") {
				n = max(1, a.visibleRows()-2)
			}
			if e.key == "Up" || e.key == "PageUp" {
				n = -n
			}
			at = t.offset(clamp(y+n, 0, t.lines()-1), x, d.indent.size())
		}
		if d.src.ready != nil && at >= initialPages*pageSize {
			d.pending = at
		} else {
			d.pending = -1
		}
		d.carets[i].Head = at
		if !e.shift {
			d.carets[i].Anchor = at
		}
	}
	a.reveal()
}
func (a *app) key(e event) {
	if a.picker != nil {
		a.paletteKey(e)
		return
	}
	if e.ctrl || e.key == "Escape" || e.key == "F2" {
		a.hexHigh = 0
	}
	if a.status.menu {
		if !e.ctrl && !e.alt {
			a.statusKey(e)
			return
		}
		a.status.menu = false
	}
	if a.tabRow.drag != nil {
		a.endTabDrag(false)
		if e.key == "Escape" {
			return
		}
	}
	a.stopScroll()
	a.suppressText = a.dialog == "close" || a.dialog == "conflict"
	k := e.key
	if e.ctrl && k == "," && a.dialog != "close" {
		a.toggleSettings()
		return
	}
	if a.settings != nil {
		a.settingsKey(e)
		return
	}
	d := a.doc()
	if a.modalKey(e) || a.commandKey(e) {
		return
	}
	if e.ctrl {
		switch k {
		case "Q":
			a.quit = true
			return
		case "S":
			a.saveFiles(e.shift)
			return
		case "W":
			if a.current() == nil {
				a.quit = true
			} else {
				a.removeTab(a.Active, false)
			}
			return
		case "P", "F":
			if k == "F" && !e.shift {
				a.prompt("find")
				return
			}
			a.quick = k == "P"
			query := a.search.text
			if !a.quick && a.focus == "code" {
				if selected := a.querySelection(); selected != "" {
					query = selected
				}
			}
			a.search.set(query)
			a.focus = "search"
			a.scheduleSearch()
			return
		case "H":
			a.prompt("replace")
			return
		case "G":
			a.prompt("goto")
			return
		case "R":
			if e.shift && d != nil && len(d.conflict) > 0 {
				a.prompt("conflict")
			} else {
				a.checkDisk()
				a.rebuild()
				a.scheduleSearch()
			}
			return
		case "Tab":
			if n := len(a.Tabs); n > 0 {
				step := 1
				if e.shift {
					step = -1
				}
				a.switchTab((a.Active + n + step) % n)
			}
			return
		case "=", "+", "-", "0":
			z := a.Font + 1
			if k == "-" {
				z = a.Font - 1
			}
			if k == "0" {
				z = a.prefs.FontSize
			}
			a.Font = clamp(z, 10, 36)
			a.fonts()
			a.reveal()
			return
		}
	}
	if k == "Escape" {
		if a.changes.open != nil {
			a.closeHunk()
			return
		}
		if a.searchMode() || a.focus == "search" {
			a.clearSearch()
			return
		}
		a.focus = "code"
		if d != nil {
			if d.binary() {
				d.set(point(d.hexOffset()))
			} else {
				d.set(point(d.main().Head))
			}
		}
		return
	}
	if k == "F2" {
		name := a.activeName()
		if a.focus == "tree" && a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
			name = a.entries[a.treeSelect].name
		}
		a.rename(name)
		return
	}
	if a.focus == "search" {
		switch k {
		case "Down", "Up":
			delta := 1
			if k == "Up" {
				delta = -1
			}
			for i := a.resultSelect + delta; i >= 0 && i < len(a.results); i += delta {
				if !a.results[i].group {
					a.resultSelect = i
					a.sidebarList().reveal(i, 1)
					break
				}
			}
		case "Return", "Keypad Enter":
			a.jump(a.resultSelect)
		default:
			old := a.search.text
			a.search.key(e)
			if old != a.search.text {
				a.scheduleSearch()
			}
		}
		return
	}
	if a.focus == "tree" {
		if len(a.entries) == 0 {
			return
		}
		i := clamp(a.treeSelect, 0, len(a.entries)-1)
		switch k {
		case "Down":
			i = min(i+1, len(a.entries)-1)
		case "Up":
			i = max(0, i-1)
		case "Return", "Right", "Left":
			if k == "Return" || a.entries[i].dir && a.Expanded[a.entries[i].name] == (k == "Left") {
				a.openEntry(i)
			}
			return
		}
		a.treeSelect = i
		a.sidebarList().reveal(i, 0)
		return
	}
	if d == nil {
		return
	}
	if k == "Left" || k == "Right" || k == "Up" || k == "Down" || k == "PageUp" || k == "PageDown" || k == "Home" || k == "End" {
		if d.binary() {
			a.hexHigh = 0
			a.navigateHex(e)
		} else {
			a.navigate(e)
		}
		return
	}
	if d.binary() {
		switch {
		case e.ctrl && k == "A":
			d.set(cursor{0, d.root.len()})
		case e.ctrl && (k == "Z" || k == "Y"):
			version := d.version
			d.history(e.shift || k == "Y")
			if version != d.version {
				a.editDone()
			}
		case e.ctrl && k == "V":
			a.typeBytes(clipboard())
		case e.ctrl && k == "C":
			if text, err := d.hexSelection(); err != nil {
				a.message(err.Error())
			} else {
				copyText(text)
			}
		case k == "Tab":
			a.hexHigh = 0
			d.asciiColumn = !d.asciiColumn
		case k == "Backspace":
			if a.hexHigh != 0 {
				a.hexHigh = 0
			} else {
				a.navigateHex(event{key: "Left"})
			}
		}
		return
	}
	version := d.version
	if e.ctrl {
		switch k {
		case "A":
			d.set(cursor{0, d.root.len()})
		case "Z", "Y":
			d.history(e.shift || k == "Y")
		case "C", "X":
			text := d.selection()
			if text != "" {
				copyText(text)
				if k == "X" {
					d.typeText("", false)
				}
			}
		case "V":
			text := strings.ReplaceAll(clipboard(), "\r\n", "\n")
			if text != "" {
				d.typeText(strings.ReplaceAll(text, "\n", d.eol), false)
			}
		case "D":
			if err := d.nextOccurrence(); err != nil {
				a.message(err.Error())
			}
			a.reveal()
		case "/":
			d.lineEdit(false, true)
		case "Backspace", "Delete":
			d.erase(k == "Backspace", true)
		}
	} else {
		switch k {
		case "Return", "Keypad Enter":
			d.typeText("\n", false)
		case "Tab":
			d.lineEdit(e.shift, false)
		case "Backspace", "Delete":
			d.erase(k == "Backspace", false)
		}
	}
	if d.version != version {
		a.editDone()
	}
}
