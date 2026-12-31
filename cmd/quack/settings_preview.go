package main

import "strings"

const themeTileHeight = 82

// Keep the gallery one row tall even for large theme packs. Its first tile
// opens the searchable list of installed themes and shows the selected pack.
func (a *app) themeGallery(c settingsColumn) {
	s := a.settings
	if s.searchingThemes() {
		a.preferencePicker(box{c.x, c.y, c.w, a.filterHeight()}, themeFamily)
		return
	}
	n, gap := len(themes), c.gap()
	if len(a.extensions.themes) > 0 {
		n++
	}
	tile := func(i int) box {
		left := c.x + i*(c.w+gap)/n
		right := c.x + (i+1)*(c.w+gap)/n - gap
		return box{left, c.y, right - left, themeTileHeight}
	}
	if n > len(themes) {
		t, label := a.palette, "Installed"
		selected := a.prefs.Pack.ID != ""
		if selected {
			t = a.prefs.Pack.palette()
			_, label, _ = strings.Cut(t.name, ": ")
			if label == "" {
				label = t.name
			}
		}
		a.themeTile(tile(0), themeFamily, t, label, selected)
	}
	for i := range themes {
		t := &themes[i]
		a.themeTile(tile(i+n-len(themes)), firstTheme+setting(i), t, t.name, a.prefs.Theme == t.name)
	}
}

func (a *app) themeTile(b box, id setting, t *palette, name string, selected bool) {
	edge, n := a.border, 1
	if a.control(id, b) {
		edge = a.dim
	}
	if selected {
		edge, n = a.blue, 2
		a.halo(b, 8, 3, edge.opacity(38))
	}
	if a.settings.pressed == id {
		b.y++
	}
	inner, r := a.bordered(b, 8, n, edge, t.bg)
	a.lightPixels(inner, r, t.blue.opacity(45))
	unit := max(1, (b.w-26)/25)
	for i, col := range []ink{t.purple, t.function, t.green, t.teal, t.gold} {
		x, y := b.x+11, b.y+9+i*8
		if i > 0 && i < 4 {
			x += 3 * unit
		}
		w := []int{6, 9, 5, 8, 7}[i] * unit
		a.rounded(box{x, y, w, 4}, 2, col)
		if i != 4 {
			a.rounded(box{x + w + 4, y, []int{11, 5, 10, 4}[i] * unit, 4}, 2, []ink{t.function, t.gold, t.dim, t.green}[i])
		}
	}
	line := a.drawRect(box{b.x, b.y + 52, b.w, 1})
	row := box{inner.x, line.y, inner.w, inner.y + inner.h - line.y}
	a.roundedPixels(row, r, t.pane)
	a.emit(row.x, row.y, row.w, r, -1, 0, t.pane)
	a.emit(row.x, row.y, row.w, 1, -1, 0, t.border)
	room := b.w - 18
	if id == themeFamily {
		a.icon(iconDown, b.x+b.w-15, b.y+66, t.fg)
		room -= 16
	} else if selected {
		a.icon(iconCheck, b.x+b.w-16, b.y+66, t.fg)
		room -= 18
	}
	a.note(b.x+9, b.y+71, a.fitName(&a.small, name, room), t.fg)
}

func (a *app) previewHeight(status bool) int {
	h := a.barHeight() + 4*a.lh + 26
	if status {
		h += 26
	}
	return h
}

func (a *app) settingsPreview(c settingsColumn, status bool) {
	s := a.settings
	b := box{c.x, c.y, c.w, a.previewHeight(status)}
	a.outlined(b, 8, a.border, a.bg)
	bar := a.barHeight()
	a.rounded(box{b.x + 1, b.y + 1, b.w - 2, bar - 1}, 7, a.top)
	a.fill(b.x+1, b.y+bar/2, b.w-2, bar/2, a.top)
	a.bottomLine(b.x+1, b.y+bar, b.w-2, a.border)
	// Use the very same tab profile and mask as the title bar while dragging.
	profile := s.tabs.profile
	selected := 0
	lines := [...]string{"const greet = name => {", "    const message = \"Hello 🦆\"", "    if (name != null) print(message, name)", "}"}
	kind, language := jsCode, "JavaScript"
	if s.preferences.notes {
		selected = 1
		lines = [...]string{"# Release notes", "", "- Preview the **theme** as you type.", "- Adjust the font size and line height."}
		kind, language = markdown, "Markdown"
	}
	width := min(136+2*profile.pad, (b.w-12+profile.overlap)/2)
	for _, i := range []int{1 - selected, selected} {
		tab := box{b.x + 5 + i*(width-profile.overlap), b.y + tabTop, width, bar - tabTop}
		target := tab
		if i != selected {
			target.w -= profile.overlap
			if i == 1 {
				target.x += profile.overlap
			}
		}
		over := a.control(sampleCode+setting(i), target)
		fg := a.tabFace(profile, tab, a.bg, tabLook{selected: i == selected, hover: over})
		content := profile.content(tab)
		y := tab.y + tab.h/2 + 4
		a.label(&a.caption, content.x+19, y, []string{"JS", "M"}[i], []ink{a.gold, a.teal}[i])
		a.note(content.x+42, y, []string{"greet.js", "notes.md"}[i], fg)
	}
	top := b.y + bar + 12
	old := a.clip
	a.clip.x, a.clip.w = b.x+12, b.w-24
	if a.prefs.Minimap && b.w > len(lines[2])*a.cw+154 {
		w := min(a.prefs.MinimapWidth*2/3, b.w/6)
		x := b.x + b.w - w
		a.leftLine(x, top, 4*a.lh, a.border)
		// Match the indentation and length of the four sample lines.
		for i, line := range lines {
			advance := max(1, (w-12)*100/44)
			offset := 0
			for j, word := range strings.Split(line, " ") {
				if word != "" {
					length := max(2, len(word)*advance/100)
					a.fill(x+6+offset*advance/100, top+3+i*5, length, 2, []ink{a.purple, a.function, a.dim, a.green, a.gold}[(i+j)%5].opacity(186))
				}
				offset += len(word) + 1
			}
		}
		a.clip.w -= w
	}
	for i, line := range lines {
		y := top + i*a.lh
		baseline := y + a.codeBaseline(a.prefs.FontSize)
		if i == 1 && a.prefs.HighlightLine {
			a.fill(b.x, y, b.w, a.lh, a.lineBG)
		}
		x := b.x + 20
		if a.prefs.LineNumbers {
			fg := a.muted
			if i == 1 {
				fg = a.fg
			}
			a.char(&a.code, rune('1'+i), x, baseline, fg)
			x += a.cw + 18
		}
		if a.prefs.IndentGuides {
			a.drawGuides(x, y, 4, indentDepth([]byte(line), 4))
		}
		a.codeText([]byte(line), x, x, baseline, 4, syntax{kind: kind}, true)
	}
	a.clip = old
	if status {
		colors := a.palette
		name := "Quack"
		if a.session != nil && a.welcome == nil {
			colors = a.statusPalette()
			name = a.title()
		}
		y := b.y + b.h - 27
		a.rounded(box{b.x + 1, y, b.w - 2, 26}, 7, colors.top)
		a.fill(b.x+1, y, b.w-2, 10, colors.top)
		a.note(b.x+12, y+17, a.fitName(&a.small, name, b.w-160), colors.fg)
		a.noteRight(b.x+b.w-12, y+17, language, colors.fg)
	}
}
