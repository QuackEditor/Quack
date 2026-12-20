package main

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogoDragAndSearch(t *testing.T) {
	a := scrollApp()
	a.focus = "code"
	a.mouse(event{kind: evDown, x: logoWidth - 1, y: bar / 2, button: 1})
	a.mouse(event{kind: evUp, x: logoWidth, y: bar / 2, button: 1})
	if a.focus != "code" || a.drag != "" || a.closeProject {
		t.Fatal("release over search should cancel the logo click")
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
	requireXDG(t)
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	launcher := filepath.Join(dir, "applications", "qe.desktop")
	icon := filepath.Join(dir, "icons", "hicolor", "scalable", "apps", "qe.svg")
	fallback := filepath.Join(dir, "icons", "hicolor", "48x48", "apps", "qe.png")
	must(t, os.MkdirAll(filepath.Dir(fallback), 0755))
	must(t, os.WriteFile(fallback, []byte("other"), 0644))
	if installLauncher() == nil {
		t.Fatal("replaced another application's icon")
	}
	must(t, os.Remove(fallback))
	must(t, installLauncher())
	must(t, installLauncher())
	entry, err := os.ReadFile(launcher)
	must(t, err)
	exe, err := os.Executable()
	must(t, err)
	if !strings.Contains(desktopEntry, "\nExec=qe %f\n") || strings.Contains(desktopEntry, launcherMarker) {
		t.Fatal("packaged launcher must use qe on PATH")
	}
	for _, s := range []string{
		"Name=QuEdit", "Exec=" + desktopExec(exe) + " %f", "Icon=qe",
		"StartupWMClass=qe", "MimeType=text/plain;", launcherMarker,
	} {
		if !strings.Contains(string(entry), "\n"+s+"\n") {
			t.Fatal("missing", s)
		}
	}
	data, err := os.ReadFile(fallback)
	must(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	must(t, err)
	if img.Bounds().Dx() != 48 || img.Bounds().Dy() != 48 || string(data) != iconPNG {
		t.Fatal("incorrect hicolor PNG fallback")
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
		"/media/My Drive/qe":       `/usr/bin/env "/media/My Drive/qe"`,
		"/media/A=B Drive/qe":      `"/media/A=B Drive/qe"`,
		"/media/100%/qe":           `/usr/bin/env "/media/100%%/qe"`,
	} {
		if got := desktopExec(path); got != want {
			t.Errorf("desktopExec(%q) = %q, want %q", path, got, want)
		}
	}
}
