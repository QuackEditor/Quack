package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/assets/icons/quack"
)

func TestLogoColors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, w := range []int{540, 1100} {
		a := settingsApp(w)
		var ducks []box
		for _, c := range a.settings.controls {
			if c.id < firstLogoColor || c.id >= shortcutFilter {
				continue
			}
			if c.id != firstLogoColor+setting(len(ducks)) || len(ducks) > 0 && c.y != ducks[0].y ||
				a.settingsHit(c.x+c.w/2, c.y+c.h/2) != c.id {
				t.Fatal("misplaced logo choice", w, c)
			}
			ducks = append(ducks, c.box)
		}
		if len(ducks) != 7 || logoAccents[0].role != "" {
			t.Fatal("expected the original logo and six distinct syntax accents")
		}
		i := logoColorIndex("purple")
		b := ducks[i]
		a.mouse(event{kind: evMouse, x: b.x + b.w/2, y: b.y + b.h/2})
		if a.settings.logoHover != firstLogoColor+setting(i) || a.prefs.LogoColor != "" {
			t.Fatal("hover must only preview")
		}
		a.clickAt(a.mx, a.my)
		a.changeSetting(firstTheme + 1)
		saved, err := loadPreferences()
		must(t, err)
		if saved.LogoColor != "purple" || saved.Theme != themes[1].name {
			t.Fatal("color choice did not survive a theme change")
		}
		a.list = nil
		a.logo(iconDuck, 50, 50)
		if len(a.list) != 3 || a.list[0].color != themes[1].purple {
			t.Fatal("did not draw the current theme's purple", a.list)
		}
		a.clickAt(ducks[0].x+3, ducks[0].y+5)
		saved, err = loadPreferences()
		must(t, err)
		if saved.LogoColor != "" {
			t.Fatal("first duck did not reset the logo")
		}
	}
}

func TestLogoAccentChoices(t *testing.T) {
	p := themes[0]
	blue, purple := logoColorIndex("blue"), logoColorIndex("purple")
	p.purple = p.blue
	if p.logoChoice(purple) != blue {
		t.Fatal("duplicate accent")
	}
	for _, c := range []ink{0, 0xffffff, 0xf8f8f8, 0x121418, 0x909090, p.bg} {
		p.purple = c
		if p.logoChoice(purple) != 0 {
			t.Fatalf("neutral color #%06X should fall back to the original logo", c)
		}
	}
	for _, role := range []string{"bg", "pane", "fg", "dim", "muted", "gitNew", "unknown"} {
		if logoColorIndex(role) != 0 {
			t.Fatal("unexpected logo option", role)
		}
	}
	p.function = 0xff5091
	if i := logoColorIndex("function"); i == 0 || p.logoChoice(i) != i {
		t.Fatal("missing distinct function color")
	}
}

func TestLogoMasks(t *testing.T) {
	p := &painter{scale: 1.5}
	for id := range logoSize {
		img := p.logoImage(logoKind(id))
		m := logoMasks(img)
		for i, alpha := range m[0].Pix {
			if alpha != img.Pix[4*i+3] || m[1].Pix[i] > alpha || m[2].Pix[i] > alpha {
				t.Fatal("tint changed the silhouette", id, i)
			}
		}
	}
}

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
	launcher := filepath.Join(dir, "applications", "quack.desktop")
	icon := filepath.Join(dir, "icons", "hicolor", "scalable", "apps", "quack.svg")
	fallback := filepath.Join(dir, "icons", "hicolor", "48x48", "apps", "quack.png")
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
	if !strings.Contains(desktopEntry, "\nExec=quack -- %u\n") || strings.Contains(desktopEntry, launcherMarker) {
		t.Fatal("packaged launcher must use quack on PATH")
	}
	for _, s := range []string{
		"Name=Quack", "Exec=" + desktopExec(exe) + " -- %u", "Icon=quack",
		"StartupWMClass=quack", "MimeType=text/plain;x-scheme-handler/quack;", launcherMarker,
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
	if string(svg) != iconSVG || !strings.Contains(iconSVG, "#FFF78F") || !strings.Contains(iconSVG, "#F74D20") {
		t.Fatal("launcher did not use the supplied duck")
	}
	must(t, os.WriteFile(launcher, []byte("[Desktop Entry]\nIcon=other\n"), 0644))
	if installLauncher() == nil {
		t.Fatal("replaced another launcher")
	}
}

