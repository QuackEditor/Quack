package main

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/toolpath"
)

type wrapMode string

const (
	wrapOff  wrapMode = "Off"
	wrapOn   wrapMode = "On"
	wrapAuto wrapMode = "Auto"
)

var wrapModes = [...]wrapMode{wrapOff, wrapOn, wrapAuto}

// Migrate the old boolean default (false) to Auto. An explicit "Off"
// from the three-way setting stays off.
func (m *wrapMode) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true":
		*m = wrapOn
	case "false":
		*m = wrapAuto
	default:
		return json.Unmarshal(data, (*string)(m))
	}
	return nil
}

type preferences struct {
	TimelineVersions, TimelineSize, TimelineBudget int
	TimelineSSH                                    bool
	TimelineExclude                                string

	ToolPaths                                     *toolpath.Settings `json:",omitempty"`
	WordWrap                                      wrapMode
	AutoFetch                                     bool
	GitAvatars                                    string
	FetchMinutes                                  int
	FileBlame, LineBlame                          bool       `json:",omitempty"`
	Pack                                          savedTheme `json:",omitzero"`
	LogoColor                                     string     `json:",omitempty"`
	AutoStatusColor                               bool       `json:",omitempty"`
	StartupAnimation                              bool
	Theme, FontFile, KeyboardMode                 string
	Shortcuts                                     string  `json:",omitempty"` // a preset
	FontSize                                      float64 // in steps of half a pixel
	LineHeight                                    int
	InterfaceFont                                 string `json:",omitempty"`
	InterfaceSize                                 float64
	TabSlantAngle, TabCurveRadius                 float64 // degrees from vertical, percent of half the tab height
	Scale                                         int     `json:",omitempty"` // percent, 0 follows the desktop
	LineNumbers, HighlightLine, InlineHints       bool
	StickyScroll, Breadcrumbs                     bool
	FontLigatures, IndentGuides, SmoothCaretBlink bool
	Minimap                                       bool
	GitGutter                                     bool   `json:",omitempty"`
	GraphPanel                                    bool   `json:",omitempty"`
	DiffLayout                                    string `json:",omitempty"` // empty follows the window
	MinimapWidth                                  int
	ScrollSpeed, SmoothFactor, AdaptivePower      float64
	OverscrollBounce, ScrollPastEnd               bool
	EnableLSP                                     bool `json:",omitempty"`
	WholeProjectDiagnostics                       bool `json:",omitempty"`
	KeepFind                                      bool `json:",omitempty"` // when it loses the focus
	SemanticHighlighting                          bool
}

func defaults() preferences {
	return preferences{
		TimelineVersions: 100, TimelineSize: 1, TimelineExclude: ".env,.env.*,*.pem,*.key,*.p12,*.pfx,id_rsa,id_ed25519",
		WordWrap: wrapAuto, FetchMinutes: 5, GitAvatars: avatarLocal, SemanticHighlighting: true,
		KeyboardMode: regularMode, Theme: themes[0].name, FontSize: 16, InterfaceSize: 16, LineHeight: 150, LineNumbers: true, HighlightLine: true, StickyScroll: true, Breadcrumbs: true,
		InlineHints: true, FontLigatures: true, IndentGuides: true, SmoothCaretBlink: true, Minimap: true, MinimapWidth: 104,
		StartupAnimation: true,
		TabSlantAngle:    originalTabShape, TabCurveRadius: originalTabShape,
		ScrollSpeed: 1, SmoothFactor: 0.30, AdaptivePower: 1, OverscrollBounce: true, ScrollPastEnd: true,
	}
}

const (
	minFontSize  = 10
	maxFontSize  = 36
	fontSizeStep = 0.5
)

// Snap to a size that the settings offer.
func fontSize(v float64) float64 {
	return min(maxFontSize, max(minFontSize, math.Round(v/fontSizeStep)*fontSizeStep))
}

const maxScrollSpeed = 10

// An unset slider follows the original fixed pixel geometry at every font size.
// Zero is an explicit choice of vertical sides or sharp corners.
const originalTabShape = -1

func (p preferences) instantScroll() bool { return p.ScrollSpeed == 0 || p.SmoothFactor == 1 }

type sliderControl struct {
	slider          setting
	value           *float64
	low, high, step float64
}

func (p *preferences) sliderControl(id setting) sliderControl {
	switch id {
	case speedSlider, speedDown, speedUp:
		return sliderControl{speedSlider, &p.ScrollSpeed, 0, maxScrollSpeed, 0.01}
	case smoothSlider, smoothDown, smoothUp:
		return sliderControl{smoothSlider, &p.SmoothFactor, 0.01, 1, 0.01}
	case powerSlider, powerDown, powerUp:
		return sliderControl{powerSlider, &p.AdaptivePower, 0, 2, 0.01}
	case slantSlider, slantDown, slantUp:
		return sliderControl{slantSlider, &p.TabSlantAngle, 0, 45, 1}
	case curveSlider, curveDown, curveUp:
		return sliderControl{curveSlider, &p.TabCurveRadius, 0, 100, 1}
	}
	panic("unknown slider control")
}

