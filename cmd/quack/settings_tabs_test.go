package main

import (
	"slices"
	"testing"
)

func settingsApp(w int) *app {
	a := scrollApp()
	a.win = &window{pixelScale: 1, style: customFrame, layoutScale: 1}
	prepareStatusPainter(a)
	a.w, a.h = w, 700
	a.ui, a.files, a.strong, a.heading, a.code = a.small, a.small, a.small, a.small, a.small
	// Drawing without a GL context needs every mask in the atlas already.
	for i := range a.icons {
		a.icons[i] = box{w: 20, h: 20}
	}
	for i := range a.disks {
		a.disks[i] = box{w: 2 * i, h: 2 * i}
	}
	for i := range a.logos {
		for j := range a.logoTints[i] {
			a.logoTints[i][j] = box{w: 20, h: 20}
		}
		for j := range a.logos[i] {
			a.logos[i][j] = box{w: 20, h: 20}
		}
	}
	a.small.glyphs['🦆'] = a.small.glyphs['x']
	a.small.glyphs['°'] = a.small.glyphs['x']
	a.small.glyphs['↑'], a.small.glyphs['↓'] = a.small.glyphs['x'], a.small.glyphs['x']
	a.tabMask = box{w: 112, h: 3 * 40}
	a.scrollCap = box{w: 8, h: 8}
	a.prefs.FontLigatures = false
	a.mx, a.my = -1, -1
	a.toggleSettings()
	a.settingsView()
	a.markdownFonts = &markdownFonts{meta: a.small, body: a.ui, strong: a.strong, italic: a.ui, code: a.code, title: a.heading, section: a.strong, minor: a.strong}
	return a
}

func (a *app) clickAt(x, y int) {
	a.mouse(event{kind: evDown, x: x, y: y, button: 1, clicks: 1})
	a.mouse(event{kind: evUp, x: x, y: y, button: 1})
}

func TestSettingsGroups(t *testing.T) {
	for _, w := range []int{540, 1100} {
		a := settingsApp(w)
		a.cadence.discrete = true // shows Adaptive power
		a.prefs.EnableLSP = true
		seen := make(map[setting]preferenceCategory)
		check := func() {
			a.settingsView()
			end := a.pageScroll().origin() + a.settings.height
			for _, c := range a.settings.controls {
				if c.x < 0 || c.x+c.w > a.w || c.y+c.h > end {
					t.Fatal("control outside its page", w, a.settings.group, c, end)
				}
			}
		}
		for i := range preferenceCategories {
			category := preferenceCategory(i)
			a.showCategory(category)
			check()
			for _, c := range a.settings.controls {
				if c.id.preferenceNav() || c.id == sampleCode || c.id == sampleNotes {
					continue
				}
				if other, ok := seen[c.id]; ok {
					t.Fatal("setting in two categories", c.id, other, category)
				}
				seen[c.id] = category
			}
		}
		for id, want := range map[setting]preferenceCategory{
			firstTheme: themeFonts, interfaceFamily: themeFonts, fontFamily: themeFonts, sizeUp: themeFonts, heightUp: themeFonts, fontLigatures: themeFonts,
			slantSlider: interfaceTabs, curveSlider: interfaceTabs, firstLogoColor: themeFonts, autoStatusColor: interfaceTabs, startupAnimation: interfaceTabs,
			showNumbers: editorPreferences, showCurrent: editorPreferences, firstWordWrap: editorPreferences, indentGuides: editorPreferences, smoothCaretBlink: editorPreferences, hideFindOnBlur: editorPreferences, showMinimap: editorPreferences, mapWider: editorPreferences,
			bounceEdges: editorPreferences, scrollPastEnd: editorPreferences, speedSlider: editorPreferences, smoothSlider: editorPreferences, powerSlider: editorPreferences,
			openedFilesSetting: codeAssistance, wholeProjectSetting: codeAssistance, inlineHints: codeAssistance, hintProviderSetting: codeAssistance, enableLSP: codeAssistance, semanticHighlighting: codeAssistance,
			toolSetting: gitTools, autoFetchSetting: gitTools, avatarSetting: gitTools, clearCaches: gitTools,
		} {
			if got, ok := seen[id]; !ok || got != want {
				t.Fatal("missing or misplaced setting", w, id, got, ok)
			}
		}
		for g, ids := range map[settingsGroup][]setting{
			shortcutSettings:   {firstKeyboard, presetSetting, shortcutFilter, firstShortcut},
			extensionsSettings: {installMenuSetting, extensionFilter},
		} {
			a.showSettings(g)
			check()
			for _, id := range ids {
				if !slices.ContainsFunc(a.settings.controls, func(c settingControl) bool { return c.id == id }) {
					t.Fatal("missing control", w, g, id)
				}
			}
		}
	}
}

