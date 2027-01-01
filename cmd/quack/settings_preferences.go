package main

import (
	"strconv"
	"strings"
)

type preferenceCategory int

const (
	themeFonts preferenceCategory = iota
	interfaceTabs
	editorPreferences
	codeAssistance
	gitTools
)

var preferenceCategories = [...]struct {
	name string
	icon symbol
}{
	themeFonts:        {"Theme & fonts", iconPalette},
	interfaceTabs:     {"Interface & tabs", iconPanelLeft},
	editorPreferences: {"Editor", iconEditor},
	codeAssistance:    {"Code assistance", iconCode},
	gitTools:          {"Git & tools", iconWrench},
}

type preferencePage struct {
	category    preferenceCategory
	query       input // independent of the font and theme picker
	field, menu box
	notes       bool
	rows        []preferenceRow
}

func (id setting) preferenceNav() bool { return id >= preferenceFilter && id < firstPreset }

func (a *app) showCategory(category preferenceCategory) {
	a.showSettings(preferencesSettings)
	a.closeSettingsMenu()
	s := a.settings
	s.preferences.category = category
	s.preferences.query.set("")
	s.focus, s.pressed = 0, 0
	a.filterSettings()
}

func (a *app) preferenceAction(id setting) {
	s := a.settings
	switch id {
	case preferenceFilter:
		s.focus = id
	case clearPreferenceFilter:
		s.preferences.query.set("")
		s.focus = preferenceFilter
		a.filterSettings()
	case categorySetting:
		var names []string
		for _, c := range preferenceCategories {
			names = append(names, c.name)
		}
		a.choices("Preferences", names, func(i int) { a.showCategory(preferenceCategory(i)) })
	default:
		a.showCategory(preferenceCategory(id - firstCategory))
	}
}

func (a *app) preferenceKey(e event) bool {
	s := a.settings
	if s.group != preferencesSettings {
		return false
	}
	f := &s.preferences.query
	if e.key == "Escape" && f.text != "" {
		a.preferenceAction(clearPreferenceFilter)
		return true
	}
	if s.focus >= firstCategory && s.focus < firstPreset && (e.key == "Up" || e.key == "Down") {
		step := setting(1)
		if e.key == "Up" {
			step = -1
		}
		s.focus = max(firstCategory, min(s.focus+step, firstPreset-1))
		return true
	}
	if s.focus != preferenceFilter {
		return false
	}
	switch e.key {
	case "Tab", "PageUp", "PageDown":
		return false
	case "Escape":
		s.focus = 0
	case "Down", "Return", "Keypad Enter":
		for _, c := range s.controls {
			if c.id.preferenceNav() || c.id == sampleCode || c.id == sampleNotes {
				continue
			}
			s.focus = c.id
			if c.id == themeFamily || c.id == firstTheme {
				for i, t := range themes {
					if strings.EqualFold(t.name, strings.TrimSpace(f.text)) {
						s.focus = firstTheme + setting(i)
						break
					}
				}
			}
			a.revealSetting(s.focus)
			break
		}
	case "Up":
	default:
		before := f.text
		f.key(e)
		a.fieldChanged(f, before)
	}
	return true
}

// Navigation stays outside the scrolled content. A compact chooser replaces
// the sidebar when either dimension is too small to keep all five rows visible.
func (a *app) preferenceRail() int {
	width := clamp(a.w/4, 220, 254)
	if a.w-width < 554 || a.h-a.barHeight() < a.filterHeight()+54+len(preferenceCategories)*44 {
		return 0
	}
	return width
}

func (a *app) settingsTop() int {
	h := a.barHeight()
	if a.settings.group == preferencesSettings && a.preferenceRail() == 0 {
		h += a.filterHeight() + 24
	}
	return h
}

