package main

import (
	"errors"
	"image"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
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
	mono, sans, strong *opentype.Font // strong is nil when no bold file exists
	path, sansPath     string         // sansPath is empty for the default
	uiFile, boldFile   string         // resolved even for the default
}

func loadFonts(selected string, paths ...string) (systemFonts, error) {
	mono, path := codeFont(paths)
	if mono == nil {
		return systemFonts{path: path}, errors.New("install a monospace font such as DejaVu Sans Mono or set QUACK_FONT to a monospace TTF file")
	}
	f := systemFonts{mono: mono, path: path}
	if sans := readFont(selected); sans != nil {
		f.sans, f.sansPath, f.uiFile = sans, selected, selected
		f.boldFile = boldPath(sans, selected)
		f.strong = readFont(f.boldFile)
	} else {
		f.defaultInterface()
	}
	return f, nil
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
func (f *systemFonts) defaultInterface() {
	f.sansPath = ""
	f.uiFile, f.boldFile = dejavuSansPath, dejavuBoldPath
	if f.sans = readFont(f.uiFile); f.sans == nil {
		f.uiFile = matchFont("sans-serif")
		if f.sans = readFont(f.uiFile); f.sans != nil {
			f.boldFile = matchFont("sans-serif:weight=semibold")
		} else {
			f.sans, f.uiFile, f.boldFile = f.mono, f.path, ""
		}
	}
	f.strong = readFont(f.boldFile)
}

// Find the bold file that belongs to a chosen interface font.
func boldPath(f *opentype.Font, path string) string {
	if nativeFontDirs() == nil {
		family, err := f.Name(nil, sfnt.NameIDFamily)
		if err != nil {
			return ""
		}
		pattern := strings.NewReplacer(`\`, `\\`, "-", `\-`, ":", `\:`, ",", `\,`).Replace(family)
		out, err := exec.Command("fc-match", "-f", "%{family[0]}\t%{index}\t%{weight}\t%{file}", pattern+":weight=bold:slant=0").Output()
		match := strings.SplitN(string(out), "\t", 4)
		// Skip a lone regular file and the instances of a variable font,
		// which have their own index that the Go rasterizer can't select.
		if err != nil || len(match) != 4 || match[1] != "0" || match[2] != "200" && match[2] != "180" {
			return ""
		}
		if bold := readFont(match[3]); bold != nil {
			if name, _ := bold.Name(nil, sfnt.NameIDFamily); strings.EqualFold(name, family) {
				return match[3]
			}
		}
		return ""
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for _, name := range []string{strings.TrimSuffix(stem, "-Regular") + "-Bold", stem + " Bold", stem + "bd", stem + "b"} {
		if regularSize(name+ext) > 0 {
			return name + ext
		}
	}
	return ""
}

func (f *systemFonts) strongFace(px int) face {
	return f.strongFacePixels(float64(px))
}

func (f *systemFonts) strongFacePixels(px float64) face {
	if f.strong != nil {
		return newFace(f.strong, px)
	}
	v := newFace(f.sans, px)
	v.Face = boldFace{v.Face, max(16, int(px*64/18))}
	return v
}

// boldFace thickens a font that has no bold file, such as a variable font.
type boldFace struct {
	font.Face
	extra int // in 64ths of a pixel
}

func (f boldFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	at, mask, from, advance, ok := f.Face.Glyph(dot, r)
	if !ok || at.Empty() {
		return at, mask, from, advance + fixed.Int26_6(f.extra), ok
	}
	whole, part := f.extra/64, f.extra%64
	at.Max.X += whole + 1
	out := image.NewAlpha(image.Rect(0, 0, at.Dx(), at.Dy()))
	src := image.NewAlpha(out.Rect)
	draw.Draw(src, image.Rect(0, 0, at.Dx()-whole-1, at.Dy()), mask, from, draw.Src)
	for y := 0; y < at.Dy(); y++ {
		row, to := src.Pix[y*src.Stride:][:at.Dx()], out.Pix[y*out.Stride:]
		for x := range row {
			ink := 0
			for i := 0; i <= min(whole+1, x); i++ {
				v := int(row[x-i])
				if i > whole {
					v = v * part / 64
				}
				ink = max(ink, v)
			}
			to[x] = uint8(ink)
		}
	}
	return at, out, image.Point{}, advance + fixed.Int26_6(f.extra), true
}

func (f boldFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	advance, ok := f.Face.GlyphAdvance(r)
	return advance + fixed.Int26_6(f.extra), ok
}

func editorFonts(selected, ui string) (systemFonts, error) {
	return loadFonts(ui, selected, os.Getenv("QUACK_FONT"), os.Getenv("QE_FONT"), os.Getenv("QC_FONT"), jetBrainsPath(), firaCodePath, dejavuMonoPath)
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
