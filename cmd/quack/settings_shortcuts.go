package main

import (
	"slices"
	"strconv"
	"strings"
)

// Three controls for each command, in the order of shortcutCommands.
const (
	editShortcut setting = iota
	removeShortcut
	restoreShortcut
	shortcutParts
)

const (
	shortcutRow = 36
	modeH       = 50 // the keyboard mode and its gap
	filterGap   = 12
)

type shortcutPage struct {
	filter    input
	filterBox box
	filterTop int     // offset of the filter in the page
	listTop   int     // rows above this are behind the filter
	recording setting // the row that waits for keys
	strokes   []string
	hint      string // why the last stroke doesn't work
}

func (id setting) shortcut() (command int, part setting, ok bool) {
	id -= firstShortcut
	return int(id / shortcutParts), id % shortcutParts, id >= 0
}

func shortcutSetting(i int, part setting) setting {
	return firstShortcut + setting(i)*shortcutParts + part
}

// The filter, while it has the focus.
func (a *app) shortcutField() *input {
	if s := a.settings; s != nil && s.group == shortcutSettings && s.focus == shortcutFilter && s.keys.recording == 0 {
		return &s.keys.filter
	}
	return nil
}

// Start filtering on the first letter, except where Vim uses it to move.
func (a *app) settingsText() (handled bool) {
	s := a.settings
	if s == nil {
		return false
	}
	if s.keys.recording != 0 {
		return true
	}
	if s.group == shortcutSettings && s.focus == 0 && a.prefs.KeyboardMode != vimMode {
		s.focus = shortcutFilter
	}
	return false
}

func (a *app) filterShortcuts() {
	s := a.settings
	a.stopScroll()
	// Keep the filter where it is and show the best matches below it.
	s.scroll = min(s.scroll, position(s.keys.filterTop))
	a.paint = true
}