func (a *app) preferenceNavigation() settingsColumn {
	s := a.settings
	p := &s.preferences
	rail, top, h := a.preferenceRail(), a.barHeight(), a.filterHeight()
	field := box{14, top + 22, rail - 28, h}
	if rail != 0 {
		a.fill(0, top, rail, a.h-top, a.top)
		a.leftLine(rail-1, top, a.h-top, a.border)
	} else {
		a.fill(0, top, a.w, h+24, a.top)
		a.bottomLine(0, top+h+24, a.w, a.border)
		field = box{18, top + 12, a.w - 46 - min(204, a.w*2/5), h}
	}
	focus := s.focus == preferenceFilter && !s.open && a.picker == nil
	edge := a.border
	if focus {
		edge = a.blue
	}
	a.well(field, actionRadius, edge, focus)
	a.icon(iconSearch, field.x+18, field.y+h/2, a.dim)
	p.field = box{field.x + 34, field.y + 3, field.w - 42, h - 6}
	target := field
	if p.query.text != "" {
		target.w -= 32
		p.field.w -= 30
	}
	a.control(preferenceFilter, target)
	placeholder := "Find a setting"
	if a.width(&a.files, placeholder) > p.field.w-4 {
		placeholder = "Search"
	}
	a.inputBox(&p.query, p.field, placeholder, focus)
	if p.query.text != "" {
		b := box{target.x + target.w, field.y, 32, h}
		a.inlineIcon(b, iconClose, a.control(clearPreferenceFilter, b), s.pressed == clearPreferenceFilter)
	}
	if rail == 0 {
		b := box{field.x + field.w + 10, field.y, min(204, a.w*2/5), h}
		a.settingsDropdown(b, categorySetting, preferenceCategories[p.category].name)
	} else {
		for i, entry := range preferenceCategories {
			b := box{12, field.y + h + 18 + i*44, rail - 24, 40}
			id := firstCategory + setting(i)
			over := a.control(id, b)
			col := a.dim
			if preferenceCategory(i) == p.category && strings.TrimSpace(p.query.text) == "" {
				a.rounded(b, 7, a.top.mix(a.blue, 40))
				a.rounded(box{b.x, b.y + 4, 3, b.h - 8}, 1, a.blue)
				col = a.blue
			} else if over {
				a.rounded(b, 7, a.hover)
				col = a.fg
			}
			a.icon(entry.icon, b.x+21, b.y+b.h/2, col)
			a.text(b.x+42, b.y+b.h/2+5, entry.name, a.fg)
		}
	}
	w := min(810, a.w-rail-48)
	return settingsColumn{x: rail + (a.w-rail-w)/2, w: w}
}

type preferenceRow struct {
	category    preferenceCategory
	section     string
	id          setting
	label, hint string
	on          bool
}

