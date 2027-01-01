package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

type setting int

const settingsScrollStep = 32

const (
	backToEditor setting = iota + 1
	clearCaches
	fontFamily
	sizeDown
	sizeUp
	heightDown
	heightUp
	interfaceFamily
	interfaceDown
	interfaceUp
	scaleDown
	scaleUp
	showNumbers
	stickyScrollSetting
	breadcrumbSetting
	showCurrent
	fontLigatures
	indentGuides
	inlineHints
	smoothCaretBlink
	hideFindOnBlur
	enableLSP
	semanticHighlighting
	showMinimap
	mapNarrower
	mapWider
	bounceEdges
	scrollPastEnd
	speedSlider
	speedDown
	speedUp
	smoothSlider
	smoothDown
	smoothUp
	powerSlider
	powerDown
	powerUp
	slantSlider
	slantDown
	slantUp
	curveSlider
	curveDown
	curveUp
	autoStatusColor
	startupAnimation
	autoFetchSetting
	fetchLess
	fetchMore
	themeFamily
	firstTheme
	firstKeyboard setting = firstTheme + setting(len(themes))
	firstWordWrap         = firstKeyboard + setting(len(keyboardModes))
	firstAvatar           = firstWordWrap + setting(len(wrapModes))
)
const (
	openedFilesSetting setting = firstAvatar + setting(len(avatarModes)) + iota
	wholeProjectSetting
	hintProviderSetting
	timelineSetting
	toolSetting
	restrictProjectSetting
	terminalClipboardSetting
	privateStorageSetting
	avatarSetting
	presetSetting
	sampleCode
	sampleNotes
	preferenceFilter
	clearPreferenceFilter
	categorySetting
	firstCategory
	firstPreset            = firstCategory + setting(len(preferenceCategories))
	firstLogoColor         = firstPreset + setting(len(shortcutPresets))
	shortcutFilter         = firstLogoColor + setting(len(logoAccents))
	firstFont              = shortcutFilter + 1
	firstExtension setting = 1 << 19 // beyond any number of fonts
	firstShortcut  setting = 1 << 20
)

type settingControl struct {
	box
	id setting
}

type settingsPage struct {
	group          settingsGroup
	preferences    preferencePage
	tabs           settingsTabs
	keys           shortcutPage
	discovery      discoveryPage
	fonts          []fontChoice // for the open menu
	family         setting      // the control that opened it
	choices        []fontChoice // before filtering
	originalTheme  *palette
	originalFonts  systemFonts
	previewPath    string
	previewHover   setting
	beforeHover    *palette
	logoHover      setting
	controls       []settingControl
	values         []settingControl // double-click targets, outside the keyboard tab order
	focus, pressed setting
	scroll         position
	height         int
	menu           box
	factorTrack    box
	dragFactor     float64
	autoScale      int // percent, read once from the desktop
	open           bool
	fontIndex      int
	fontScroll     position
	problem        string
	cacheProblem   string
	cachesCleared  bool
	refreshParent  bool
}

func (a *app) settingsWindow() bool {
	return a.painter != nil && a.win != nil && a.win.parent != nil
}

// The native close request and Quack's title-bar button have the same owner.
func (a *app) closeWindow() {
	if !a.settingsWindow() {
		a.quit = true
		return
	}
	if a.picker != nil {
		a.finishCommands(false)
	}
	a.treeMenu = nil
	a.toggleSettings()
}

// Selecting Settings in the application menu always brings it forward.
func (a *app) menuSettings() {
	if a.settings != nil {
		if a.win != nil && a.win.handle != nil {
			a.win.raise()
		}
		return
	}
	if a.confirming() || a.naming != nil {
		return
	}
	if a.picker != nil {
		a.finishCommands(false)
	}
	a.treeMenu = nil
	a.status.menu = 0
	a.toggleSettings()
}

