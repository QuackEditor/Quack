package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/math/fixed"
)

func TestSystemFontOrder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("QUACK_FONT", firaCodePath)
	t.Setenv("QC_FONT", dejavuMonoPath)
	for _, pair := range [][2]string{{dejavuMonoPath, dejavuMonoPath}, {"", firaCodePath}} {
		f, err := editorFonts(pair[0], "")
		must(t, err)
		if f.path != pair[1] || f.sans == nil || f.strong == nil {
			t.Fatal("font preference", pair, f.path)
		}
	}
	bad := fixture(t, "broken.ttf", "invalid")
	t.Setenv("QUACK_FONT", bad)
	f, err := editorFonts(filepath.Join(dir, "missing.ttf"), "")
	must(t, err)
	if f.sans == nil || f.sans == f.mono || f.strong == f.sans {
		t.Fatal("DejaVu Sans needs no font lookup")
	}
	if f.path != dejavuMonoPath {
		t.Fatal("legacy QC_FONT ignored", f.path)
	}
	if _, err := loadFonts("", bad, dejavuSansPath); err == nil || !strings.Contains(err.Error(), "QUACK_FONT") {
		t.Fatal("missing mono guidance", err)
	}
	for _, f := range installedFonts("", true) {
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
			f, err := loadFonts("", "")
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

func TestLabelSpacing(t *testing.T) {
	sans := readFont(dejavuSansPath)
	for _, dpi := range []scale{1, 1.25, 2} {
		p := &painter{palette: &themes[0], win: &window{}, w: 4000, h: 100, scale: dpi}
		p.full()
		f := newFace(sans, dpi.px(13))
		// Presize every glyph so the test never uploads to a texture.
		text := "Ln 1, Col 1 · approval on macOS and Windows, illegible minimum"
		exact := 0.0
		for _, r := range text {
			advance, ok := f.GlyphAdvance(r)
			if !ok {
				t.Fatal("font lacks", string(r))
			}
			exact += float64(advance) / 64 / float64(dpi)
			whole := dpi.logical(advance.Round())
			f.glyphs[r] = glyph{at: box{int(r), 0, 1, 1}, advance: whole,
				sub: int(math.Round(float64(advance)/float64(dpi))) - whole*64}
		}
		width := p.width(&f, text)
		if math.Abs(float64(width)-exact) > 1.1 {
			t.Fatal("rounding changed the width", dpi, width, exact)
		}
		if end := p.labelAt(&f, 10, 20, text, 0xffffff); end != 10+width || len(p.list) == 0 {
			t.Fatal("drawn width differs from measured width", dpi, end-10, width)
		}
		// Every letter lands within a step of its exact position.
		pen, i := 0.0, 0
		for _, r := range text {
			q := p.list[i]
			got := float64(q.x)
			if want := float64(dpi.px(10)) + pen; math.Abs(got-want) > 1.1 {
				t.Fatal("letter drifted", dpi, i, string(r), got, want)
			}
			advance, _ := f.GlyphAdvance(r)
			pen, i = pen+float64(advance)/64, i+1
		}
	}
}

func TestInterfaceFontBold(t *testing.T) {
	if nativeFontDirs() != nil {
		t.Skip("uses Linux font paths")
	}
	f, err := editorFonts("", dejavuSansPath)
	must(t, err)
	if f.sansPath != dejavuSansPath || f.strong == nil {
		t.Fatal("no bold file", f.sansPath)
	}
	// A font without a bold file is thickened instead.
	f.strong = nil
	plain, bold := newFace(f.sans, 14), f.strongFace(14)
	defer plain.Close()
	defer bold.Close()
	ink := func(v face) (n int) {
		at, mask, from, _, ok := v.Glyph(fixed.Point26_6{}, 'l')
		if !ok {
			t.Fatal("no glyph")
		}
		for y := 0; y < at.Dy(); y++ {
			for x := 0; x < at.Dx(); x++ {
				_, _, _, a := mask.At(from.X+x, from.Y+y).RGBA()
				n += int(a >> 8)
			}
		}
		return n
	}
	if p, b := ink(plain), ink(bold); b <= p || b > 2*p {
		t.Fatal("bold ink", p, b)
	}
	p, _ := plain.GlyphAdvance('l')
	b, _ := bold.GlyphAdvance('l')
	if _, _, _, drawn, _ := bold.Glyph(fixed.Point26_6{}, 'l'); b <= p || drawn != b {
		t.Fatal("bold advance", p, b, drawn)
	}
}