func TestSettingsTabs(t *testing.T) {
	a := settingsApp(1200)
	s := a.settings
	if s.tabs.narrow || s.tabs.hidden != [2]int{} || a.strip.drag.x < s.tabs.view.x+s.tabs.view.w {
		t.Fatal("tabs should fit beside the drag area", s.tabs, a.strip.drag)
	}
	middle := func(g settingsGroup) (int, int) {
		b := s.tabs.boxes[g]
		return b.x + b.w/2, b.y + b.h/2
	}
	s.focus, s.scroll = sizeUp, 40
	x, y := middle(shortcutSettings)
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.win.cursor != cursorHand {
		t.Fatal("tab cursor")
	}
	a.clickAt(x, y)
	if s.group != shortcutSettings || s.focus != shortcutFilter || s.scroll != 0 || a.drag != "" {
		t.Fatal("click did not open the group", s.group, s.focus, s.scroll)
	}
	a.settingsView()

	// Middle clicks and drags close and move the editor's tabs. These stay.
	before := s.tabs
	x, y = middle(extensionsSettings)
	for _, button := range []int{2, 3} {
		a.mouse(event{kind: evDown, x: x, y: y, button: button})
		a.mouse(event{kind: evUp, x: x, y: y, button: button})
	}
	if a.settings != s || s.group != shortcutSettings || a.treeMenu != nil {
		t.Fatal("other buttons changed the tabs")
	}
	x, y = middle(shortcutSettings)
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	a.mouse(event{kind: evMouse, x: x - 200, y: y})
	a.settingsView()
	a.mouse(event{kind: evUp, x: x - 200, y: y, button: 1})
	if s.tabs != before || s.group != shortcutSettings || a.tabRow.drag != nil {
		t.Fatal("dragging moved a tab")
	}

	// An open font menu takes the click, as it does over other controls.
	a.showSettings(preferencesSettings)
	s.open, s.menu = true, box{40, 200, 200, 90}
	x, y = middle(extensionsSettings)
	a.clickAt(x, y)
	if s.open || s.group != preferencesSettings {
		t.Fatal("click outside the menu also switched groups")
	}
}

func TestSettingsTabKeys(t *testing.T) {
	a := settingsApp(1100)
	s := a.settings
	for _, tt := range []struct {
		e    event
		want settingsGroup
	}{
		{event{key: "Tab", ctrl: true}, shortcutSettings},
		{event{key: "Tab", ctrl: true, shift: true}, preferencesSettings},
		{event{key: "Tab", ctrl: true, shift: true}, extensionsSettings},
		{event{key: "Tab", ctrl: true}, preferencesSettings},
		{event{key: "3", ctrl: true}, extensionsSettings},
		{event{key: "4", ctrl: true}, extensionsSettings},
		{event{key: "9", ctrl: true}, extensionsSettings},
		{event{key: "2", ctrl: true}, shortcutSettings},
	} {
		a.key(tt.e)
		if s.group != tt.want {
			t.Fatal(tt.e, s.group)
		}
		a.settingsView()
	}
	// SDL can send the digit as text too.
	a.key(event{key: "3", ctrl: true})
	a.typed("3")
	if f := a.settingsField(); f == nil || f.text != "" {
		t.Fatal("typed into the filter")
	}
	a.key(event{key: "1", ctrl: true})
	a.settingsView()
	// Tab alone still walks through the controls of the open group.
	a.key(event{key: "Tab"})
	if s.group != preferencesSettings || s.focus != preferenceFilter {
		t.Fatal("Tab", s.group, s.focus)
	}
}

func TestSettingsTabsInNarrowWindow(t *testing.T) {
	a := settingsApp(540)
	s := a.settings
	for g := settingsGroup(0); g < settingsGroups; g++ {
		a.showSettings(g)
		a.settingsView()
		view, b := s.tabs.view, s.tabs.boxes[g]
		back := a.backBox()
		if !s.tabs.narrow || view.x != back.x+back.w || view.x+view.w > a.strip.drag.x || a.strip.drag.w <= 0 {
			t.Fatal("tabs overlap the title bar", g, view, a.strip.drag)
		}
		if b.x < view.x || b.x+b.w > view.x+view.w {
			t.Fatal("open tab is hidden", g, b, view)
		}
		// Each neighbor can be reached with the mouse.
		for _, next := range []settingsGroup{g - 1, g + 1} {
			x := b.x + 4
			if next > g {
				x = b.x + b.w - 5
			}
			if next < 0 || next == settingsGroups {
				continue
			}
			if got, ok := s.tabAt(x, tabTop+8); !ok || got != next {
				t.Fatal("neighbor out of reach", g, next, got, ok)
			}
		}
	}
}

