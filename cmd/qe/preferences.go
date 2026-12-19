package main

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type preferences struct {
	Theme, FontFile                               string
	FontSize, LineHeight                          int
	LineNumbers, HighlightLine, SmoothScroll      bool
	FontLigatures, IndentGuides, SmoothCaretBlink bool
	Minimap                                       bool
	MinimapWidth                                  int
	ScrollFactor                                  float64
	OverscrollBounce, ScrollPastEnd               bool
}

func defaults() preferences {
	return preferences{
		Theme: themes[0].name, FontSize: 16, LineHeight: 150, LineNumbers: true, HighlightLine: true,
		FontLigatures: true, IndentGuides: true, SmoothCaretBlink: true, Minimap: true, MinimapWidth: 104,
		SmoothScroll: true, ScrollFactor: 0.30, OverscrollBounce: true, ScrollPastEnd: true,
	}
}

func scrollFactor(f float64) float64 { return math.Round(max(0, min(1, f))*100) / 100 }

func settingsPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "qe", "settings.json"), nil
	}
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "qe", "settings.json"), err
}

func loadPreferences() (preferences, error) {
	p := defaults()
	path, err := settingsPath()
	if err != nil {
		return p, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// Read previous preferences until the first save under the new name.
		data, err = os.ReadFile(filepath.Join(filepath.Dir(path), "..", "qc", "settings.json"))
	}
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(data, &p); err != nil {
		return defaults(), err
	}
	if p.FontFile == builtInMono {
		p.FontFile = matchFont("Go Mono")
	}
	p.Theme = themeFor(p.Theme).name
	p.FontSize = clamp(p.FontSize, 10, 36)
	p.LineHeight = clamp(p.LineHeight, 120, 200)
	p.MinimapWidth = clamp(p.MinimapWidth, minMapWidth, maxMapWidth)
	p.ScrollFactor = scrollFactor(p.ScrollFactor)
	return p, nil
}

func (p preferences) save() error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return atomicWrite(path, 0600, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	}, nil)
}

// The project keeps its zoom until the shared default changes. Older
// sessions used a fixed default of 16.
func (s *session) setFontBase(size int) {
	if s.FontBase == 0 {
		s.FontBase = 16
	}
	if s.FontBase != size || s.Font == 0 {
		s.Font = size
	}
	s.FontBase = size
}

func (a *app) applyPreferences(p preferences, reset bool) {
	old := a.prefs
	if p.FontFile != old.FontFile {
		fonts, err := editorFonts(p.FontFile)
		if err != nil || p.FontFile != "" && fonts.path != p.FontFile {
			a.settings.problem = "Could not load that font · keeping the current font"
			a.paint = true
			return
		}
		a.systemFonts = fonts
	}
	a.prefs = p
	a.palette = themeFor(p.Theme)
	a.setFontBase(p.FontSize)
	if reset {
		a.Font = p.FontSize
	}
	if reset || p.FontFile != old.FontFile || p.FontSize != old.FontSize || p.LineHeight != old.LineHeight {
		a.fonts()
	}
	a.settings.problem = ""
	if err := p.save(); err != nil {
		a.settings.problem = "Could not save settings · " + err.Error()
	}
	a.paint = true
}

type fontChoice struct{ name, path string }

// Only enumerate families when opening Settings.
func installedFonts(selected string) []fontChoice {
	list := []fontChoice{{"Default", ""}}
	seen := map[string]bool{}
	add := func(name, path string) {
		if name != "" && path != "" && !seen[name] {
			list = append(list, fontChoice{name, path})
			seen[name] = true
		}
	}
	if dirs := nativeFontDirs(); dirs != nil {
		for _, dir := range dirs {
			files, _ := os.ReadDir(dir)
			for _, file := range files {
				ext := strings.ToLower(filepath.Ext(file.Name()))
				if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
					continue
				}
				path := filepath.Join(dir, file.Name())
				if nativeMonospace(path) {
					add(strings.TrimSuffix(file.Name(), filepath.Ext(file.Name())), path)
				}
			}
		}
	} else if cmd := exec.Command("fc-list", ":spacing=100:slant=0:weight=80:charset=41", "--format", "%{family[0]}\t%{file}\n"); cmd.Err == nil {
		out, _ := cmd.Output()
		for _, line := range strings.Split(string(out), "\n") {
			name, path, ok := strings.Cut(line, "\t")
			ext := strings.ToLower(filepath.Ext(path))
			if ok && (ext == ".ttf" || ext == ".otf") {
				add(name, path)
			}
		}
	}
	if len(list) == 1 {
		for _, f := range []fontChoice{{"JetBrains Mono", jetBrainsPath()}, {"Fira Code", firaCodePath}, {"DejaVu Sans Mono", dejavuMonoPath}} {
			if _, err := os.Stat(f.path); err == nil {
				add(f.name, f.path)
			}
		}
	}
	if selected != "" && selected != builtInMono {
		found := false
		for _, f := range list {
			if f.path == selected {
				found = true
				break
			}
		}
		if !found {
			add(filepath.Base(selected), selected)
		}
	}
	sort.Slice(list[1:], func(i, j int) bool { return list[i+1].name < list[j+1].name })
	return list
}