func (a *app) toggleSettings() {
	a.stopScroll()
	a.drag, a.pressed = "", noButton
	a.paint = true
	if a.settings != nil {
		a.closeSettingsMenu()
		a.settings = nil
		a.win.closeSettingsWindow()
	} else {
		a.settings = &settingsPage{}
		if a.win != nil && a.win.handle != nil && a.welcome == nil {
			a.win.rememberWindow(a.session)
		}
		a.win.openSettingsWindow()
	}
	if a.win != nil && a.win.handle != nil {
		a.mx, a.my = -1, -1
		a.w, a.h = a.win.size()
	}
	if a.Font != a.prefs.FontSize {
		a.fonts()
	}
}

func (a *app) pageScroll() scrollList {
	topBar := a.settingsTop()
	return scrollList{
		header: topBar, pos: &a.settings.scroll, stride: 1, height: a.h - topBar,
		count: a.settings.height, motion: &a.wheel,
	}
}

func (a *app) fontList() scrollList {
	s := a.settings
	return scrollList{header: s.menu.y, pos: &s.fontScroll, stride: fontRow, height: s.menu.h, count: len(s.fonts), motion: &a.wheel}
}

func (s *settingsPage) searchingThemes() bool {
	return s.open && s.family == themeFamily
}

func (a *app) closeSettingsMenu() {
	s := a.settings
	a.hoverAppearance(0)
	if !s.open {
		return
	}
	if s.searchingThemes() {
		a.palette = s.originalTheme
		s.originalTheme = nil
	} else if s.originalFonts.mono != nil {
		a.showPreviewFonts(s.originalFonts)
		s.originalFonts = systemFonts{}
		s.previewPath = ""
	}
	s.choices = nil
	s.open, s.pressed = false, 0
	a.stopScroll()
	a.paint = true
}

func (a *app) settingsHit(x, y int) setting {
	topBar := a.barHeight()
	s := a.settings
	if !s.open && a.backBox().has(x, y) {
		return backToEditor
	}
	if s.open {
		if s.keys.filterBox.has(x, y) {
			return s.family
		}
		if s.menu.has(x, y) {
			if x >= s.menu.x+s.menu.w-scrollW && a.fontList().limit() > 0 {
				return 0
			}
			list := a.fontList()
			i := list.index(y)
			if y >= list.origin() && i < len(s.fonts) {
				return firstFont + setting(i)
			}
		}
		return 0
	}
	if y >= topBar {
		if s.group == preferencesSettings && y < a.settingsTop() {
			for _, c := range s.controls {
				if c.id.preferenceNav() && c.has(x, y) {
					return c.id
				}
			}
			return 0
		}
		// Cards precede their actions in keyboard order. Hit test the
		// controls painted on top of each card first.
		if s.browsing() {
			for i := len(s.controls) - 1; i >= 0; i-- {
				c := s.controls[i]
				if c.has(x, y) {
					return c.id
				}
			}
			return 0
		}
		for _, c := range s.controls {
			if c.has(x, y) && (c.id < firstShortcut || y >= s.keys.listTop) {
				return c.id
			}
		}
	}
	return 0
}

func (s *settingsPage) currentFont(path string) int {
	for i, f := range s.fonts {
		if f.path == path {
			return i
		}
	}
	return -1
}

func (p *preferences) fontPath(family setting) *string {
	if family == interfaceFamily {
		return &p.InterfaceFont
	}
	return &p.FontFile
}

func (s *settingsPage) selectedPath(p *preferences) string {
	if s.family == themeFamily {
		return p.Theme
	}
	return *p.fontPath(s.family)
}

func (s *settingsPage) previewIndex() int {
	if s.previewHover != 0 {
		return int(s.previewHover - firstFont)
	}
	return s.fontIndex
}