func (c sliderControl) clamp(v float64) float64 {
	steps := 1 / c.step
	return math.Round(max(c.low, min(c.high, v))*steps) / steps
}

func settingsPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "quack", "settings.json"), nil
	}
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "quack", "settings.json"), err
}

func readSettingsFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data, err = os.ReadFile(filepath.Join(filepath.Dir(path), "..", "qe", filepath.Base(path)))
	}
	return data, err
}

func loadPreferences() (preferences, error) {
	p := defaults()
	path, err := settingsPath()
	if err != nil {
		return p, err
	}
	data, err := readSettingsFile(path)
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
	// Older releases used ScrollFactor for smoothing and a separate toggle.
	// Keep those choices when no replacement values are present.
	cfg := struct {
		*preferences
		SmoothScroll *bool
		ScrollSpeed  *float64
		ScrollFactor *float64
		SmoothFactor *float64
		// Older releases sized the interface with FontSize.
		InterfaceSize *float64
	}{preferences: &p}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return defaults(), err
	}
	if cfg.ScrollSpeed != nil {
		p.ScrollSpeed = *cfg.ScrollSpeed
	} else if cfg.SmoothScroll != nil && !*cfg.SmoothScroll {
		p.ScrollSpeed = 0
	}
	if cfg.SmoothFactor != nil {
		p.SmoothFactor = *cfg.SmoothFactor
	} else if cfg.ScrollFactor != nil {
		p.SmoothFactor = *cfg.ScrollFactor
	}
	for _, id := range []setting{speedSlider, smoothSlider, powerSlider, slantSlider, curveSlider} {
		c := p.sliderControl(id)
		if (id == slantSlider || id == curveSlider) && *c.value == originalTabShape {
			continue
		}
		*c.value = c.clamp(*c.value)
	}
	if p.FontFile == builtInMono {
		p.FontFile = matchFont("Go Mono")
	}
	if p.KeyboardMode != vimMode && p.KeyboardMode != emacsMode {
		p.KeyboardMode = regularMode
	}
	if !slices.Contains(wrapModes[:], p.WordWrap) {
		p.WordWrap = wrapAuto
	}
	if p.GitAvatars != avatarRemote && p.GitAvatars != avatarOff {
		p.GitAvatars = avatarLocal
	}
	if !slices.Contains(shortcutPresets[:], p.Shortcuts) {
		p.Shortcuts = ""
	}
	if logoColorIndex(p.LogoColor) == 0 {
		p.LogoColor = ""
	}
	if p.Pack.ID == "" || p.Pack.ID != p.Theme || p.Pack.Name == "" || !strings.Contains(p.Theme, "/") {
		p.Pack = savedTheme{}
		p.Theme = themeFor(p.Theme).name
	}
	p.FontSize = fontSize(p.FontSize)
	p.InterfaceSize = p.FontSize
	if cfg.InterfaceSize != nil {
		p.InterfaceSize = fontSize(*cfg.InterfaceSize)
	}
	if p.Scale != 0 {
		p.Scale = clamp(p.Scale, minScale, maxScale)
	}
	p.LineHeight = clamp(p.LineHeight, 120, 200)
	p.MinimapWidth = clamp(p.MinimapWidth, minMapWidth, maxMapWidth)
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

// Every window is its own process and reads the settings only when it opens.
// Write just what changed here since old, so what other windows saved in the
// meantime stays.
func (a *app) savePreferences(old preferences) error {
	if a.unsaved != nil {
		old = *a.unsaved
	}
	lock, err := settingsLock()
	if err != nil {
		a.unsaved = &old
		return err
	}
	defer lock.Close()
	p := a.prefs
	path, err := settingsPath()
	if err == nil {
		_, err = os.Stat(path)
	}
	// Without a file there is nothing to keep.
	if err == nil {
		if saved, err := loadPreferences(); err != nil {
			var syntax *json.SyntaxError
			var shape *json.UnmarshalTypeError
			if !errors.As(err, &syntax) && !errors.As(err, &shape) {
				a.unsaved = &old
				return err
			}
			// Keep a hand edit with a typo, so it can be repaired.
			if err = os.Rename(path, path+".bad"); err != nil {
				a.unsaved = &old
				return err
			}
		} else {
			if old.ToolPaths != p.ToolPaths {
				p.ToolPaths = toolpath.MergeEdits(saved.ToolPaths, old.ToolPaths, p.ToolPaths)
			}
			from, to, dst := reflect.ValueOf(old), reflect.ValueOf(p), reflect.ValueOf(&saved).Elem()
			for i := 0; i < dst.NumField(); i++ {
				if !to.Field(i).Equal(from.Field(i)) {
					dst.Field(i).Set(to.Field(i))
				}
			}
			if old.Theme != p.Theme || old.Pack != p.Pack {
				saved.Theme, saved.Pack = p.Theme, p.Pack
			}
			p = saved
		}
	}
	a.unsaved = nil
	if err = p.save(); err != nil {
		a.unsaved = &old
	}
	return err
}

