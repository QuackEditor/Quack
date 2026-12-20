package main

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogoDragAndSearch(t *testing.T) {
	a := scrollApp()
	a.focus = "code"
	a.mouse(event{kind: evDown, x: logoWidth - 1, y: bar / 2, button: 1})
	if a.focus != "code" || a.drag != "" {
		t.Fatal("logo click entered search")
	}
	a.settings = &settingsPage{}
	if a.settingsHit(logoWidth-1, bar/2) != 0 || a.settingsHit(logoWidth, bar/2) != backToEditor {
		t.Fatal("logo overlaps Back to editor")
	}
	a.settings = nil
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	for _, w := range []int{150, fullSearchWidth - 1, fullSearchWidth, 260} {
		a.Width = w
		a.search.set("xxxx")
		b := a.searchBox()
		if b.x < logoWidth || b.w < 40 || b.x+b.w > w-32 {
			t.Fatalf("bad search bounds at width %d: %+v", w, b)
		}
		a.mouse(event{kind: evDown, x: b.x + 1 + 16, y: bar / 2, button: 1})
		if a.focus != "search" || a.drag != "input" || a.search.at != 2 {
			t.Fatalf("search caret misplaced at width %d", w)
		}
		a.mouse(event{kind: evUp, button: 1})
	}
}

func TestDesktopIcons(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	launcher := filepath.Join(dir, "applications", "qe.desktop")
	icon := filepath.Join(dir, "icons", "hicolor", "scalable", "apps", "qe.svg")
	must(t, installLauncher())
	must(t, installLauncher())
	entry, err := os.ReadFile(launcher)
	must(t, err)
	for _, s := range []string{"Name=QuEdit", "Icon=qe", "StartupWMClass=qe", launcherMarker} {
		if !strings.Contains(string(entry), "\n"+s+"\n") {
			t.Fatal("missing", s)
		}
	}
	svg, err := os.ReadFile(icon)
	must(t, err)
	if string(svg) != iconSVG || !strings.Contains(iconSVG, "#FFD44D") || !strings.Contains(iconSVG, "#FF8635") {
		t.Fatal("launcher did not use the supplied duck")
	}
	must(t, os.WriteFile(launcher, []byte("[Desktop Entry]\nIcon=other\n"), 0644))
	if installLauncher() == nil {
		t.Fatal("replaced another launcher")
	}
}

func TestWindowIcon(t *testing.T) {
	for _, scale := range []int{1, 2, 4} {
		img := appIcon(64 * scale)
		for _, p := range [][2]int{{0, 0}, {25, 20}, {40, 39}, {60, 60}} {
			if img.NRGBAAt(p[0]*scale, p[1]*scale).A != 0 {
				t.Fatal("expected transparency", p)
			}
		}
		if img.NRGBAAt(40*scale, 25*scale) != (color.NRGBA{255, 212, 77, 255}) || img.NRGBAAt(10*scale, 30*scale) != (color.NRGBA{255, 134, 53, 255}) {
			t.Fatal("incorrect duck colors")
		}
	}
}

func TestDesktopExec(t *testing.T) {
	for path, want := range map[string]string{
		"/home/user/.local/bin/qe": "/home/user/.local/bin/qe",
		"/media/My Drive/qe":       `"/media/My Drive/qe"`,
		"/media/100%/qe":           `"/media/100%%/qe"`,
	} {
		if got := desktopExec(path); got != want {
			t.Errorf("desktopExec(%q) = %q, want %q", path, got, want)
		}
	}
}