func TestFindBlurLayout(t *testing.T) {
	for _, w := range []int{540, 1100} {
		a := settingsApp(w)
		a.showCategory(editorPreferences)
		a.settingsView()
		controls := map[setting]box{}
		for _, c := range a.settings.controls {
			controls[c.id] = c.box
		}
		m, step, find := controls[showMinimap], controls[mapWider], controls[hideFindOnBlur]
		if m.w == 0 || step.w == 0 || find.w == 0 || find.y < m.y+m.h || step.x+step.w > m.x || m.y != step.y {
			t.Fatal("minimap controls must align above the find toggle", m, step, find)
		}
	}
}

func TestAppearanceOrder(t *testing.T) {
	a := themePickerApp(t)
	press(a, "Escape", 0)
	a.settingsView()
	ys := map[setting]int{}
	for _, c := range a.settings.controls {
		ys[c.id] = c.y
	}
	if ys[themeFamily] != ys[firstTheme] {
		t.Fatal("theme gallery split across rows", ys)
	}
	previous := a.pageScroll().origin() + a.settings.top() + a.previewHeight(false)
	for _, id := range []setting{firstTheme, firstLogoColor, fontFamily, interfaceFamily, heightDown, fontLigatures} {
		if ys[id] <= previous {
			t.Fatal("unexpected appearance order", id, ys)
		}
		previous = ys[id]
	}
}

func TestFontPickerSearch(t *testing.T) {
	for _, family := range []setting{interfaceFamily, fontFamily} {
		a := settingsApp(1100)
		s := a.settings
		prefs := a.prefs
		s.focus = family
		press(a, "Space", 0)
		a.typed(" ")
		if a.settingsField() == nil || s.keys.filter.text != "" {
			t.Fatal("opening did not focus a clean search")
		}
		// Avoid relying on the font families installed on the test machine.
		s.choices = []fontChoice{{"Default", ""}, {"Sample Mono", "a"}, {"Other Mono", "b"}, {"Sample Sans", "c"}}
		s.fonts, s.fontIndex = s.choices, 0
		a.typed("mOnO")
		press(a, "Down", 0)
		if len(s.fonts) != 2 || s.fontIndex != 1 {
			t.Fatal(s.fonts, s.fontIndex)
		}
		press(a, "Space", 0)
		a.typed(" Sample")
		a.settingsView()
		if !s.open || len(s.fonts) != 1 || s.fonts[0].path != "a" {
			t.Fatal(s.fonts)
		}
		a.typed("x")
		a.settingsView()
		press(a, "Down", 0)
		press(a, "Return", 0)
		if !s.open || len(s.fonts) != 0 {
			t.Fatal("empty list accepted a choice")
		}
		press(a, "Backspace", 0)
		if len(s.fonts) != 1 {
			t.Fatal("backspace did not refilter")
		}
		press(a, "Escape", 0)
		if s.open || a.prefs != prefs {
			t.Fatal("cancel changed font preferences")
		}
	}
}

func TestTabAppearancePreview(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(1200)
	a.showCategory(interfaceTabs)
	a.settingsView()
	s := a.settings
	s.scroll = position(a.pageScroll().limit())
	a.settingsView()
	drag := func(id setting, value float64) {
		t.Helper()
		var y int
		for _, c := range s.controls {
			if c.id == id {
				y = c.y + c.h/2
			}
		}
		track := s.factorTrack
		x := track.x + int(value*float64(track.w))
		before := a.prefs
		a.mouse(event{kind: evDown, button: 1, x: track.x + track.w/2, y: y})
		a.mouse(event{kind: evMouse, x: x, y: y})
		a.settingsView()
		if s.pressed != id || a.prefs != before || s.tabs.profile != a.maskProfile || s.tabs.profile == before.tabProfile(bar-tabTop) {
			t.Fatal("expected live preview before saving", id, s.pressed, a.maskProfile)
		}
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
		saved, err := loadPreferences()
		must(t, err)
		if saved != a.prefs || saved.tabProfile(bar-tabTop) != s.tabs.profile {
			t.Fatal("release changed the preview or failed to save", id)
		}
	}
	drag(slantSlider, 0)
	drag(curveSlider, 0)
	first, next := s.tabs.boxes[0], s.tabs.boxes[1]
	if first.x+first.w != next.x {
		t.Fatal("square tabs overlap", first, next)
	}
	if hit, ok := s.tabAt(next.x, tabTop); !ok || hit != shortcutSettings {
		t.Fatal("square corner should select its own tab")
	}
	drag(curveSlider, 1)
	drag(slantSlider, 1)
	if a.prefs.TabSlantAngle != 45 || a.prefs.TabCurveRadius != 100 {
		t.Fatal("maximum slider values", a.prefs)
	}
	a.key(event{key: "Left"})
	a.changeSetting(curveDown)
	if a.prefs.TabSlantAngle != 44 || a.prefs.TabCurveRadius != 99 {
		t.Fatal("expected one degree and one percent steps")
	}
	drag(slantSlider, 15.0/45)
	drag(curveSlider, 0.32)
	if s.tabs.profile != defaults().tabProfile(bar-tabTop) {
		t.Fatal("failed to restore the original tab shape")
	}
}

