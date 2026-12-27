package main

import (
	"os"
	"slices"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func themePickerApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(1100)
	a.small.glyphs['↑'], a.small.glyphs['↓'] = a.small.glyphs['x'], a.small.glyphs['x']
	a.extensions.addThemes(&installedExtension{Manifest: &extbridge.Manifest{
		ID: "test.plenty", Name: "Plenty Themes",
		Themes: map[string]extbridge.Theme{
			"night-owl": {Name: "Night Owl", Base: "Nord"},
			"night-sky": {Name: "Night Sky", Base: "Monokai"},
			"summer":    {Name: "Summer", Base: "Daylight"},
		},
	}})
	a.settingsView()
	a.changeSetting(themeFamily)
	a.settingsView()
	return a
}

func TestInstalledThemePreview(t *testing.T) {
	a := themePickerApp(t)
	s := a.settings
	original, prefs := a.palette, a.prefs
	preview := func(id string) {
		t.Helper()
		want := a.extensions.themes["test.plenty/"+id]
		if !s.open || a.prefs != prefs || *a.palette != *want.palette() || s.fontIndex < 0 || s.fonts[s.fontIndex].path != want.ID {
			t.Fatalf("preview %s: got %s, saved %s", id, a.palette.name, a.prefs.Theme)
		}
	}
	press(a, "Down", 0)
	preview("night-owl")
	press(a, "Up", 0)
	preview("summer")
	a.typed("NiGhT")
	press(a, "Space", 0)
	a.typed(" ")
	a.typed("plenty")
	if s.keys.filter.text != "NiGhT plenty" || len(s.fonts) != 2 {
		t.Fatal(s.keys.filter.text, s.fonts)
	}
	preview("night-owl")
	press(a, "Down", 0)
	preview("night-sky")
	press(a, "Up", 0)
	preview("night-owl")
	press(a, "Escape", 0)
	if s.open || a.form() != nil || a.palette != original || a.prefs != prefs {
		t.Fatal("Escape did not cancel the preview")
	}
	path, err := settingsPath()
	must(t, err)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("preview touched settings", err)
	}
	press(a, "Space", 0)
	a.typed(" ")
	if !s.open || s.keys.filter.text != "" || len(s.fonts) != 3 {
		t.Fatal("reopening did not reset the search")
	}
	a.typed("night")
	press(a, "Down", 0)
	press(a, "Return", 0)
	saved, err := loadPreferences()
	must(t, err)
	if s.open || saved.Theme != "test.plenty/night-sky" || a.prefs.Pack != saved.Pack || *a.palette != *saved.selectedPalette() {
		t.Fatal("Enter did not save the preview", saved.Theme)
	}
	original, prefs = a.palette, a.prefs
	a.changeSetting(themeFamily)
	press(a, "Up", 0)
	preview("night-owl")
	press(a, "Escape", 0)
	if a.palette != original || a.prefs != prefs {
		t.Fatal("did not restore the installed theme")
	}
}

func TestInstalledThemeFilter(t *testing.T) {
	a := themePickerApp(t)
	s := a.settings
	original := a.palette
	a.clickAt(s.keys.filterBox.x+4, s.keys.filterBox.y+10)
	a.typed("night sky")
	a.typed("x")
	a.settingsView()
	for _, k := range []string{"Down", "Up", "PageDown", "PageUp", "Return"} {
		press(a, k, 0)
	}
	a.clickAt(s.menu.x+45, s.menu.y+10)
	if !s.open || len(s.fonts) != 0 || a.palette != original {
		t.Fatal("empty result was selectable")
	}
	press(a, "Backspace", 0)
	a.settingsView()
	if len(s.fonts) != 1 || a.palette.name != "Plenty Themes: Night Sky" {
		t.Fatal(s.fonts, a.palette.name)
	}
	a.clickAt(s.menu.x+45, s.menu.y+10)
	if s.open || a.prefs.Theme != "test.plenty/night-sky" || a.palette.name != "Plenty Themes: Night Sky" {
		t.Fatal("click did not apply the filtered row")
	}
}

func TestInstalledThemeDismissal(t *testing.T) {
	for name, dismiss := range map[string]func(*app){
		"outside": func(a *app) { a.clickAt(10, a.h-10) },
		"tab":     func(a *app) { press(a, "Tab", 0) },
		"rescan":  (*app).checkThemes,
		"vim":     func(a *app) { a.prefs.KeyboardMode = vimMode; press(a, "Escape", 0) },
		"group":   func(a *app) { a.showSettings(editorSettings) },
		"close":   (*app).toggleSettings,
	} {
		t.Run(name, func(t *testing.T) {
			a := themePickerApp(t)
			original := a.palette
			a.typed("night")
			if a.palette == original {
				t.Fatal("no preview")
			}
			dismiss(a)
			if a.palette != original || a.settings != nil && a.settings.open {
				t.Fatal("closing the menu kept the preview")
			}
		})
	}
}

func TestInstalledThemeLabels(t *testing.T) {
	var scan extensionScan
	add := func(id string) {
		scan.addThemes(&installedExtension{Manifest: &extbridge.Manifest{
			ID: id, Name: "Ocean",
			Themes: map[string]extbridge.Theme{"deep-blue": {Name: "Deep Blue", Base: "Nord"}},
		}})
	}
	add("pond.ocean")
	const id = "pond.ocean/deep-blue"
	const label = "Ocean: Deep Blue"
	if got := scan.themeChoices(); !slices.Equal(got, []fontChoice{{label, id}}) {
		t.Fatal(got)
	}
	p := preferences{Theme: id, Pack: savedTheme{ID: id, Name: "Deep Blue"}}
	if !scan.updateTheme(&p) || p.Pack.Name != label || p.Theme != id {
		t.Fatal("refreshing the saved label changed the selection", p)
	}
	add("wave.ocean")
	if got := scan.themeChoices(); !slices.Equal(got, []fontChoice{
		{label + " · " + id, id},
		{label + " · wave.ocean/deep-blue", "wave.ocean/deep-blue"},
	}) {
		t.Fatal(got)
	}
}