// Match words in the name or the shortcut, so "tab", "ctrl+k" and "f3" work.
func (a *app) matchingShortcuts() []int {
	q := strings.ReplaceAll(strings.ToLower(a.settings.keys.filter.text), " + ", "+")
	words := strings.Fields(q)
	list := make([]int, 0, len(shortcutCommands))
	for i, c := range shortcutCommands {
		text := strings.ToLower(c.name + " " + strings.Join(a.shortcutsFor(i), " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			list = append(list, i)
		}
	}
	return list
}

// Returns whether the stroke belongs to the shortcut being recorded.
func (a *app) recordStroke(e event) bool {
	if a.settings == nil || a.settings.keys.recording == 0 {
		return false
	}
	k := &a.settings.keys
	plain := !e.ctrl && !e.alt && !e.shift
	a.paint = true
	switch {
	case modifierKey(e.key):
	case e.key == "Escape":
		a.stopRecording()
	case plain && (e.key == "Return" || e.key == "Keypad Enter") && len(k.strokes) > 0:
		i, _, _ := k.recording.shortcut()
		s := strings.Join(k.strokes, " ")
		a.stopRecording()
		a.shortcutSaved(a.setShortcut(i, s))
	case e.altGr:
		k.hint = "Alt Gr types characters. Use Ctrl or the left Alt."
	default:
		if len(k.strokes) == 2 {
			k.strokes = nil
		}
		if len(k.strokes) == 0 && !e.startsShortcut() {
			k.hint = "Start with Ctrl, Alt or a function key"
			return true
		}
		k.hint = ""
		k.strokes = append(k.strokes, e.stroke())
	}
	return true
}

func (a *app) stopRecording() {
	k := &a.settings.keys
	k.recording, k.strokes, k.hint = 0, nil, ""
}

func (a *app) shortcutSaved(err error) {
	s := a.settings
	s.problem = ""
	if err != nil {
		s.problem = "Could not save shortcuts · " + err.Error()
	}
	a.paint = true
}

func (a *app) changeShortcut(id setting) {
	i, part, _ := id.shortcut()
	switch part {
	case editShortcut:
		a.stopRecording()
		a.settings.focus, a.settings.keys.recording = id, id
		a.settings.keys.strokes = nil
		a.stopScroll()
	case removeShortcut:
		a.shortcutSaved(a.setShortcut(i, ""))
	case restoreShortcut:
		a.shortcutSaved(a.resetShortcut(i))
	}
}

// Keys for the filter and the rows. The rest work as in the other groups.
func (a *app) shortcutKey(e event) bool {
	s := a.settings
	if s.group != shortcutSettings {
		return false
	}
	if e.ctrl && !e.alt && !e.shift && e.key == "F" {
		s.focus = shortcutFilter
		s.keys.filter.selectAll()
		return true
	}
	rows := a.matchingShortcuts()
	focus := func(id setting) {
		s.focus = id
		a.revealSetting(id)
	}
	if s.focus == shortcutFilter {
		f := &s.keys.filter
		switch e.key {
		case "Tab", "PageUp", "PageDown":
			return false
		case "Escape":
			if f.text == "" {
				return false
			}
			f.set("")
			a.filterShortcuts()
		case "Up":
		case "Down", "Return", "Keypad Enter":
			if len(rows) > 0 {
				focus(shortcutSetting(rows[0], editShortcut))
			}
		default:
			before := f.text
			f.key(e)
			if f.text != before {
				a.filterShortcuts()
			}
		}
		return true
	}
	i, part, ok := s.focus.shortcut()
	if !ok || e.key != "Up" && e.key != "Down" {
		return false
	}
	at := slices.Index(rows, i)
	if e.key == "Up" {
		at--
	} else {
		at++
	}
	if at < 0 {
		focus(shortcutFilter)
	} else if at < len(rows) {
		next := shortcutSetting(rows[at], part)
		if !slices.ContainsFunc(s.controls, func(c settingControl) bool { return c.id == next }) {
			next = shortcutSetting(rows[at], editShortcut)
		}
		focus(next)
	}
	return true
}

func (c settingsColumn) presetRows() int {
	if c.w < 640 {
		return 2
	}
	return 1
}

func (a *app) filterHeight() int { return max(38, a.fieldLine()+10) }

func (c settingsColumn) filterTop() int { return modeH + 26 + c.presetRows()*46 + 6 }

func (a *app) shortcutsHeight(c settingsColumn) int {
	return c.filterTop() + a.filterHeight() + filterGap + max(1, len(a.matchingShortcuts()))*shortcutRow
}

func (a *app) keyboardModeSetting(c settingsColumn) {
	gap := c.gap()
	a.label(&a.strong, c.x, c.y+24, "Keyboard mode", a.fg)
	bw := min(128, (c.w-128-2*gap)/3)
	for i, name := range keyboardModes {
		id := firstKeyboard + setting(i)
		b := box{c.x + c.w - 3*bw - 2*gap + i*(bw+gap), c.y, bw, 38}
		fg := a.actionFace(b, actionRadius, chosenAction(name == a.prefs.KeyboardMode), a.control(id, b), a.settings.pressed == id)
		a.iconLabel(b, keyboardModeIcons[name], name, fg)
	}
}

func (a *app) shortcutSettings(c settingsColumn) {
	s, gap := a.settings, c.gap()
	k := &s.keys
	page := c.y
	k.filterTop = settingsTop + c.filterTop() - 8

	// The filter stays below the title bar while the rows scroll behind it.
	top := a.barHeight()
	field := box{c.x, page + c.filterTop(), c.w, a.filterHeight()}
	stuck := field.y < top+8
	k.listTop = 0
	if stuck {
		field.y = top + 8
		k.listTop = field.y + field.h + 8
	}
	k.filterBox = box{field.x + 36, field.y + 3, field.w - 100, field.h - 6}
	a.control(shortcutFilter, field)

	a.keyboardModeSetting(c)
	c.y += modeH
	a.label(&a.strong, c.x, c.y+14, "Preset", a.fg)
	note := "Your own changes stay on top of any preset."
	if a.prefs.customKeys() {
		note = "Your own changes come first, then " + a.prefs.KeyboardMode + ", then the preset."
	}
	a.note(c.x+66, c.y+14, a.fitName(&a.small, note, c.w-66), a.dim)
	c.y += 26
	perRow := (len(shortcutPresets) + c.presetRows() - 1) / c.presetRows()
	for i, name := range shortcutPresets {
		left := i % perRow * (c.w + gap) / perRow
		right := (i%perRow+1)*(c.w+gap)/perRow - gap
		b := box{c.x + left, c.y + i/perRow*46, right - left, 38}
		id := firstPreset + setting(i)
		fg := a.actionFace(b, actionRadius, chosenAction(name == a.prefs.Shortcuts), a.control(id, b), s.pressed == id)
		label := a.fitName(&a.ui, presetTitle(name), b.w-10)
		a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+24, label, fg)
	}

	rows := a.matchingShortcuts()
	c.y = page + c.filterTop() + field.h + filterGap
	clip := a.clip
	if stuck {
		a.clip = box{0, k.listTop, a.w, a.h - k.listTop}
	}
	if len(rows) == 0 {
		a.text(c.x+2, c.y+24, "No matching commands", a.dim)
	}
	for _, i := range rows {
		a.shortcutRow(i, c)
		c.y += shortcutRow
	}
	a.clip = clip

	shift := a.shiftY
	if stuck {
		a.shiftY = scrollShift{}
	}
	focused := a.shortcutField() != nil && !s.open
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.well(field, actionRadius, edge, focused)
	mid := field.y + field.h/2
	a.icon(iconSearch, field.x+19, mid, a.dim)
	a.inputBox(&k.filter, k.filterBox, "Filter by command or shortcut", focused)
	count := strconv.Itoa(len(rows))
	a.note(field.x+field.w-14-a.width(&a.small, count), mid+4, count, a.dim)
	a.shiftY = shift
}