// Resolve at most one font per frame, even when many pointer events arrive.
// Keep the original parsed faces for cancellation without rereading the files.
func (a *app) previewFont() {
	s := a.settings
	if !s.open || s.searchingThemes() || a.systemFonts.mono == nil {
		return
	}
	saved := s.selectedPath(&a.prefs)
	if s.originalFonts.mono == nil {
		s.originalFonts, s.previewPath = a.systemFonts, saved
	}
	index := s.previewIndex()
	path := saved
	if index >= 0 && index < len(s.fonts) {
		path = s.fonts[index].path
	}
	if path == s.previewPath {
		return
	}
	s.previewPath = path
	next := s.originalFonts
	if path != saved {
		switch {
		case s.family == interfaceFamily && path == "":
			next.defaultInterface()
		case s.family == interfaceFamily:
			// Skip the external bold-face lookup while moving through rows.
			next.sans, next.strong, next.sansPath = readFont(path), nil, path
			next.uiFile, next.boldFile = path, ""
		case path == "":
			defaults, err := editorFonts("", "")
			if err == nil {
				next.mono, next.path = defaults.mono, defaults.path
			}
		default:
			next.mono, next.path = readMono(path), path
		}
		if next.sans == nil || next.mono == nil {
			next = s.originalFonts
		}
	}
	a.showPreviewFonts(next)
}

func (a *app) showPreviewFonts(next systemFonts) {
	if a.systemFonts != next {
		a.systemFonts = next
		a.fonts()
	}
}

// Filter the original, sorted choices. Keep the highlighted row if it still matches.
func (a *app) filterChoices() {
	s := a.settings
	a.hoverAppearance(0)
	current := s.selectedPath(&a.prefs)
	if s.fontIndex >= 0 {
		current = s.fonts[s.fontIndex].path
	}
	words := strings.Fields(strings.ToLower(s.keys.filter.text))
	s.fonts = make([]fontChoice, 0, len(s.choices))
	for _, choice := range s.choices {
		name := choice.name
		if s.searchingThemes() {
			// Also find Rosé Pine when typing "rose".
			_, slug, _ := strings.Cut(choice.path, "/")
			name += " " + slug
		}
		name = strings.ToLower(name)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			s.fonts = append(s.fonts, choice)
		}
	}
	s.fontIndex = s.currentFont(current)
	if s.fontIndex < 0 && len(s.fonts) > 0 {
		s.fontIndex = 0
	}
	s.fontScroll = position(max(0, s.fontIndex-2))
	if s.searchingThemes() {
		a.previewTheme()
	}
}