func TestWelcomeImage(t *testing.T) {
	cfg, err := png.DecodeConfig(bytes.NewReader(icons.Welcome))
	must(t, err)
	if cfg.Width != 512 || cfg.Height != 512 {
		t.Fatal("welcome asset should cover the largest atlas tile pair", cfg)
	}
	p := &painter{scale: 1.7}
	for _, kind := range []logoKind{iconStartDuck, iconWelcomeDuck} {
		size := p.px(logoSize[kind])
		img := p.welcomeImage(size)
		if len(img.Pix) != 4*size*size {
			t.Fatal("retained more than the displayed image")
		}
		shadow := iconStartShadow
		if kind == iconWelcomeDuck {
			shadow = iconWelcomeShadow
		}
		mask := p.iconMask(shadow)
		if mask.Rect != img.Rect || p.welcomeImage(size) != img {
			t.Fatal("shadow should reuse the scaled logo")
		}
	}
	if p.welcomeImage(600).Rect.Dx() != 511 {
		t.Fatal("logo exceeds the atlas limit")
	}
}

func TestWindowIcon(t *testing.T) {
	for _, source := range [][]byte{icons.Window, icons.Welcome} {
		src := decodeIcon(source)
		for _, size := range []int{64, 128, 256} {
			img := scaleIcon(src, size)
			for _, p := range [][2]int{{0, 0}, {27, 21}, {40, 41}, {62, 62}} {
				if img.NRGBAAt(p[0]*size/64, p[1]*size/64).A != 0 {
					t.Fatal("expected transparency", size, p)
				}
			}
			body, bill := img.NRGBAAt(40*size/64, 25*size/64), img.NRGBAAt(10*size/64, 30*size/64)
			if body.A != 255 || bill.A != 255 || body.R < 220 || body.G < 180 || bill.G >= body.G {
				t.Fatal("incorrect duck colors", body, bill)
			}
		}
	}
}

func TestDesktopExec(t *testing.T) {
	for path, want := range map[string]string{
		"/home/user/.local/bin/quack": "/home/user/.local/bin/quack",
		"/media/My Drive/quack":       `/usr/bin/env "/media/My Drive/quack"`,
		"/media/A=B Drive/quack":      `"/media/A=B Drive/quack"`,
		"/media/100%/quack":           `/usr/bin/env "/media/100%%/quack"`,
	} {
		if got := desktopExec(path); got != want {
			t.Errorf("desktopExec(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestStartupIcons(t *testing.T) {
	for _, welcome := range []bool{false, true} {
		p := &painter{scale: 1.7}
		icon := <-p.prepareIcons(p.scale, welcome)
		if !bytes.Equal(icon.Pix, appIcon(128).Pix) {
			t.Fatal("window icon changed")
		}
		if !welcome {
			if p.welcomeDuck != nil {
				t.Fatal("loaded welcome artwork for a project")
			}
			continue
		}
		want := &painter{scale: p.scale}
		if p.welcomeDuck == nil || p.welcomeDuck != p.logoImage(iconStartDuck) ||
			!bytes.Equal(p.welcomeDuck.Pix, want.logoImage(iconStartDuck).Pix) {
			t.Fatal("startup changed the welcome logo")
		}
		if !bytes.Equal(p.logoImage(iconWelcomeDuck).Pix, want.logoImage(iconWelcomeDuck).Pix) {
			t.Fatal("compact layout reused the larger logo")
		}
	}
}