// The same rows drive search, measurement and rendering. Include a setting's
// dependent controls together, even when only the dependent name matches.
func (a *app) preferenceRows() []preferenceRow {
	s, p := &a.settings.preferences, a.prefs
	words := strings.Fields(strings.ToLower(s.query.text))
	rows := s.rows[:0]
	category, section := themeFonts, "Theme"
	add := func(id setting, label, hint, keywords string, on bool) {
		if len(words) == 0 {
			if category != s.category {
				return
			}
		} else {
			text := strings.ToLower(section + " " + label + " " + hint + " " + keywords)
			if category != themeFonts && category != interfaceTabs {
				text += " " + strings.ToLower(preferenceCategories[category].name)
			}
			for _, word := range words {
				if !strings.Contains(text, word) {
					return
				}
			}
		}
		rows = append(rows, preferenceRow{category, section, id, label, hint, on})
	}
	themeTerms := "appearance palette color installed built-in"
	if len(words) != 0 {
		for _, t := range themes {
			themeTerms += " " + t.name
		}
		themeTerms += " " + p.Pack.Name
	}
	add(themeFamily, "", "", themeTerms, false)
	add(firstLogoColor, "Logo color", "", "duck appearance", false)
	section = "Typography"
	add(fontFamily, "Code font", "", "appearance family size monospace "+a.monoName, false)
	add(interfaceFamily, "Interface font", "", "appearance family size ui "+a.sansName, false)
	add(heightDown, "Line height", "", "font spacing leading", false)
	add(fontLigatures, "Code ligatures", "Join symbols like != and =>.", "font", p.FontLigatures)

	category, section = interfaceTabs, "Interface"
	add(scaleDown, "Interface scale", "", "zoom dpi ui appearance", false)
	add(autoStatusColor, "Color status bar by project", "Use the project name to pick a color.", "", p.AutoStatusColor)
	add(startupAnimation, "Startup animation", "Animate the pond on the welcome screen.", "splash", p.StartupAnimation)
	section = "Tab shape"
	add(slantSlider, "Slant angle", "", "appearance tabs square", false)
	add(curveSlider, "Curve radius", "Set both values to zero for square tabs.", "appearance tabs corners", false)

	category, section = editorPreferences, "Display"
	add(showNumbers, "Line numbers", "", "", p.LineNumbers)
	add(showCurrent, "Highlight current line", "", "", p.HighlightLine)
	add(indentGuides, "Indent guides", "Show vertical lines for nested code.", "", p.IndentGuides)
	add(stickyScrollSetting, "Sticky scroll", "Pin enclosing code at the top of the editor.", "scope headers", p.StickyScroll)
	add(breadcrumbSetting, "Breadcrumbs", "Show the file path and symbols above the code.", "navigation", p.Breadcrumbs)
	add(showMinimap, "Minimap", "", "map width file overview", p.Minimap)
	section = "Editing"
	add(firstWordWrap, "Word wrap", "Auto wraps plain text and Markdown.", "long lines", false)
	add(smoothCaretBlink, "Smooth caret blinking", "Fade the cursor in and out.", "", p.SmoothCaretBlink)
	add(hideFindOnBlur, "Hide find and replace on blur", "Close it when focus moves back to the editor.", "search find/replace", !p.KeepFind)
	section = "Scrolling"
	add(bounceEdges, "Overscroll bounce", "", "edge", p.OverscrollBounce)
	add(scrollPastEnd, "Scroll past last line", "", "end", p.ScrollPastEnd)
	add(speedSlider, "Scroll speed", "1 is normal. 2 doubles the speed.", "wheel", false)
	add(smoothSlider, "Scroll response", "Higher values feel faster. 1 is instant.", "smooth factor", false)
	if a.cadence.discrete {
		add(powerSlider, "Adaptive power", "Boost fast swipes. 0 uses fixed speed.", "wheel", false)
	}

	category, section = codeAssistance, "Inline hints"
	hint := "For this project only."
	if a.session == nil || a.welcome != nil || a.remote != nil {
		hint = "Open a local project to choose a provider."
	}
	add(inlineHints, "Show inline hints", "Preview what Tab will complete.", "autocomplete provider suggestions", p.InlineHints)
	add(hintProviderSetting, "Hint provider", hint, "autocomplete suggestions tab", false)
	section = "Language servers"
	add(enableLSP, "Enable language servers (LSP)", "Show errors and details on hover.", "project tools", p.EnableLSP)
	hint = "Color names by their meaning."
	if !p.EnableLSP {
		hint = "Requires language servers."
	}
	add(semanticHighlighting, "Semantic highlighting", hint, "lsp", p.SemanticHighlighting)
	add(openedFilesSetting, "Check for problems", "", "lsp diagnostics scope opened files whole project", false)

	category, section = gitTools, "Git"
	add(autoFetchSetting, "Auto-fetch", "Check for new commits every "+strconv.Itoa(p.FetchMinutes)+" min.", "automatic fetch interval remote", p.AutoFetch)
	switch p.GitAvatars {
	case avatarRemote:
		hint = "Quack checks the Git host, then sends an email hash to Gravatar. If neither has a photo, it uses initials."
	case avatarLocal:
		hint = "Quack draws initials locally without contacting the Git host or Gravatar."
	default:
		hint = "Hide author pictures in history, commit details and blame."
	}
	add(avatarSetting, "Author avatars", hint, "git avatars remote local initials privacy", false)
	section = "Tools & maintenance"
	add(timelineSetting, "Timeline", "Local history, file sizes and exclusions.", "snapshots retention saves ssh", false)
	if a.session != nil && a.remote == nil && a.welcome == nil {
		add(toolSetting, "Executables and search paths", "For language servers and extensions.", "project tools lsp", false)
	}
	if a.session != nil && a.root != "" && a.welcome == nil {
		section = "Project privacy"
		if a.remote == nil {
			add(privateStorageSetting, "Isolate extension storage", "Keep new extension settings in this project. Switching closes WebViews. Existing shared data stays intact.", "privacy shared storage", a.PrivateStorage)
			add(restrictProjectSetting, "Restricted project", "Block extensions, language servers, terminals, automatic fetch and remote avatars in this folder.", "privacy security trust webview", a.Restricted)
		}
		add(terminalClipboardSetting, "Terminal clipboard writes", "Allow programs in the active terminal to replace your clipboard in this project.", "privacy security osc 52 ssh", a.TerminalClipboard)
	}
	add(clearCaches, "Caches", "Resets file wrap choices, display data and saved avatars.", "clear caches project tools", false)
	s.rows = rows
	return rows
}

const (
	stepWidth   = 136
	fieldHeight = 34
)