func TestSettingsValueDoubleClick(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, key := range []string{"QUACK_SCALE", "QE_SCALE", "QC_SCALE"} {
		t.Setenv(key, "")
	}
	for _, tc := range []struct {
		group  preferenceCategory
		less   setting
		change func(*preferences)
	}{
		{themeFonts, interfaceDown, func(p *preferences) { p.InterfaceSize = 17.5 }},
		{themeFonts, sizeDown, func(p *preferences) { p.FontSize = 18 }},
		{themeFonts, heightDown, func(p *preferences) { p.LineHeight = 180 }},
		{interfaceTabs, scaleDown, func(p *preferences) { p.Scale = 125 }},
		{interfaceTabs, slantDown, func(p *preferences) { p.TabSlantAngle = 0 }},
		{interfaceTabs, curveDown, func(p *preferences) { p.TabCurveRadius = 100 }},
		{editorPreferences, mapNarrower, func(p *preferences) { p.MinimapWidth = 128 }},
		{editorPreferences, speedDown, func(p *preferences) { p.ScrollSpeed = 5 }},
		{editorPreferences, smoothDown, func(p *preferences) { p.SmoothFactor = 0.9 }},
		{editorPreferences, powerDown, func(p *preferences) { p.AdaptivePower = 2 }},
		{gitTools, fetchLess, func(p *preferences) { p.FetchMinutes = 30 }},
	} {
		a := settingsApp(1100)
		a.h = 1100
		a.cadence.discrete = true
		a.prefs.AutoFetch = true
		want := a.prefs
		tc.change(&a.prefs)
		must(t, a.prefs.save())
		a.showCategory(tc.group)
		a.settingsView()
		var minus, plus box
		for _, c := range a.settings.controls {
			switch c.id {
			case tc.less:
				minus = c.box
			case tc.less + 1:
				plus = c.box
			}
		}
		if minus.w == 0 || plus.w == 0 {
			t.Fatal("missing buttons", tc.less)
		}
		x, y := (minus.x+minus.w+plus.x)/2, minus.y+minus.h/2
		before := a.prefs
		a.clickAt(x, y)
		if a.prefs != before {
			t.Fatal("single click changed value", tc.less)
		}
		a.mouse(event{kind: evDown, x: x, y: y, button: 1, clicks: 2})
		a.mouse(event{kind: evUp, x: x, y: y, button: 1, clicks: 2})
		saved, err := loadPreferences()
		must(t, err)
		if a.prefs != want || saved != want {
			t.Fatal("value did not reset and persist", tc.less, a.prefs, saved)
		}
	}
}

func TestSettingsValueBounds(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(540)
	a.showCategory(editorPreferences)
	a.prefs.MinimapWidth = 128
	a.settingsView()
	if len(a.settings.values) == 0 || a.settings.values[0].id != mapNarrower {
		t.Fatal("missing minimap stepper")
	}
	b := a.settings.values[0]
	double := func(x int) {
		y := b.y + b.h/2
		a.mouse(event{kind: evDown, x: x, y: y, button: 1, clicks: 2})
		a.mouse(event{kind: evUp, x: x, y: y, button: 1, clicks: 2})
	}
	double(b.x - 1)
	if a.prefs.MinimapWidth != 120 {
		t.Fatal("minus button should still step")
	}
	double(b.x + b.w)
	if a.prefs.MinimapWidth != 128 {
		t.Fatal("plus button should still step")
	}
	a.changeSetting(showMinimap)
	a.settingsView()
	double(b.x + b.w/2)
	if a.prefs.MinimapWidth != 128 || a.prefs.Minimap {
		t.Fatal("disabled stepper accepted a double click")
	}
}

