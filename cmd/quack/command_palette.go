package main

import (
	"sort"
	"strconv"
	"strings"
)

type commandPalette struct {
	auth         *authPrompt
	submit       func(string)
	choose       func(int)
	cancel       func() // stops the read that fills the list
	field        input
	hint         string
	empty        string
	loadingSync  bool
	profile      string
	focus        string
	all, matches []command
	choiceIcons  map[string]symbol
	choiceNotes  []string
	gitNames     []string
	selected     int
	row          position
	pressed      menuPress
	keyboard     bool
	compact      bool
}

func (a *app) openCommands() {
	p := &commandPalette{focus: a.focus, hint: "Type a command"}
	d := a.doc()
	for _, c := range commands {
		if (c.id == toggleWordWrap || c.id == defaultWordWrap) && a.wrapPath() == "" {
			continue
		}
		if (c.id == restoreHead || c.id == restoreIndex) && (a.remote != nil || a.comparison != nil) {
			continue
		}
		if a.remote != nil {
			switch c.id {
			case nextChange, prevChange, toggleChange:
				if a.comparison == nil {
					continue
				}
			case copyOriginal, changedFiles, openFolder, nextChangedFile, prevChangedFile, toggleGitView:
				continue
			}
		}
		if c.available(d) && (c.key != "W" || a.current() != nil) {
			if c.id == existingKey && !d.binary() && (c.key == "C" || c.key == "X") {
				c.name += " Selection or Current Line"
			}
			if d.binary() && c.id == existingKey && c.key == "G" {
				c.name = "Go to Hex Offset or Percentage"
			} else if d.binary() && c.id == copyLocation {
				c.name = "Copy Binary Location"
			}
			p.all = append(p.all, c)
		}
	}
	if a.syncUI.editor != nil {
		p.all = append([]command{
			{"Merge: Use Current Version", "1", alt, mergeUseCurrent},
			{"Merge: Use Incoming Version", "2", alt, mergeUseIncoming},
			{"Merge: Use Both Versions", "3", alt, mergeUseBoth},
			{"Merge: Undo", "Z", ctrl, mergeUndo},
			{"Merge: Next Conflict", "F7", 0, mergeNext},
			{"Merge: Previous Conflict", "F7", shift, mergePrevious},
			{"Merge: Save Result", "S", ctrl, mergeSave},
			{"Merge: Mark Resolved", "Return", ctrl, mergeResolve},
		}, p.all...)
	}
	if a.conflictsShown() {
		p.all = append(p.all, command{name: "Git: Resolve Conflicts", id: resolveConflicts})
	}
	if a.remote == nil && a.git.branch != "" {
		p.all = append(p.all, command{name: "Git: Checkout Branch", id: checkoutBranch})
		p.all = append(p.all, command{name: "Git: Toggle Branch Panel", id: toggleGraph})
		p.all = append(p.all, command{name: "Git: Search History", id: searchCommits})
		p.all = append(p.all, command{name: "Git: Merge Branch", id: mergeOther})
		p.all = append(p.all, command{name: "Git: Rebase onto Branch", id: rebaseOnto})
		p.all = append(p.all, command{name: "Git: Interactive Rebase", id: rebaseEdit})
		p.all = append(p.all, command{name: "Git: Amend Last Commit", id: amendCommit})
		p.all = append(p.all, command{name: "Git: Undo Last Commit", id: undoLastCommit})
		p.all = append(p.all, command{name: "Git: Stash Changes", id: stashWork})
		p.all = append(p.all, command{name: "Git: Stashes", id: listStashes})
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
		p.all = append(p.all, command{"Switch to Tab " + n + " · " + t.label(), n, ctrl, tabNumber})
	}
	a.showPicker(p)
}

func (a *app) showPicker(p *commandPalette) {
	p.profile = a.prefs.KeyboardMode
	a.picker = p
	a.filterCommands()
	a.focus = "commands"
	a.paint = true
}

