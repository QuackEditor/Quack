package main

import "testing"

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
		seen := make(map[setting]settingsGroup)
		for g := settingsGroup(0); g < settingsGroups; g++ {
			a.showSettings(g)
			a.settingsView()
			end := a.pageScroll().origin() + a.settings.height
			for _, c := range a.settings.controls {
				if c.x < 0 || c.x+c.w > a.w || c.y+c.h > end {
					t.Fatal("control outside its page", w, g, c, end)
				}
				if other, ok := seen[c.id]; ok {
					t.Fatal("setting in two groups", c.id, other, g)
				}
				seen[c.id] = g
			}
		}
		for id, want := range map[setting]settingsGroup{
			slantSlider: appearanceSettings, curveSlider: appearanceSettings, firstTheme: appearanceSettings, interfaceFamily: appearanceSettings, fontFamily: appearanceSettings, sizeUp: appearanceSettings, heightUp: appearanceSettings,
			firstKeyboard: shortcutSettings, firstPreset: shortcutSettings, shortcutFilter: shortcutSettings, firstShortcut: shortcutSettings, showNumbers: editorSettings, showCurrent: editorSettings, fontLigatures: editorSettings, firstWordWrap: editorSettings,
			indentGuides: editorSettings, inlineHints: editorSettings, smoothCaretBlink: editorSettings, hideFindOnBlur: editorSettings, showMinimap: editorSettings, mapWider: editorSettings,
			bounceEdges: scrollingSettings, scrollPastEnd: scrollingSettings, speedSlider: scrollingSettings, smoothSlider: scrollingSettings, powerSlider: scrollingSettings,
			toolSetting: projectSettings, openedFilesSetting: projectSettings, wholeProjectSetting: projectSettings,
			loadFolderSetting: extensionsSettings, enableLSP: projectSettings, semanticHighlighting: projectSettings, autoFetchSetting: projectSettings, firstAvatar: projectSettings, clearCaches: projectSettings,
		} {
			if got, ok := seen[id]; !ok || got != want {
				t.Fatal("missing or misplaced setting", w, id, got, ok)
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
	x, y := middle(scrollingSettings)
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.win.cursor != cursorHand {
		t.Fatal("tab cursor")
	}
	a.clickAt(x, y)
	if s.group != scrollingSettings || s.focus != 0 || s.scroll != 0 || a.drag != "" {
		t.Fatal("click did not open the group", s.group, s.focus, s.scroll)
	}
	a.settingsView()

	// Middle clicks and drags close and move the editor's tabs. These stay.
	before := s.tabs
	x, y = middle(editorSettings)
	for _, button := range []int{2, 3} {
		a.mouse(event{kind: evDown, x: x, y: y, button: button})
		a.mouse(event{kind: evUp, x: x, y: y, button: button})
	}
	if a.settings != s || s.group != scrollingSettings || a.treeMenu != nil {
		t.Fatal("other buttons changed the tabs")
	}
	x, y = middle(scrollingSettings)
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	a.mouse(event{kind: evMouse, x: x - 200, y: y})
	a.settingsView()
	a.mouse(event{kind: evUp, x: x - 200, y: y, button: 1})
	if s.tabs != before || s.group != scrollingSettings || a.tabRow.drag != nil {
		t.Fatal("dragging moved a tab")
	}

	// An open font menu takes the click, as it does over other controls.
	a.showSettings(appearanceSettings)
	s.open, s.menu = true, box{40, 200, 200, 90}
	x, y = middle(projectSettings)
	a.clickAt(x, y)
	if s.open || s.group != appearanceSettings {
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
		{event{key: "Tab", ctrl: true}, editorSettings},
		{event{key: "Tab", ctrl: true, shift: true}, appearanceSettings},
		{event{key: "Tab", ctrl: true, shift: true}, extensionsSettings},
		{event{key: "Tab", ctrl: true}, appearanceSettings},
		{event{key: "4", ctrl: true}, scrollingSettings},
		{event{key: "9", ctrl: true}, scrollingSettings},
		{event{key: "2", ctrl: true}, editorSettings},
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
	a.key(event{key: "2", ctrl: true})
	a.settingsView()
	// Tab alone still walks through the controls of the open group.
	a.key(event{key: "Tab"})
	if s.group != editorSettings || s.focus != showNumbers {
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
		a.showSettings(editorSettings)
		a.settingsView()
		controls := map[setting]box{}
		for _, c := range a.settings.controls {
			controls[c.id] = c.box
		}
		m, step, find := controls[showMinimap], controls[mapWider], controls[hideFindOnBlur]
		if w == 1100 {
			if find.y != m.y || find.x < step.x+step.w {
				t.Fatal("expected find toggle beside minimap width", m, step, find)
			}
		} else if find.x != m.x || find.y < m.y+m.h {
			t.Fatal("expected find toggle below minimap", m, find)
		}
	}
}

func TestAppearanceOrder(t *testing.T) {
	a := themePickerApp(t)
	press(a, "Escape", 0)
	a.settingsView()
	previous := a.pageScroll().origin() + a.settings.top() + a.previewHeight()
	for _, id := range []setting{interfaceFamily, fontFamily, themeFamily, firstTheme, firstLogoColor, autoStatusColor, slantSlider, curveSlider} {
		var y int
		for _, c := range a.settings.controls {
			if c.id == id {
				y = c.y
			}
		}
		if y <= previous {
			t.Fatalf("control %d at %d after %d", id, y, previous)
		}
		previous = y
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
	if hit, ok := s.tabAt(next.x, tabTop); !ok || hit != editorSettings {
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
		group  settingsGroup
		less   setting
		change func(*preferences)
	}{
		{appearanceSettings, interfaceDown, func(p *preferences) { p.InterfaceSize = 17.5 }},
		{appearanceSettings, sizeDown, func(p *preferences) { p.FontSize = 18 }},
		{appearanceSettings, heightDown, func(p *preferences) { p.LineHeight = 180 }},
		{appearanceSettings, scaleDown, func(p *preferences) { p.Scale = 125 }},
		{appearanceSettings, slantDown, func(p *preferences) { p.TabSlantAngle = 0 }},
		{appearanceSettings, curveDown, func(p *preferences) { p.TabCurveRadius = 100 }},
		{editorSettings, mapNarrower, func(p *preferences) { p.MinimapWidth = 128 }},
		{scrollingSettings, speedDown, func(p *preferences) { p.ScrollSpeed = 5 }},
		{scrollingSettings, smoothDown, func(p *preferences) { p.SmoothFactor = 0.9 }},
		{scrollingSettings, powerDown, func(p *preferences) { p.AdaptivePower = 2 }},
		{projectSettings, fetchLess, func(p *preferences) { p.FetchMinutes = 30 }},
	} {
		a := settingsApp(1100)
		a.h = 1100
		a.cadence.discrete = true
		a.prefs.AutoFetch = true
		want := a.prefs
		tc.change(&a.prefs)
		must(t, a.prefs.save())
		a.showSettings(tc.group)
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
	a.showSettings(editorSettings)
	a.prefs.MinimapWidth = 128
	a.settingsView()
	if len(a.settings.values) != 1 {
		t.Fatal("expected one enabled stepper")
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