func (a *app) changeSetting(id setting) {
	s, p := a.settings, a.prefs
	a.closeSettingsMenu()
	if id >= firstShortcut {
		a.changeShortcut(id)
		return
	}
	if id >= firstExtension {
		a.changeExtensionSetting(id)
		return
	}
	switch {
	case id.preferenceNav():
		a.preferenceAction(id)
		return
	case id == presetSetting:
		names := make([]string, len(shortcutPresets))
		for i, preset := range shortcutPresets {
			names[i] = presetTitle(preset)
		}
		a.choices("Shortcut preset", names, func(i int) { a.changeSetting(firstPreset + setting(i)) })
		return
	case id == avatarSetting:
		a.choices("Git avatars", avatarModes[:], func(i int) { a.changeSetting(firstAvatar + setting(i)) })
		return
	case id == sampleCode || id == sampleNotes:
		s.preferences.notes = id == sampleNotes
		return
	case id == shortcutFilter || id == extensionFilter:
		return
	case id == restrictProjectSetting:
		a.reviewRestrictions()
		return
	case id == privateStorageSetting:
		if a.session != nil && a.root != "" && a.remote == nil {
			a.PrivateStorage = !a.PrivateStorage
			a.stopExtensions()
			a.checkpointSoon()
			a.paint = true
		}
		return
	case id == terminalClipboardSetting:
		if a.session != nil && a.root != "" {
			a.TerminalClipboard = !a.TerminalClipboard
			a.checkpointSoon()
			a.paint = true
		}
		return
	case id == timelineSetting:
		a.timelineSettings()
		return
	case id == toolSetting:
		a.toolMenu()
		return
	case id == hintProviderSetting:
		a.chooseHintProvider()
		return
	case id == backToEditor:
		a.toggleSettings()
		return
	case id == clearCaches:
		a.clearCaches()
		return
	case id == fontFamily || id == interfaceFamily || id == themeFamily:
		if id == themeFamily {
			s.fonts = a.extensions.themeChoices()
			if len(s.fonts) == 0 {
				return
			}
			s.originalTheme = a.palette
		} else {
			s.fonts = installedFonts(*p.fontPath(id), id == fontFamily)
		}
		s.open, s.family, s.focus = true, id, id
		s.choices = s.fonts
		s.keys.filter.set("")
		s.fontIndex = s.currentFont(s.selectedPath(&p))
		s.fontScroll = position(max(0, s.fontIndex-2))
		return
	case id >= firstFont:
		key := s.fonts[id-firstFont].path
		if s.family == themeFamily {
			t, ok := a.extensions.themes[key]
			if !ok {
				return
			}
			p.Pack, p.Theme = t, key
		} else {
			*p.fontPath(s.family) = key
		}
	case id >= firstLogoColor:
		p.LogoColor = logoAccents[id-firstLogoColor].role
	case id >= firstPreset:
		p.Shortcuts = shortcutPresets[id-firstPreset]
	case id == openedFilesSetting || id == wholeProjectSetting:
		p.WholeProjectDiagnostics = id == wholeProjectSetting
	case id >= firstAvatar:
		p.GitAvatars = avatarModes[id-firstAvatar]
	case id >= firstWordWrap:
		p.WordWrap = wrapModes[id-firstWordWrap]
	case id >= firstKeyboard:
		p.KeyboardMode = keyboardModes[id-firstKeyboard]
	case id >= firstTheme:
		p.Theme, p.Pack = themes[id-firstTheme].name, savedTheme{}
	case id == sizeDown || id == sizeUp:
		step := fontSizeStep
		if id == sizeDown {
			step = -step
		}
		p.FontSize = fontSize(p.FontSize + step)
	case id == interfaceDown || id == interfaceUp:
		step := fontSizeStep
		if id == interfaceDown {
			step = -step
		}
		p.InterfaceSize = fontSize(p.InterfaceSize + step)
	case id == scaleDown || id == scaleUp:
		if next, ok := a.nextScale(id == scaleUp); ok {
			p.Scale = next
		}
	case id == heightDown || id == heightUp:
		step := 10
		if id == heightDown {
			step = -10
		}
		p.LineHeight = clamp(p.LineHeight+step, 120, 200)
	case id == autoStatusColor:
		p.AutoStatusColor = !p.AutoStatusColor
	case id == startupAnimation:
		p.StartupAnimation = !p.StartupAnimation
	case id == autoFetchSetting:
		p.AutoFetch = !p.AutoFetch
		a.syncUI.auto = time.Time{}
		a.syncUI.paused = false
	case id == fetchLess || id == fetchMore:
		p.FetchMinutes = clamp(p.FetchMinutes+int(id-fetchLess)*2-1, 1, 120)
		a.syncUI.auto = time.Time{}
	case id == stickyScrollSetting:
		p.StickyScroll = !p.StickyScroll
	case id == breadcrumbSetting:
		p.Breadcrumbs = !p.Breadcrumbs
	case id == showNumbers:
		p.LineNumbers = !p.LineNumbers
	case id == showCurrent:
		p.HighlightLine = !p.HighlightLine
	case id == fontLigatures:
		p.FontLigatures = !p.FontLigatures
	case id == indentGuides:
		p.IndentGuides = !p.IndentGuides
	case id == inlineHints:
		p.InlineHints = !p.InlineHints
		a.cancelHints()
	case id == smoothCaretBlink:
		p.SmoothCaretBlink = !p.SmoothCaretBlink
	case id == hideFindOnBlur:
		p.KeepFind = !p.KeepFind
	case id == enableLSP:
		p.EnableLSP = !p.EnableLSP
	case id == semanticHighlighting:
		p.SemanticHighlighting = !p.SemanticHighlighting
	case id == showMinimap:
		p.Minimap = !p.Minimap
	case id == mapNarrower:
		p.MinimapWidth = max(minMapWidth, p.MinimapWidth-8)
	case id == mapWider:
		p.MinimapWidth = min(maxMapWidth, p.MinimapWidth+8)
	case id == bounceEdges:
		p.OverscrollBounce = !p.OverscrollBounce
	case id == scrollPastEnd:
		p.ScrollPastEnd = !p.ScrollPastEnd
	case id >= speedSlider && id <= curveUp:
		c := p.sliderControl(id)
		v := s.dragFactor
		switch id {
		case c.slider + 1:
			v = a.sliderValue(c) - c.step
		case c.slider + 2:
			v = a.sliderValue(c) + c.step
		}
		a.setSliderValue(c, v)
	}
	if p != a.prefs {
		a.applyPreferences(p)
	}
}

