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
	dejavuBoldPath = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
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
			"Go Mono":                    {"Go-Mono.ttf", "GoMono-Regular.ttf"},
			"monospace":                  {"JetBrainsMono-Regular.ttf", "FiraCode-Regular.ttf", "consola.ttf", "Menlo.ttc", "Courier New.ttf", "lucon.ttf"},
			"sans-serif":                 {"segoeui.ttf", "Arial.ttf", "Helvetica.ttc"},
			"sans-serif:weight=semibold": {"seguisb.ttf", "Arial Bold.ttf", "segoeuib.ttf"},
			"emoji":                      {"seguiemj.ttf", "Apple Color Emoji.ttc"},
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
	mono, sans, strong *opentype.Font
	path               string
}

func loadFonts(paths ...string) (systemFonts, error) {
	mono, path := codeFont(paths)
	if mono == nil {
		return systemFonts{path: path}, errors.New("install a monospace font such as DejaVu Sans Mono or set QUACK_FONT to a monospace TTF file")
	}
	sans, strong := interfaceFonts(mono)
	return systemFonts{mono, sans, strong, path}, nil
}

func codeFont(paths []string) (*opentype.Font, string) {
	for _, path := range paths {
		if f := readMono(path); f != nil {
			return f, path
		}
	}
	path := matchFont("monospace")
	return readMono(path), path
}

// The interface uses DejaVu Sans where it is installed, then the system's
// sans-serif font, then the code font.
func interfaceFonts(mono *opentype.Font) (sans, strong *opentype.Font) {
	if sans = readFont(dejavuSansPath); sans != nil {
		strong = readFont(dejavuBoldPath)
	} else if sans = readFont(matchFont("sans-serif")); sans != nil {
		strong = readFont(matchFont("sans-serif:weight=semibold"))
	} else {
		sans = mono
	}
	if strong == nil {
		strong = sans
	}
	return sans, strong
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
