package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	builtInMono    = "builtin:go-mono" // Legacy settings only.
	dejavuMonoPath = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"
	firaCodePath   = "/usr/share/fonts/truetype/firacode/FiraCode-Regular.ttf"
	dejavuSansPath = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
)

func jetBrainsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/fonts/JetBrainsMono-Regular.ttf")
}

func nativeFontDirs() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		return []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts"), filepath.Join(os.Getenv("WINDIR"), "Fonts")}
	case "darwin":
		return []string{filepath.Join(home, "Library/Fonts"), "/Library/Fonts", "/System/Library/Fonts", "/System/Library/Fonts/Supplemental"}
	}
	return nil
}
func matchFont(family string) string {
	if dirs := nativeFontDirs(); dirs != nil {
		names := map[string][]string{
			"Go Mono":    {"Go-Mono.ttf", "GoMono-Regular.ttf"},
			"monospace":  {"JetBrainsMono-Regular.ttf", "FiraCode-Regular.ttf", "consola.ttf", "Menlo.ttc", "Courier New.ttf", "lucon.ttf"},
			"sans-serif": {"segoeui.ttf", "Arial.ttf", "Helvetica.ttc"},
			"emoji":      {"seguiemj.ttf", "Apple Color Emoji.ttc"},
		}
		for _, name := range names[family] {
			for _, dir := range dirs {
				if path := filepath.Join(dir, name); regularSize(path) > 0 {
					return path
				}
			}
		}
		return ""
	}
	out, err := exec.Command("fc-match", "-f", "%{family[0]}\t%{file}", family).Output()
	name, path, ok := strings.Cut(string(out), "\t")
	// Fontconfig also returns substitutes for missing named families.
	if err != nil || !ok || family == "Go Mono" && !strings.EqualFold(name, family) {
		return ""
	}
	return path
}

func readFont(path string) *opentype.Font {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if strings.EqualFold(filepath.Ext(path), ".ttc") {
		if collection, e := opentype.ParseCollection(b); e == nil {
			f, _ := collection.Font(0)
			return f
		}
	}
	f, err := opentype.Parse(b)
	if err != nil {
		return nil
	}
	return f
}

func readMono(path string) *opentype.Font {
	f := readFont(path)
	if f == nil {
		return nil
	}
	// A bare Fontconfig installation can substitute a proportional face.
	var width fixed.Int26_6
	for _, r := range "Mi" {
		g, err := f.GlyphIndex(nil, r)
		if err != nil || g == 0 {
			return nil
		}
		w, err := f.GlyphAdvance(nil, g, fixed.I(16), font.HintingNone)
		if err != nil || w <= 0 || width != 0 && w != width {
			return nil
		}
		width = w
	}
	return f
}

type systemFonts struct {
	mono, sans *opentype.Font
	path       string
}

func loadFonts(paths ...string) (systemFonts, error) {
	var fonts systemFonts
	for _, path := range paths {
		if f := readMono(path); f != nil {
			fonts.mono, fonts.path = f, path
			break
		}
	}
	if fonts.mono == nil {
		fonts.path = matchFont("monospace")
		fonts.mono = readMono(fonts.path)
		if fonts.mono == nil {
			return fonts, errors.New("install a monospace font such as DejaVu Sans Mono or set QUACK_FONT to a monospace TTF file")
		}
	}
	fonts.sans = sansFont(dejavuSansPath, fonts.mono)
	return fonts, nil
}

func sansFont(path string, mono *opentype.Font) *opentype.Font {
	if f := readFont(path); f != nil {
		return f
	}
	if f := readFont(matchFont("sans-serif")); f != nil {
		return f
	}
	return mono
}

func editorFonts(selected string) (systemFonts, error) {
	return loadFonts(selected, os.Getenv("QUACK_FONT"), os.Getenv("QE_FONT"), os.Getenv("QC_FONT"), jetBrainsPath(), firaCodePath, dejavuMonoPath)
}

func nativeFallbackPaths() []string {
	dirs := nativeFontDirs()
	if dirs == nil {
		return nil
	}
	paths := []string{}
	for _, name := range []string{"msyh.ttc", "YuGothR.ttc", "malgun.ttf", "Nirmala.ttf", "segoeui.ttf", "PingFang.ttc", "Hiragino Sans GB.ttc", "AppleSDGothicNeo.ttc", "Kohinoor.ttc", "Arial Unicode.ttf"} {
		for _, dir := range dirs {
			if path := filepath.Join(dir, name); regularSize(path) > 0 {
				paths = append(paths, path)
				break
			}
		}
	}
	return paths
}