func (a *app) settingsHeading(c settingsColumn, title, detail string) {
	x := a.label(&a.strong, c.x, c.y+19, title, a.fg) + 12
	end := c.x + c.w
	if detail != "" {
		end = a.noteRight(end, c.y+18, a.fitName(&a.small, detail, end-x-30), a.dim) - 12
	}
	if x < end {
		a.topLine(x, c.y+14, end-x, a.border)
	}
}

func (a *app) settingsDropdown(b box, id setting, name string) {
	over := a.control(id, b)
	a.actionFace(b, actionRadius, plainAction, over, a.settings.pressed == id)
	a.text(b.x+12, b.y+b.h/2+5, a.fitName(&a.ui, name, b.w-42), a.fg)
	a.icon(iconDown, b.x+b.w-17, b.y+b.h/2, a.dim)
}

// Walk the filtered rows twice, once for the scroll range and once to paint.
// A section heading and its preview only appear if a row in it matches.
func (a *app) layoutPreferences(c settingsColumn, paint bool) int {
	top := c.y
	p := &a.settings.preferences
	if len(p.rows) == 0 {
		if paint {
			a.text(c.x, c.y+22, "No matching preferences", a.dim)
		}
		return 44
	}
	last := ""
	previewed := false
	for _, r := range p.rows {
		if r.section != last {
			if last != "" {
				c.y += 14
			}
			last = r.section
			detail := ""
			if strings.TrimSpace(p.query.text) != "" {
				detail = preferenceCategories[r.category].name
			} else if r.id == themeFamily {
				detail = a.palette.name
			}
			if paint {
				a.settingsHeading(c, r.section, detail)
			}
			c.y += 34
			status := r.id == slantSlider || r.id == curveSlider
			if !previewed && (status || r.category == themeFonts && r.id != firstLogoColor) {
				if paint {
					a.settingsPreview(c, status)
				}
				c.y += a.previewHeight(status) + 12
				previewed = true
			}
		} else if paint {
			a.topLine(c.x, c.y, c.w, a.pane.mix(a.border, 150))
		}
		switch r.id {
		case themeFamily:
			if paint {
				a.themeGallery(c)
			}
			c.y += themeTileHeight + 6
		case firstLogoColor:
			if paint {
				a.logoColors(settingsColumn{x: c.x, y: c.y + 10, w: c.w})
			}
			c.y += 64
		default:
			c.y += a.preferenceItem(c, r, paint)
		}
	}
	if last == "Scrolling" && a.win != nil && a.win.touchpadSource != "" {
		if paint {
			a.note(c.x, c.y+17, a.fitName(&a.small, a.win.scrollInfo(a.cadence), c.w), a.dim)
		}
		c.y += 26
	}
	return c.y - top
}