func (id setting) slider() bool {
	return id == speedSlider || id == smoothSlider || id == powerSlider || id == slantSlider || id == curveSlider
}

func (a *app) originalTabValue(id setting) float64 {
	h := float64(a.barHeight() - tabTop)
	if id == slantSlider {
		return math.Round(math.Atan(originalTabRun/h) * 180 / math.Pi)
	}
	return math.Round(200 * originalTabRadius / h)
}

func (a *app) sliderValue(c sliderControl) float64 {
	if *c.value == originalTabShape {
		return a.originalTabValue(c.slider)
	}
	return *c.value
}

// Returning to the displayed default must restore the exact original outline.
func (a *app) setSliderValue(c sliderControl, v float64) {
	v = c.clamp(v)
	if (c.slider == slantSlider || c.slider == curveSlider) && v == a.originalTabValue(c.slider) {
		v = originalTabShape
	}
	*c.value = v
}

func (s *settingsPage) factorAt(c sliderControl, x int) float64 {
	v := float64(x-s.factorTrack.x) / float64(max(1, s.factorTrack.w))
	if c.slider == speedSlider {
		// Reserve half of the speed track for fine adjustments below 1x.
		if v > 0.5 {
			return c.clamp(1 + (2*v-1)*(maxScrollSpeed-1))
		}
		return c.clamp(2 * v)
	}
	return c.clamp(c.low + v*(c.high-c.low))
}

// A stepper identifies its value by the minus button. Slider tracks and
// their steppers share the same preference, including the original tab shape.
func (a *app) resetSettingValue(id setting) {
	p, base := a.prefs, defaults()
	switch id {
	case interfaceDown:
		p.InterfaceSize = base.InterfaceSize
	case sizeDown:
		p.FontSize = base.FontSize
	case heightDown:
		p.LineHeight = base.LineHeight
	case scaleDown:
		p.Scale = base.Scale
	case mapNarrower:
		p.MinimapWidth = base.MinimapWidth
	case fetchLess:
		p.FetchMinutes = base.FetchMinutes
		a.syncUI.auto = time.Time{}
	default:
		c := p.sliderControl(id)
		*c.value = *base.sliderControl(id).value
		a.settings.focus = c.slider
	}
	if p != a.prefs {
		a.applyPreferences(p)
	}
}