func (a *app) filterCommands() {
	// A pending scroll belongs to the old results, even if the new list
	// is long enough to contain its destination.
	a.stopScroll()
	a.arrow, a.drag = arrowMotion{}, ""
	p := a.picker
	p.keyboard = true
	q := strings.ToLower(strings.TrimSpace(p.field.text))
	p.selected, p.row, p.pressed = 0, 0, 0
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
	a.stopScroll()
	a.arrow = arrowMotion{}
	a.picker = nil
	a.drag = ""
	a.focus = p.focus
	a.paint = true
	if !run && p.auth != nil {
		p.auth.reply <- ""
		if a.syncUI.cancel != nil {
			a.syncUI.cancel()
		}
	}
	if !run && p.cancel != nil {
		p.cancel()
	}
	if run && p.submit != nil {
		a.focus = "code"
		p.submit(p.field.text)
		return
	}
	if run && len(p.matches) > 0 {
		c := p.matches[p.selected]
		// Leaving the project remembers what had the focus.
		if c.id != newFile && c.id != newFolder && c.id != switchProject && (c.id != existingKey || c.key != "Q") {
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
	panel, field, list, track box
	scroll                    scrollList
}

func (a *app) commandLayout() commandLayout {
	p := a.picker
	y := a.barHeight() + min(28, a.h/24)
	extra := max(0, a.fieldLine()+8-34)
	rows := max(1, min(10, (a.h-y-80-extra)/commandHeight, len(p.matches)))
	w := min(558, a.w-32)
	if p.compact {
		w = min(w, max(280, a.Width))
	}
	b := box{(a.w - w) / 2, y, w, 64 + extra + rows*commandHeight}
	l := commandLayout{
		panel: b,
		field: box{b.x + 36, b.y + 10, w - 106, 32 + extra},
		list:  box{b.x + 8, b.y + 56 + extra, w - 16, rows * commandHeight},
	}
	l.scroll = scrollList{
		header: l.list.y, pos: &p.row, stride: commandHeight, height: l.list.h,
		count: len(p.matches), motion: &a.wheel,
	}
	l.scroll.bound()
	if l.scroll.limit() > 0 {
		const gap, outset = 5, scrollArrowOutset
		l.track = box{l.list.x + l.list.w - scrollW, l.list.y - outset, scrollW, l.list.h + 2*outset}
		l.list.w -= scrollW + gap
	}
	return l
}

func (l commandLayout) scrollbar() scrollList {
	return l.scroll.withTrack(l.track)
}

func (l commandLayout) hit(x, y int) int {
	if l.list.has(x, y) && y >= l.scroll.origin() {
		if i := l.scroll.index(y); i < l.scroll.count {
			return i
		}
	}
	return -1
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
			a.stopWheel()
			s := a.commandLayout().scroll
			switch e.key {
			case "Up":
				p.selected = (p.selected + n - 1) % n
			case "Down":
				p.selected = (p.selected + 1) % n
			case "PageUp", "PageDown":
				page := e.pageDirection() * s.pageRows()
				p.selected = clamp(p.selected+page, 0, n-1)
				a.scrollPage(s, page)
			}
			a.revealRow(s, p.selected, 0)
		}
	default:
		before := p.field.text
		p.field.key(e)
		if before != p.field.text {
			a.filterCommands()
		}
	}
}