// The project keeps its zoom until the shared default changes. Older
// sessions used a fixed default of 16.
func (s *session) setFontBase(size float64) {
	if s.FontBase == 0 {
		s.FontBase = 16
	}
	if s.FontBase != size || s.Font == 0 {
		s.Font = size
	}
	s.FontBase = size
}

func (a *app) applyPreferences(p preferences) {
	old := a.prefs
	if p.FontFile != old.FontFile || p.InterfaceFont != old.InterfaceFont {
		fonts, err := editorFonts(p.FontFile, p.InterfaceFont)
		if err != nil || p.FontFile != "" && fonts.path != p.FontFile || fonts.sansPath != p.InterfaceFont {
			a.settings.problem = "Could not load that font · keeping the current font"
			a.paint = true
			return
		}
		a.systemFonts = fonts
	}
	if p.ScrollSpeed != old.ScrollSpeed || p.SmoothFactor != old.SmoothFactor || p.AdaptivePower != old.AdaptivePower {
		a.stopScroll()
	}
	if old.KeyboardMode != p.KeyboardMode {
		a.keys = keyboard{}
		a.hexHigh = 0
		a.suppressText = false
	}
	if old.EnableLSP && !p.EnableLSP {
		a.stopLSP()
		if a.session != nil {
			a.session.problems = projectProblems{}
		}
	} else if old.WholeProjectDiagnostics != p.WholeProjectDiagnostics {
		// Discard in-flight reports and resync even if the helper was idle.
		a.stopLSP()
		if !p.WholeProjectDiagnostics && a.session != nil {
			a.syncProblemTabs()
			a.keepOpenProblems()
		}
	} else if c := a.lsp; c != nil && old.SemanticHighlighting != p.SemanticHighlighting {
		a.clearSemantic()
		if p.SemanticHighlighting && c.diagnostics.doc != nil {
			// An idle helper may have exited while colors were off.
			if c.ctx.Err() != nil {
				a.stopLSP()
			} else {
				c.diagnostics.due = time.Now()
			}
		}
	}
	if old.GitAvatars != p.GitAvatars {
		a.avatars.stop()
		clear(a.avatarTiles)
	}
	if old.TabSlantAngle != p.TabSlantAngle || old.TabCurveRadius != p.TabCurveRadius {
		a.tabRow.view = box{}
		a.tabRow.titles = nil
		a.tabRow.transition = nil
	}
	a.prefs = p
	if !p.GraphPanel {
		a.closeGraph()
	}
	if old.WordWrap != p.WordWrap && a.session != nil {
		a.changedWrap()
	}
	if old.Scale != p.Scale && a.win != nil {
		before := a.win.layoutScale
		a.win.setScale(p.Scale)
		// The pointer didn't move on screen.
		a.mx, a.my = a.win.layoutScale.logical(before.px(a.mx)), a.win.layoutScale.logical(before.px(a.my))
	}
	if old.Theme != p.Theme || old.Pack != p.Pack || a.palette == nil {
		a.palette = p.selectedPalette()
	}
	a.setFontBase(p.FontSize)
	if p.FontFile != old.FontFile || p.FontSize != old.FontSize || p.LineHeight != old.LineHeight ||
		p.InterfaceFont != old.InterfaceFont || p.InterfaceSize != old.InterfaceSize {
		a.fonts()
	}
	var problem string
	if err := a.savePreferences(old); err != nil {
		problem = "Could not save settings · " + err.Error()
	}
	if a.settings != nil {
		a.settings.problem = problem
		a.settings.refreshParent = a.settingsWindow()
	} else if problem != "" {
		a.message(problem)
	}
	a.paint = true
}

type fontChoice struct{ name, path string }

func sortFontChoices(list []fontChoice) {
	sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })
}

// Only enumerate families when opening a font menu. The interface can use
// any upright font, the code only monospace ones.
func installedFonts(selected string, code bool) []fontChoice {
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
				if !code {
					add(nativeInterfaceFont(path), path)
				} else if nativeMonospace(path) {
					add(strings.TrimSuffix(file.Name(), filepath.Ext(file.Name())), path)
				}
			}
		}
	} else {
		// Without an index, a variable font opens at its default weight.
		pattern := ":slant=0:weight=80:charset=41:index=0"
		if code {
			pattern = ":spacing=100:slant=0:weight=80:charset=41"
		}
		out, _ := exec.Command("fc-list", pattern, "--format", "%{family[0]}\t%{file}\n").Output()
		for _, line := range strings.Split(string(out), "\n") {
			name, path, ok := strings.Cut(line, "\t")
			ext := strings.ToLower(filepath.Ext(path))
			if ok && (ext == ".ttf" || ext == ".otf") {
				add(name, path)
			}
		}
	}
	if len(list) == 1 && code {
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
	sortFontChoices(list[1:])
	return list
}
