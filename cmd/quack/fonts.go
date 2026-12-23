package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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
	mono         *opentype.Font
	sans, strong uiFont
	path         string
}

// uiFont is either a FreeType instance or an outline for the Go rasterizer.
type uiFont struct {
	outline *opentype.Font
	native  *labelFont
}

func (f uiFont) ok() bool { return f.outline != nil || f.native != nil }

func (f uiFont) face(px int) face {
	if f.native != nil {
		if v := f.native.sized(px); v != nil {
			return face{v, make(map[rune]glyph)}
		}
	}
	return newFace(f.outline, px)
}

func loadFonts(paths ...string) (systemFonts, error) {
	// Each Fontconfig query takes a few milliseconds of the launch, so look
	// up the interface and code fonts side by side.
	labels := make(chan [2]uiFont, 1)
	go func() {
		sans, strong := interfaceFonts()
		labels <- [2]uiFont{sans, strong}
	}()
	mono, path := codeFont(paths)
	found := <-labels
	if mono == nil {
		return systemFonts{path: path}, errors.New("install a monospace font such as DejaVu Sans Mono or set QUACK_FONT to a monospace TTF file")
	}
	for i := range found {
		if found[i].outline == nil {
			found[i].outline = mono
		}
	}
	return systemFonts{mono, found[0], found[1], path}, nil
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

// Follow the desktop's interface font before falling back to a generic face.
// A zero result leaves the code font to stand in.
func interfaceFonts() (sans, strong uiFont) {
	if nativeFontDirs() != nil {
		sans.outline = readFont(matchFont("sans-serif"))
		strong.outline = readFont(matchFont("sans-serif:weight=semibold"))
	} else if found, family := desktopFont(); found.ok() {
		sans = found
		strong, _ = fontInstance(family + ":weight=semibold")
	} else if sans.outline = readFont(dejavuSansPath); sans.ok() {
		strong.outline = readFont(dejavuBoldPath)
	} else {
		sans, _ = fontInstance("sans-serif")
		strong, _ = fontInstance("sans-serif:weight=semibold")
	}
	if !strong.ok() {
		strong = sans
	}
	return sans, strong
}

// The setting is a Pango description such as 'Noto Sans Medium 11'. Drop the
// size, then any trailing style, until Fontconfig finds the family itself.
// The second result names that family in a Fontconfig pattern.
func desktopFont() (uiFont, string) {
	out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "font-name").Output()
	if err != nil {
		return uiFont{}, ""
	}
	name := strings.Trim(strings.TrimSpace(string(out)), `'"`)
	name = strings.TrimRight(name, "0123456789. ,")
	for name != "" {
		pattern := strings.NewReplacer(`\`, `\\`, "-", `\-`, ":", `\:`, ",", `\,`).Replace(name)
		if f, family := fontInstance(pattern); f.ok() && strings.EqualFold(family, name) {
			return f, pattern
		}
		name = strings.TrimRight(name[:max(0, strings.LastIndexByte(name, ' '))], " ,")
	}
	return uiFont{}, ""
}

// Named instances of a variable font share a file and differ by index.
func fontInstance(pattern string) (uiFont, string) {
	out, err := exec.Command("fc-match", "-f", "%{family[0]}\t%{index}\t%{file}", pattern).Output()
	fields := strings.SplitN(string(out), "\t", 3)
	if err != nil || len(fields) != 3 {
		return uiFont{}, ""
	}
	index, _ := strconv.Atoi(fields[1])
	return uiFont{native: openLabelFont(fields[2], index)}, fields[0]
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