func TestSettingsBounds(t *testing.T) {
	for _, test := range []struct {
		parent, area box
		scale        scale
		want         box
	}{
		{box{200, 100, 1200, 800}, box{0, 0, 1920, 1080}, 1, box{288, 148, 1024, 704}},
		{box{-2600, 0, 1500, 1000}, box{-1920, 36, 1920, 1044}, 1.5, box{-1920, 36, 1536, 1044}},
		{box{500, 100, 500, 700}, box{0, 40, 800, 540}, 2, box{0, 40, 800, 540}},
	} {
		if got := settingsBounds(test.parent, test.area, test.scale); got != test.want {
			t.Fatal(got, test)
		}
	}
}

func TestPreferenceSearch(t *testing.T) {
	for _, w := range []int{540, 1024} {
		a := settingsApp(w)
		s := a.settings
		a.showCategory(gitTools)
		a.key(event{ctrl: true, key: "F"})
		a.typed("map width")
		a.settingsView()
		if s.focus != preferenceFilter || len(s.preferences.rows) != 1 || s.preferences.rows[0].id != showMinimap {
			t.Fatal("filter across categories", w, s.preferences.rows)
		}
		a.key(event{key: "Return"})
		if s.focus != showMinimap {
			t.Fatal("first result", w, s.focus)
		}
		a.key(event{ctrl: true, key: "F"})
		a.typed("missing preference")
		a.settingsView()
		if len(s.preferences.rows) != 0 {
			t.Fatal("stale results", s.preferences.rows)
		}
		a.key(event{key: "Escape"})
		a.settingsView()
		if s.preferences.category != gitTools || s.preferences.query.text != "" || s.preferences.rows[0].id != autoFetchSetting {
			t.Fatal("lost original category", w, s.preferences.category)
		}
		a.typed("code font")
		a.settingsView()
		a.key(event{key: "Return"})
		a.key(event{key: "Return"})
		if !s.open || s.family != fontFamily || a.settingsField() != &s.keys.filter {
			t.Fatal("font picker", s.focus)
		}
		a.typed("mono")
		a.key(event{key: "Escape"})
		if s.preferences.query.text != "code font" || s.open {
			t.Fatal("picker replaced preference search")
		}
		a.key(event{ctrl: true, key: "F"})
		a.typed("monokai")
		a.settingsView()
		a.key(event{key: "Return"})
		if s.focus != firstTheme+1 {
			t.Fatal("did not find theme", s.focus)
		}
	}
}

func TestPreferenceNavigation(t *testing.T) {
	a := settingsApp(1024)
	s := a.settings
	a.key(event{key: "Tab"})
	a.key(event{key: "Tab"})
	a.key(event{key: "Down"})
	a.key(event{key: "Return"})
	if s.preferences.category != interfaceTabs {
		t.Fatal("keyboard category", s.focus)
	}
	a.settingsView()
	for _, c := range s.controls {
		if c.id == firstCategory+setting(codeAssistance) {
			a.clickAt(c.x+12, c.y+12)
			break
		}
	}
	a.prefs.EnableLSP = false
	a.settingsView()
	if s.preferences.category != codeAssistance || slices.ContainsFunc(s.controls, func(c settingControl) bool { return c.id == semanticHighlighting }) {
		t.Fatal("disabled highlighting should not be interactive")
	}
	a.w = 540
	a.settingsView()
	if a.preferenceRail() != 0 || a.settingsHit(40, a.barHeight()+20) != preferenceFilter {
		t.Fatal("compact filter obscured")
	}
	a.changeSetting(categorySetting)
	if a.picker == nil || len(a.picker.all) != len(preferenceCategories) {
		t.Fatal("compact category list missing")
	}
}

func TestApplicationMenuSettings(t *testing.T) {
	a := settingsApp(900)
	a.toggleSettings()
	a.dialog = "close"
	a.menuSettings()
	if a.settings != nil {
		t.Fatal("opened Settings over a confirmation")
	}
	a.dialog = ""
	a.menuSettings()
	if a.settings == nil {
		t.Fatal("menu did not open project Settings")
	}
	page := a.settings
	a.menuSettings()
	if a.settings != page {
		t.Fatal("repeated menu selection dismissed or reset Settings")
	}
	a.toggleSettings()
	a.welcome = &welcomeScreen{pending: make(chan projectResult)}
	a.welcomeEvent(event{kind: evSettings})
	if a.settings != nil {
		t.Fatal("opened Settings while loading a project")
	}
	a.welcome.pending = nil
	a.welcomeEvent(event{kind: evSettings})
	if a.settings == nil {
		t.Fatal("menu did not open welcome Settings")
	}
}
