package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemFontOrder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("QUACK_FONT", firaCodePath)
	t.Setenv("QC_FONT", dejavuMonoPath)
	for _, pair := range [][2]string{{dejavuMonoPath, dejavuMonoPath}, {"", firaCodePath}} {
		f, err := editorFonts(pair[0])
		must(t, err)
		if f.path != pair[1] || f.sans == nil {
			t.Fatal("font preference", pair, f.path)
		}
	}
	bad := fixture(t, "broken.ttf", "invalid")
	t.Setenv("QUACK_FONT", bad)
	f, err := editorFonts(filepath.Join(dir, "missing.ttf"))
	must(t, err)
	if sansFont(bad, f.mono) != f.mono {
		t.Fatal("missing UI fallback")
	}
	if f.path != dejavuMonoPath {
		t.Fatal("legacy QC_FONT ignored", f.path)
	}
	if _, err := loadFonts(bad, dejavuSansPath); err == nil || !strings.Contains(err.Error(), "QUACK_FONT") {
		t.Fatal("missing mono guidance", err)
	}
	for _, f := range installedFonts("") {
		if f.path == builtInMono {
			t.Fatal("uninstalled font in picker")
		}
	}
}

func TestLegacyFont(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	p := defaults()
	p.FontFile = builtInMono
	must(t, p.save())
	for _, family := range []string{"", "DejaVu Sans Mono", "Go Mono"} {
		want := ""
		if family != "" {
			script := "#!/bin/sh\nprintf '%s\\t%s' '" + family + "' '" + dejavuMonoPath + "'\n"
			must(t, os.WriteFile(filepath.Join(dir, "fc-match"), []byte(script), 0700))
			f, err := loadFonts("")
			must(t, err)
			if f.path != dejavuMonoPath {
				t.Fatal("monospace fallback", f.path)
			}
		}
		if family == "Go Mono" {
			want = dejavuMonoPath
		}
		got, err := loadPreferences()
		must(t, err)
		if got.FontFile != want {
			t.Fatal("legacy font", family, got.FontFile)
		}
	}
}

func TestInvalidLiveFont(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.settings = &settingsPage{}
	a.win = &window{pixelScale: 1.5}
	a.fonts()
	before := a.code.Face
	p := a.prefs
	p.FontFile = fixture(t, "bad.ttf", "no font")
	a.applyPreferences(p, false)
	if a.code.Face != before || a.settings.problem == "" || a.prefs.FontFile != "" {
		t.Fatal("lost valid font")
	}
	path, err := settingsPath()
	must(t, err)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("persisted invalid choice")
	}
}