func (a *app) settingsMouse(e event) {
	s := a.settings
	x, y := e.x, e.y
	button, id := a.strip.hit(x, y), a.settingsHit(x, y)
	var reset setting
	if id.slider() {
		reset = id
	} else if !s.open && y >= a.settingsTop() && id == 0 {
		for _, v := range s.values {
			if v.has(x, y) {
				reset = v.id
				break
			}
		}
	}
	filter := id == preferenceFilter || id == shortcutFilter || id == extensionFilter || s.open && id != 0 && id == s.family
	group, overTab := s.tabAt(x, y)
	a.paint = true
	switch e.kind {
	case evMouse:
		a.hoverAppearance(id)
		icon := cursorArrow
		if e.resizeCursor != 0 {
			icon = e.resizeCursor
		} else if !s.open && (button != noButton || id != 0 || reset != 0 || overTab) {
			icon = cursorHand
		}
		if filter {
			icon = cursorText
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
		if s.pressed.slider() {
			s.dragFactor = s.factorAt(a.prefs.sliderControl(s.pressed), x)
		}
	case evDown:
		if s.previewHover != 0 {
			a.hoverAppearance(id)
		}
		if s.open && !filter && !s.menu.has(x, y) {
			a.closeSettingsMenu()
			s.focus = 0
			return
		}
		if e.button == 3 && s.group == extensionsSettings {
			a.webLinkMenu(e, a.extensionLinkURL(id))
			return
		}
		if e.button != 1 {
			return
		}
		a.stopScroll()
		// Its own buttons keep the row open until the release.
		if i, part, ok := a.settingsHit(e.x, e.y).shortcut(); !ok || part == editShortcut || shortcutSetting(i, editShortcut) != s.keys.recording {
			a.stopRecording()
		}
		if !s.open {
			s.focus = 0
		}
		if button == settingsButton {
			a.toggleSettings()
		} else if button != noButton {
			a.pressed = button
		} else if overTab {
			a.showSettings(group)
		} else if id == preferenceFilter {
			s.focus = id
			a.clickInput(&s.preferences.query, s.preferences.field, e)
		} else if filter {
			s.focus = id
			a.clickInput(&s.keys.filter, s.keys.filterBox, e)
		} else if e.clicks == 2 && reset != 0 {
			// Don't let motion or release replace the default with the pointer position.
			s.pressed = 0
			a.resetSettingValue(reset)
		} else if id.slider() {
			s.pressed, s.focus = id, id
			s.dragFactor = s.factorAt(a.prefs.sliderControl(id), x)
		} else if s.open && s.menu.has(x, y) && x >= s.menu.x+s.menu.w-scrollW && a.fontList().limit() > 0 {
			a.startDrag(a.fontList(), y, "fonts")
		} else if !s.open && y >= a.settingsTop() && x >= a.w-scrollW {
			a.startDrag(a.pageScroll(), y, "settings")
		} else {
			s.pressed = id
		}
	case evUp:
		if e.button != 1 {
			return
		}
		a.drag = ""
		pressed := s.pressed
		s.pressed = 0
		if a.pressed != noButton {
			a.releaseButton(x, y)
		} else if pressed.slider() {
			// Commit once on release instead of syncing settings on every pixel.
			s.dragFactor = s.factorAt(a.prefs.sliderControl(pressed), x)
			a.changeSetting(pressed)
		} else if id != 0 && id == pressed {
			a.changeSetting(id)
		}
	}
}

func (a *app) revealSetting(id setting) {
	if id.preferenceNav() {
		return
	}
	s, view := a.settings, a.pageScroll()
	for _, c := range s.controls {
		if c.id != id {
			continue
		}
		y := view.offset() + c.y - view.header
		above := 8
		if id == shortcutFilter || id == extensionFilter {
			y, above = s.keys.filterTop+8, 0
		} else if id >= firstShortcut {
			above += s.keys.filterBox.h + 22 // clear of the filter
		}
		a.revealRange(view, y-above, y+c.h+8, 0)
		return
	}
}

func (a *app) settingsKey(e event) {
	s := a.settings
	previewing := s.previewHover != 0 || s.logoHover != 0
	s.logoHover = 0
	if s.previewHover != 0 {
		// Continue navigation from the row the user can see highlighted.
		if s.open {
			switch e.key {
			case "Up", "Down", "PageUp", "PageDown", "Return", "Keypad Enter":
				s.fontIndex = s.previewIndex()
			}
		}
		a.hoverAppearance(0)
	}
	if e.ctrl && e.key == "Q" {
		a.quit = true
		return
	}
	if e.ctrl && e.key == "Tab" {
		step := settingsGroup(1)
		if e.shift {
			step = settingsGroups - 1
		}
		a.showSettings((s.group + step) % settingsGroups)
		return
	}
	if e.ctrl && isTabNumber(e.key) {
		if group := settingsGroup(e.key[0] - '1'); group < settingsGroups {
			a.showSettings(group)
		}
		a.keys.skipText = e.key // which would end up in the filter
		return
	}
	if s.open {
		s.pressed = 0
		switch e.key {
		case "Escape", "Tab":
			a.closeSettingsMenu()
		case "Return", "Keypad Enter":
			if s.fontIndex >= 0 {
				a.changeSetting(firstFont + setting(s.fontIndex))
			}
		case "Home", "End":
			if s.searchingThemes() || s.keys.filter.text != "" {
				s.keys.filter.key(e)
				return
			}
			fallthrough
		case "Up", "Down", "PageUp", "PageDown":
			if len(s.fonts) == 0 {
				return
			}
			list := a.fontList()
			page := e.pageDirection() * list.pageRows()
			switch e.key {
			case "Up":
				s.fontIndex = (max(0, s.fontIndex) + len(s.fonts) - 1) % len(s.fonts)
			case "Down":
				s.fontIndex = (s.fontIndex + 1) % len(s.fonts)
			case "PageUp", "PageDown":
				s.fontIndex = list.visibleRow(s.fontIndex) + page
			case "Home":
				s.fontIndex = 0
			case "End":
				s.fontIndex = len(s.fonts) - 1
			}
			s.fontIndex = clamp(s.fontIndex, 0, len(s.fonts)-1)
			if page != 0 {
				a.scrollPage(list, page)
			} else {
				a.revealRow(list, s.fontIndex, 0)
			}
			s.focus = s.family
			if s.searchingThemes() {
				a.previewTheme()
			}
		default:
			f := &s.keys.filter
			before := f.text
			f.key(e)
			a.fieldChanged(f, before)
		}
		return
	}
	if e.ctrl && e.key == "W" && a.settingsWindow() {
		a.closeWindow()
		return
	}
	if a.preferenceKey(e) || a.shortcutKey(e) {
		return
	}
	if e.key == "Escape" && !previewing && a.settingsWindow() {
		a.closeWindow()
		return
	}
	view := a.pageScroll()
	if s.focus.slider() {
		switch e.key {
		case "Left", "Right", "Home", "End":
			c := a.prefs.sliderControl(s.focus)
			switch e.key {
			case "Left":
				s.dragFactor = a.sliderValue(c) - c.step
			case "Right":
				s.dragFactor = a.sliderValue(c) + c.step
			case "Home":
				s.dragFactor = c.low
			case "End":
				s.dragFactor = c.high
			}
			a.changeSetting(s.focus)
			return
		case "Return", "Keypad Enter", "Space":
			return
		}
	}
	switch e.key {
	case "Up":
		a.scrollTo(view, view.destination()-settingsScrollStep)
	case "Down":
		a.scrollTo(view, view.destination()+settingsScrollStep)
	case "PageUp", "PageDown":
		a.scrollPage(view, e.pageDirection()*view.pageRows())
	case "Home":
		a.scrollTo(view, 0)
	case "End":
		a.scrollTo(view, float64(view.limit()))
	case "Tab", "Left", "Right":
		n := len(s.controls)
		if n == 0 {
			return
		}
		next := 0
		for i, c := range s.controls {
			if s.focus == c.id {
				next = (i + 1) % n
				if e.shift || e.key == "Left" {
					next = (i + n - 1) % n
				}
				break
			}
		}
		s.focus = s.controls[next].id
		a.revealSetting(s.focus)
	case "Return", "Keypad Enter", "Space":
		if s.focus != 0 {
			a.changeSetting(s.focus)
			if (s.open || s.focus == preferenceFilter || a.picker != nil) && e.key == "Space" {
				a.keys.skipText = e.key
			}
		}
	}
}