func (a *app) shortcutRow(i int, c settingsColumn) {
	s := a.settings
	k, m := &s.keys, a.keymap()
	id := shortcutSetting(i, editShortcut)
	b := box{c.x + c.w - 56 - clamp(c.w*3/10, 160, 220), c.y + 2, clamp(c.w*3/10, 160, 220), shortcutRow - 4}
	over := a.control(id, b)
	labels := a.shortcutsFor(i)
	_, custom := m.custom[shortcutCommands[i].name]
	remove, restore := id+removeShortcut, id+restoreShortcut
	r := box{b.x + b.w + 2, b.y, 26, b.h}
	overRemove := len(labels) > 0 && a.control(remove, r)
	r2 := box{r.x + 27, r.y, r.w, r.h}
	overRestore := custom && a.control(restore, r2)
	if c.y > a.h || c.y+shortcutRow < a.barHeight() {
		return // still reachable with Tab
	}

	room := b.x - c.x - 14
	name := shortcutCommands[i].name
	if k.recording == id {
		note, tint := "Press the keys, then Enter. Esc cancels.", a.dim
		if k.hint != "" {
			note, tint = k.hint, a.red
		} else if len(k.strokes) > 0 {
			note = "Enter to save, Esc to cancel"
			if list := m.conflicts(i, strings.Join(k.strokes, " ")); len(list) > 0 {
				note, tint = "Enter replaces "+shortcutCommands[list[0]].name, a.gold
				if n := len(list) - 1; n > 0 {
					note += " and " + strconv.Itoa(n) + " more"
				}
			}
		}
		a.text(c.x, c.y+15, a.fitName(&a.ui, name, room), a.fg)
		a.note(c.x, c.y+31, a.fitName(&a.small, note, room), tint)
		a.well(b, actionRadius, a.blue, true)
		label := strings.Join(k.strokes, " ")
		if len(k.strokes) < 2 {
			label = strings.TrimSpace(label + " …")
		}
		label = a.fitName(&a.ui, label, b.w-12)
		a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+21, label, a.blue)
		return
	}
	a.text(c.x, c.y+23, a.fitName(&a.ui, name, room), a.fg)
	fg := a.actionFace(b, actionRadius, plainAction, over, s.pressed == id)
	label := "Not set"
	if len(labels) == 0 {
		fg = a.muted
	} else {
		label = labels[0]
		// Show as many alternatives as fit.
		for _, next := range labels[1:] {
			if all := label + " or " + next; a.width(&a.ui, all) <= b.w-12 {
				label = all
			}
		}
		if custom {
			fg = a.blue
		}
	}
	label = a.fitName(&a.ui, label, b.w-12)
	a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+21, label, fg)
	if len(labels) > 0 {
		a.toolIcon(r.toolSquare(), iconSmallClose, overRemove, false)
	}
	if custom {
		a.toolIcon(r2.toolSquare(), iconReset, overRestore, false)
	}
}