func (a *app) preferenceItem(c settingsColumn, r preferenceRow, paint bool) int {
	s, p := a.settings, a.prefs
	// Width reserved at the right. Every slider uses the same track.
	w, h := 36, fieldHeight
	toggle := false
	switch r.id {
	case fontFamily, interfaceFamily:
		w = min(412, c.w-142)
		h = max(h, a.filterHeight())
	case heightDown, scaleDown:
		w = stepWidth
	case firstWordWrap:
		w = 206
	case openedFilesSetting:
		w = 297
	case hintProviderSetting, avatarSetting:
		w = min(248, c.w/2)
	case clearCaches, toolSetting, timelineSetting:
		w = 168
	case showMinimap, autoFetchSetting:
		w = stepWidth + 50
	default:
		if r.id.slider() {
			w = clamp(c.w/2, 250, 366)
		} else {
			toggle = true
		}
	}
	labelW := c.w - w - 18
	lines := 0
	var wrapped []string
	if r.hint != "" {
		lines = 1
		if a.width(&a.small, r.hint) > labelW {
			wrapped = a.wrapLabel(&a.small, r.hint, labelW)
			lines = len(wrapped)
		}
	}
	height := max(h+14, 36+lines*17)
	if r.category == editorPreferences {
		height -= 6
	}
	if !paint {
		return height
	}
	b := box{c.x + c.w - w, c.y + (height-h)/2, w, h}
	// The row label and switch share a target. Leave the stepper's value
	// free for double-click reset, and inactive controls out of Tab order.
	disabled := r.id == semanticHighlighting && !p.EnableLSP
	color := a.fg
	switch {
	case disabled:
		color = a.dim
	case toggle:
		over := a.control(r.id, box{c.x, c.y, c.w, height})
		if over {
			color = a.blue
		}
		a.toggleSwitch(box{b.x, b.y + h/2 - 10, 36, 20}, r.on, over, s.pressed == r.id)
	}
	y := c.y + (height-lines*17)/2 + 5
	a.text(c.x, y, a.fitName(&a.ui, r.label, labelW), color)
	if wrapped == nil {
		if lines > 0 {
			a.note(c.x, y+17, r.hint, a.dim)
		}
	} else {
		for i, line := range wrapped {
			a.note(c.x, y+(i+1)*17, line, a.dim)
		}
	}

	switch r.id {
	case fontFamily, interfaceFamily:
		name, size, less := a.monoName, p.FontSize, sizeDown
		if r.id == interfaceFamily {
			name, size, less = a.sansName, p.InterfaceSize, interfaceDown
		}
		if name == "" {
			name = "Default"
		}
		field := box{b.x, b.y, b.w - stepWidth - 12, b.h}
		if s.open && s.family == r.id {
			// Use the stepper space as well while typing in the picker.
			a.preferencePicker(b, r.id)
		} else {
			a.settingsDropdown(field, r.id, name)
			a.stepper(box{b.x + b.w - stepWidth, b.y, stepWidth, h}, less, strconv.FormatFloat(size, 'f', -1, 64)+" px", size > minFontSize, size < maxFontSize)
		}
	case heightDown:
		a.stepper(b, heightDown, strconv.Itoa(p.LineHeight)+"%", p.LineHeight > 120, p.LineHeight < 200)
	case scaleDown:
		a.scaleStepper(b)
	case firstWordWrap:
		for i, mode := range wrapModes {
			a.preferenceOption(b, r.id, i, len(wrapModes), string(mode), mode == p.WordWrap)
		}
	case openedFilesSetting:
		for i, label := range []string{"Opened files", "Whole project"} {
			a.preferenceOption(b, r.id, i, 2, label, (i == 1) == p.WholeProjectDiagnostics)
		}
	case hintProviderSetting:
		name := "Local words only"
		if a.session != nil && a.remote == nil && a.welcome == nil {
			if x := a.extensions.byID(a.HintProvider); x != nil && x.InlineHints && a.extensionAllowed(x) {
				name = x.Name
			}
			a.settingsDropdown(b, r.id, name)
		} else {
			a.actionButton(b, name, disabledAction, false, false)
		}
	case avatarSetting:
		a.settingsDropdown(b, r.id, p.GitAvatars)
	case clearCaches:
		label := "Clear caches"
		if a.clearingCaches != nil {
			label = "Clearing…"
		} else if s.cachesCleared {
			label = "Caches cleared"
		}
		a.actionButton(b, label, plainAction, a.control(r.id, b), s.pressed == r.id)
	case timelineSetting:
		a.extensionActionButton(b, r.id, iconTimeline, "Configure…", plainAction)
	case toolSetting:
		a.extensionActionButton(b, r.id, iconFolderOpen, "Configure…", plainAction)
	case showMinimap, autoFetchSetting:
		track := box{b.x + w - 36, b.y + h/2 - 10, 36, 20}
		over := a.control(r.id, box{track.x - 6, b.y, 48, h})
		a.toggleSwitch(track, r.on, over, s.pressed == r.id)
		b.w = stepWidth
		if r.id == showMinimap {
			v := p.MinimapWidth
			a.stepper(b, mapNarrower, strconv.Itoa(v)+" px", r.on && v > minMapWidth, r.on && v < maxMapWidth)
		} else {
			v := p.FetchMinutes
			a.stepper(b, fetchLess, strconv.Itoa(v)+" min", r.on && v > 1, r.on && v < 120)
		}
	case semanticHighlighting:
		if disabled {
			a.switchFace(box{b.x, b.y + h/2 - 10, 36, 20}, r.on, false, a.border, a.muted)
		}
	default:
		if r.id.slider() {
			a.settingsSlider(b, r.id)
		}
	}
	return height
}

func (a *app) preferenceOption(b box, first setting, i, n int, label string, selected bool) {
	id := first + setting(i)
	w := (b.w + 3) / n
	b.x += i * w
	b.w = w - 3
	a.actionButton(b, label, chosenAction(selected), a.control(id, b), a.settings.pressed == id)
}

func (a *app) preferencePicker(field box, id setting) {
	a.settings.preferences.menu = field
	a.control(id, field)
	a.well(field, actionRadius, a.blue, true)
	a.pickerSearch(field)
}
