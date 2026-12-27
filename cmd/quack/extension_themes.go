package main

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The first frame (including Welcome) precedes extension discovery. Cache
// just the selected palette as a single comparable preference. A built-in
// theme keeps the original Theme string and has no cache.
type savedTheme struct {
	ID, Name string
	Colors   [len(extbridge.ThemeColors)]ink
}

// In the same order as extbridge.ThemeColors. Only used at selection, launch
// and discovery. Painting keeps the native palette and pointer-based caches.
func (p *palette) slots() [len(extbridge.ThemeColors)]*ink {
	return [...]*ink{
		&p.bg, &p.pane, &p.top, &p.border, &p.hover, &p.active, &p.lineBG, &p.selection,
		&p.fg, &p.dim, &p.muted, &p.blue, &p.teal, &p.purple, &p.green, &p.gold, &p.red,
		&p.function, &p.match, &p.thumb, &p.searchHit, &p.gitNew, &p.gitChanged, &p.incoming,
	}
}

func (s *extensionScan) addThemes(x *installedExtension) {
	for key, theme := range x.Themes {
		if s.themes == nil {
			s.themes = make(map[string]savedTheme)
		}
		t := savedTheme{ID: x.ID + "/" + key, Name: x.Name + ": " + theme.Name}
		for i, base := range themeFor(theme.Base).slots() {
			t.Colors[i] = *base
			if value, ok := theme.Colors[extbridge.ThemeColors[i]]; ok {
				rgb, _ := strconv.ParseUint(value[1:], 16, 24) // checked by ReadManifest
				t.Colors[i] = ink(rgb)
			}
		}
		s.themes[t.ID] = t
	}
}

func (p *preferences) selectedPalette() *palette {
	if p.Pack.ID == "" || p.Theme != p.Pack.ID {
		return themeFor(p.Theme)
	}
	return p.Pack.palette()
}

func (t *savedTheme) palette() *palette {
	theme := &palette{name: t.Name}
	for i, slot := range theme.slots() {
		*slot = t.Colors[i]
	}
	return theme
}

func (s *extensionScan) themeChoices() []fontChoice {
	choices := make([]fontChoice, 0, len(s.themes))
	// Keep the stable IDs out of the menu unless two labels are identical.
	counts := make(map[string]int, len(s.themes))
	for _, t := range s.themes {
		counts[t.Name]++
	}
	for id, t := range s.themes {
		name := t.Name
		if counts[name] > 1 {
			name += " · " + id
		}
		choices = append(choices, fontChoice{name, id})
	}
	slices.SortFunc(choices, func(a, b fontChoice) int { return cmp.Compare(a.name, b.name) })
	return choices
}

// Filter the original, sorted choices. Keep the preview if it still matches.
func (a *app) filterThemes() {
	s := a.settings
	a.hoverTheme(0)
	current := a.prefs.Theme
	if s.fontIndex >= 0 {
		current = s.fonts[s.fontIndex].path
	}
	words := strings.Fields(strings.ToLower(s.keys.filter.text))
	s.fonts = make([]fontChoice, 0, len(s.themeChoices))
	for _, choice := range s.themeChoices {
		// The slug also finds names like Rosé Pine when typing "rose".
		_, slug, _ := strings.Cut(choice.path, "/")
		name := strings.ToLower(choice.name + " " + slug)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			s.fonts = append(s.fonts, choice)
		}
	}
	s.fontIndex = s.currentFont(current)
	if s.fontIndex < 0 && len(s.fonts) > 0 {
		s.fontIndex = 0
	}
	s.fontScroll = position(max(0, s.fontIndex-2))
	a.previewTheme()
}

// Only change the live colors. The saved theme and its startup cache stay
// untouched until a row is accepted through changeSetting.
func (a *app) previewTheme() {
	s := a.settings
	a.palette = s.originalTheme
	if s.fontIndex >= 0 {
		if t, ok := a.extensions.themes[s.fonts[s.fontIndex].path]; ok {
			a.palette = t.palette()
		}
	}
	a.paint = true
}

// A hover temporarily covers either the saved palette or a keyboard preview.
// Only pointer motion starts a hover, so a stationary mouse can't undo a key.
func (a *app) hoverTheme(id setting) {
	s := a.settings
	if s == nil {
		return
	}
	s.logoHover = 0
	if !s.open && s.group == appearanceSettings && id >= firstLogoColor && id < firstLogoColor+setting(len(extbridge.ThemeColors)) {
		s.logoHover = id
	}
	if id == s.themeHover {
		return
	}
	if s.themeHover != 0 {
		a.palette = s.beforeHover
		s.themeHover, s.beforeHover = 0, nil
		a.paint = true
	}
	if s.group != appearanceSettings || a.drag != "" || a.picker != nil {
		return
	}
	var next *palette
	switch {
	case !s.open && id >= firstTheme && id < firstTheme+setting(len(themes)):
		next = &themes[id-firstTheme]
	case s.searchingThemes() && id >= firstFont && id < firstFont+setting(len(s.fonts)):
		t, ok := a.extensions.themes[s.fonts[id-firstFont].path]
		if !ok {
			return
		}
		next = t.palette()
	default:
		return
	}
	s.themeHover, s.beforeHover = id, a.palette
	a.palette = next
	a.paint = true
}

func (s *extensionScan) updateTheme(p *preferences) bool {
	old := p.Pack
	if old.ID == "" {
		return false
	}
	if t, ok := s.themes[old.ID]; ok {
		if t == old {
			return false
		}
		p.Pack = t
	} else {
		id, _, _ := strings.Cut(old.ID, "/")
		if s.incomplete && s.removed != id && s.byID(id) == nil {
			return false
		}
		p.Theme, p.Pack = themes[0].name, savedTheme{}
	}
	return true
}

// Only refresh a selection that was saved before discovery began. An older
// window must not undo a later selection (even a selection of another pack).
func (s *extensionScan) refreshSavedTheme(before savedTheme) {
	p := preferences{Theme: before.ID, Pack: before}
	if !s.updateTheme(&p) {
		return
	}
	lock, err := settingsLock()
	if err == nil {
		defer lock.Close()
		var saved preferences
		saved, err = loadPreferences()
		if err == nil && saved.Pack == before {
			saved.Theme, saved.Pack = p.Theme, p.Pack
			err = saved.save()
		}
	}
	if err != nil {
		s.problems = append(s.problems, "Could not update theme · "+err.Error())
	}
}

func settingsLock() (*os.File, error) {
	path, err := settingsPath()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockSession(f); err != nil {
		f.Close()
		return nil, errors.New("another window is saving settings")
	}
	return f, nil
}

func (a *app) checkThemes() {
	a.hoverTheme(0)
	if a.settings != nil && a.settings.searchingThemes() {
		a.closeSettingsMenu()
	}
	if a.extensions.updateTheme(&a.prefs) {
		a.palette = a.prefs.selectedPalette()
		a.paint = true
	}
}