func (a *app) paletteMouse(e event) {
	p := a.picker
	l := a.commandLayout()
	i := l.hit(e.x, e.y)
	field := l.field.has(e.x, e.y)
	switch e.kind {
	case evWheel:
		if l.scroll.limit() > 0 {
			p.keyboard = false
			a.scroll(e)
		}
	case evMouse:
		icon := cursorArrow
		if field {
			icon = cursorText
		} else if i >= 0 && !e.settled {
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
		if p.pressed.clicked(e, i+1) {
			p.selected = i
			a.finishCommands(true)
		} else if e.kind == evDown && e.button == 1 {
			a.stopScroll()
			if l.track.has(e.x, e.y) {
				p.keyboard = false
				a.dragButton = e.button
				a.startDrag(l.scrollbar(), e.y, "commands")
			} else if field {
				p.keyboard = true
				a.clickInput(&p.field, l.field, e)
			} else if i >= 0 {
				p.keyboard = false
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

func (a *app) emptyPickerMessage() string {
	p := a.picker
	switch {
	case p.loadingSync:
		if label := a.syncUI.visibleLabel(); label != "" {
			return label + "…"
		}
		return ""
	case p.empty != "":
		return p.empty
	case p.gitNames != nil:
		return "No matching files"
	case p.submit != nil:
		return p.hint + " · Enter to confirm"
	default:
		return "No matching commands"
	}
}

func (a *app) drawCommands() {
	p := a.picker
	l := a.commandLayout()
	s := l.scroll
	if s.count > 0 {
		if p.keyboard {
			a.revealRow(s, p.selected, 0)
		} else if i := l.hit(a.mx, a.my); a.drag == "" && i >= 0 {
			// A stationary pointer can cross rows as the list animates.
			p.selected = i
		} else {
			p.selected = clamp(p.selected, s.index(l.list.y+commandHeight/2), s.index(l.list.y+l.list.h-commandHeight/2))
		}
	}
	b := l.panel
	a.full()
	a.panel(b, 12)
	mid := l.field.y + l.field.h/2
	a.well(box{b.x + 10, b.y + 9, b.w - 20, l.field.h + 2}, 7, a.blue, true)
	a.icon(iconRight, b.x+21, mid, a.blue)
	if p.auth != nil {
		var f input
		f.set(strings.Repeat("*", len(p.field.text)))
		f.at = p.field.at
		f.anchor = p.field.anchor
		a.inputBox(&f, l.field, p.hint, true)
	} else {
		a.inputBox(&p.field, l.field, p.hint, true)
	}
	n := len(p.matches)
	count := strconv.Itoa(n)
	if n > 0 {
		count = strconv.Itoa(p.selected+1) + " / " + count
	}
	a.note(b.x+b.w-18-a.width(&a.small, count), mid+4, count, a.dim)
	a.divider(b.x+12, l.list.y-7, b.w-24)
	if n == 0 {
		a.text(l.list.x+12, l.list.y+21, a.emptyPickerMessage(), a.dim)
		return
	}
	a.clip = l.list
	a.shiftY = s.shift(a.scale)
	for i := s.index(l.list.y - 1); i < n; i++ {
		r := box{l.list.x, s.origin() + i*commandHeight, l.list.w, commandHeight}
		if r.y > l.list.y+l.list.h {
			break
		}
		c := p.matches[i]
		keyColor := a.dim
		if i == p.selected {
			a.menuHighlight(r, a.blue, p.keyboard, int(p.pressed) == i+1)
			keyColor = a.blue
		}
		x, width := r.x+12, r.w-24
		if icon, ok := p.choiceIcons[c.name]; ok {
			a.icon(icon, x+10, r.y+r.h/2, a.fg)
			x += 28
			width -= 28
		}
		if p.choiceNotes != nil {
			index, _ := strconv.Atoi(c.key)
			note := p.choiceNotes[index]
			w := a.width(&a.small, note)
			a.note(r.x+r.w-12-w, r.y+20, note, keyColor)
			width -= w + 10
		} else if key := profileShortcut(p.profile, c.shortcut()); key != "" {
			w := a.keycap(r.x+r.w-10, r.y+16, key, keyColor)
			width -= w + 10
		}
		a.label(&a.ui, x, r.y+21, a.fitName(&a.ui, c.name, width), a.fg)
	}
	a.shiftY = scrollShift{}
	a.full()
	a.drawScrollbar(l.scrollbar(), l.track.x+l.track.w, a.drag == "commands" || l.track.has(a.mx, a.my))
}
