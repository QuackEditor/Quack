package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Press strokes written like in shortcuts.json.
func pressKeys(a *app, keys string) {
	for _, stroke := range strings.Fields(keys) {
		e := event{kind: evKey}
		for {
			name, rest, ok := strings.Cut(stroke, "+")
			if !ok || rest == "" {
				break
			}
			e.ctrl, e.alt, e.shift = e.ctrl || name == "Ctrl", e.alt || name == "Alt", e.shift || name == "Shift"
			stroke = rest
		}
		e.key = stroke
		if stroke == "Enter" {
			e.key = "Return"
		}
		a.key(e)
	}
}

func commandNamed(t *testing.T, name string) int {
	t.Helper()
	i := slices.IndexFunc(shortcutCommands, func(c command) bool { return c.name == name })
	if i < 0 {
		t.Fatal("no command named", name)
	}
	return i
}

func shortcutApp(t *testing.T, mode, text string) *app {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := keyApp(t, mode, text)
	a.Font = a.prefs.FontSize
	a.focus = "code"
	return a
}

func TestShortcutTables(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range shortcutCommands {
		if c.name == "" || seen[c.name] {
			t.Error("missing or repeated name", c)
		}
		seen[c.name] = true
	}
	// Quack's own shortcuts are all in effect without a preset.
	m := newKeymap("", nil)
	for i, c := range shortcutCommands {
		if got, want := m.bound[i], nativeShortcuts(c); !slices.Equal(got, want) {
			t.Error("shared key", c.name, got, want)
		}
	}
	for name := range shortcutAliases {
		commandNamed(t, name)
	}
	if len(presetShortcuts) != len(shortcutPresets)-1 {
		t.Error("preset without a table")
	}
	for preset, table := range presetShortcuts {
		if !slices.Contains(shortcutPresets[:], preset) {
			t.Error("unlisted preset", preset)
		}
		m := newKeymap(preset, nil)
		for name, keys := range table {
			i := commandNamed(t, name)
			if !slices.Equal(m.bound[i], keys) {
				t.Errorf("%s: %s has %v, want %v", preset, name, m.bound[i], keys)
			}
			for _, s := range keys {
				if got, ok := parseShortcut(s); !ok || got != s {
					t.Errorf("%s: %s has the invalid shortcut %q (%q)", preset, name, s, got)
				}
			}
		}
	}
	// The palette must always find its way to a name in the list.
	for _, c := range commands {
		c.name = ""
		if _, ok := commandIndex[c]; !ok {
			t.Error("not in the list", c)
		}
	}
}

func TestParseShortcut(t *testing.T) {
	for in, want := range map[string]string{
		"ctrl+shift+p": "Ctrl+Shift+P", "Shift+Ctrl+P": "Ctrl+Shift+P", "cmd+k  cmd+c": "Ctrl+K Ctrl+C", "f12": "F12",
		"Ctrl++": "Ctrl++", "alt+pagedown": "Alt+PageDown", "Ctrl+Return": "Ctrl+Enter", "Ctrl+K s": "Ctrl+K S", "": "",
		"Shift+Insert": "Shift+Insert",
	} {
		if got, ok := parseShortcut(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"a", "Shift+A", "Enter", "Escape", "Ctrl+K Ctrl+K Ctrl+K", "Left", "Tab"} {
		if got, ok := parseShortcut(in); ok {
			t.Errorf("accepted %q as %q", in, got)
		}
	}
}

func TestCustomShortcutInEveryMode(t *testing.T) {
	for _, mode := range keyboardModes {
		a := shortcutApp(t, mode, "one\ntwo\nthree\n")
		// Each of these keys has a meaning in Vim or Emacs.
		for name, keys := range map[string]string{"Delete Line": "Ctrl+D", "Convert to Uppercase": "Ctrl+R Ctrl+U", "Save File": "Alt+F"} {
			must(t, a.setShortcut(commandNamed(t, name), keys))
		}
		pressKeys(a, "Ctrl+D")
		checkText(t, a, "two\nthree\n")
		a.doc().set(cursor{0, 3})
		pressKeys(a, "Ctrl+R Ctrl+U")
		checkText(t, a, "TWO\nthree\n")
		if !a.current().dirty() {
			t.Fatal("expected edits")
		}
		pressKeys(a, "Alt+F")
		if a.saving == nil || !a.finishSave(true) {
			t.Fatal(mode, "save shortcut did not finish")
		}
		a.typed("f") // SDL can send the letter as well
		if a.dialog != "" {
			t.Fatal(mode, "opened", a.dialog)
		}
		checkText(t, a, "TWO\nthree\n")
		for i := range shortcutCommands {
			if shortcutCommands[i].name == "Delete Line" && !slices.Equal(a.shortcutsFor(i), []string{"Ctrl+D"}) {
				t.Fatal(mode, a.shortcutsFor(i))
			}
		}
		// Without another command on it, the old key does nothing.
		pressKeys(a, "Ctrl+Shift+K")
		pressKeys(a, "Shift+Delete")
		checkText(t, a, "TWO\nthree\n")
	}
}

func TestModesKeepTheirKeysOverPresets(t *testing.T) {
	a := shortcutApp(t, emacsMode, "one\ntwo\n")
	a.prefs.Shortcuts = "VS Code"
	pressKeys(a, "Ctrl+K") // kill the line, not the first half of a shortcut
	checkText(t, a, "\ntwo\n")
	if a.keys.stroke != "" {
		t.Fatal("waiting for a second stroke")
	}
	if got := a.shortcutsFor(commandNamed(t, "Trim Trailing Whitespace")); len(got) != 0 {
		t.Fatal("shows a shortcut that Emacs takes", got)
	}
	// Your own Ctrl+X shortcuts live beside those of Emacs.
	must(t, a.setShortcut(commandNamed(t, "Delete Line"), "Ctrl+X Ctrl+L"))
	a.doc().set(point(0))
	pressKeys(a, "Ctrl+X Ctrl+L")
	checkText(t, a, "two\n")
	pressKeys(a, "Ctrl+X H")
	if c := a.doc().main(); c.lo() != 0 || c.hi() != 4 {
		t.Fatal("Ctrl+X H", c)
	}

	a = shortcutApp(t, vimMode, "one two\nthree\n")
	a.prefs.Shortcuts = "JetBrains"
	pressKeys(a, "Ctrl+Y") // free in Vim
	checkText(t, a, "three\n")
	pressKeys(a, "Ctrl+D") // scrolls in Vim, duplicates in JetBrains
	checkText(t, a, "three\n")
	if got := a.commandShortcut(commands[slices.IndexFunc(commands, func(c command) bool { return c.name == "Save File" })]); got != ":w" {
		t.Fatal("Vim label", got)
	}
}

func TestPresetShortcuts(t *testing.T) {
	a := shortcutApp(t, regularMode, "one\ntwo\n")
	a.prefs.Shortcuts = "VS Code"
	pressKeys(a, "Ctrl+Enter")
	checkText(t, a, "one\n\ntwo\n")
	pressKeys(a, "Ctrl+Z")
	checkText(t, a, "one\ntwo\n")
	pressKeys(a, "Ctrl+K Ctrl+C")
	checkText(t, a, "// one\ntwo\n")
	pressKeys(a, "Ctrl+K S")
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal("Save All did not finish")
	}
	a.typed("s")
	checkText(t, a, "// one\ntwo\n")
	pressKeys(a, "Ctrl+K Ctrl+Y")
	if !strings.Contains(a.notice, "is not a shortcut") {
		t.Fatal(a.notice)
	}
	pressKeys(a, "Ctrl+K Escape")
	if a.keys.stroke != "" || a.keymap().keys["Ctrl+PageDown"] != commandNamed(t, "Next Tab") {
		t.Fatal("cancelled stroke")
	}
	pressKeys(a, "F1")
	if a.picker == nil {
		t.Fatal("F1 should open the palette")
	}
	pressKeys(a, "Escape")

	// Fields keep their own keys, even when a preset uses them elsewhere.
	pressKeys(a, "Ctrl+F")
	a.typed("two")
	if a.dialog != "find" {
		t.Fatal("find")
	}
	pressKeys(a, "Ctrl+Enter")
	checkText(t, a, "// one\ntwo\n")
	pressKeys(a, "Escape")

	a.prefs.Shortcuts = "JetBrains"
	a.focus = "code"
	a.doc().set(point(0))
	pressKeys(a, "Ctrl+Y")
	checkText(t, a, "two\n")
	a.focus = "search"
	a.search.set("abc")
	a.search.insert("d")
	pressKeys(a, "Ctrl+Z Ctrl+Y") // undo and redo in the field
	if a.search.text != "d" {
		t.Fatal("search field", a.search.text)
	}
	checkText(t, a, "two\n")
}

func TestShortcutFile(t *testing.T) {
	a := shortcutApp(t, regularMode, "one\n")
	path, err := configFile(shortcutsFile)
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte(`{"Save File": "ctrl+alt+s", "Quick Open": "", "Copy": "c", "From the Future": "Ctrl+9"}`), 0600))
	must(t, a.loadShortcuts())
	check := func(name string, want ...string) {
		t.Helper()
		if got := a.shortcutsFor(commandNamed(t, name)); !slices.Equal(got, want) {
			t.Fatal(name, got, want)
		}
	}
	check("Save File", "Ctrl+Alt+S")
	check("Quick Open")
	check("Copy", "Ctrl+C") // the entry can't work
	// Another window adds one in the meantime.
	b := shortcutApp(t, regularMode, "one\n")
	t.Setenv("XDG_CONFIG_HOME", filepath.Dir(filepath.Dir(path)))
	must(t, b.setShortcut(commandNamed(t, "New File"), "Ctrl+Alt+N"))
	must(t, a.setShortcut(commandNamed(t, "Close Tab"), "Ctrl+Alt+S"))
	check("Close Tab", "Ctrl+Alt+S")
	check("Save File")
	check("New File", "Ctrl+Alt+N")
	must(t, a.resetShortcut(commandNamed(t, "Save File")))
	check("Save File", "Ctrl+S")
	data, err := os.ReadFile(path)
	must(t, err)
	if !strings.Contains(string(data), "From the Future") {
		t.Fatal("dropped an unknown command", string(data))
	}

	must(t, os.WriteFile(path, []byte(`{"Save File": `), 0600))
	if a.loadShortcuts() == nil {
		t.Fatal("expected a read error")
	}
	must(t, a.setShortcut(commandNamed(t, "Save File"), "F6"))
	if _, err = os.Stat(path + ".bad"); err != nil {
		t.Fatal(err)
	}
}

func TestShortcutHintsAndPalette(t *testing.T) {
	a := shortcutApp(t, regularMode, "one\n")
	must(t, a.setShortcut(commandNamed(t, "Save File"), "Ctrl+Alt+S"))
	must(t, a.setShortcut(commandNamed(t, "Refresh Files"), ""))
	if got := a.shortcutLabel("Ctrl+S"); got != "Ctrl+Alt+S" {
		t.Fatal(got)
	}
	if got := a.reloadHint(); strings.Contains(got, "Ctrl+R") {
		t.Fatal(got)
	}
	a.openCommands()
	a.picker.field.set("ctrl+alt+s")
	a.filterCommands()
	if len(a.picker.matches) == 0 || a.picker.matches[0].name != "Save File" {
		t.Fatal(a.picker.matches)
	}
}

func TestShortcutSettings(t *testing.T) {
	for _, w := range []int{540, 1100} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		a := settingsApp(w)
		s := a.settings
		a.Font = a.prefs.FontSize
		a.showSettings(shortcutSettings)
		a.settingsView()
		if s.focus != shortcutFilter || len(a.matchingShortcuts()) != len(shortcutCommands) {
			t.Fatal("filter", s.focus)
		}
		a.key(event{key: "J"})
		a.typed("join lines")
		a.settingsView()
		join := commandNamed(t, "Join Lines")
		if got := a.matchingShortcuts(); !slices.Equal(got, []int{join}) {
			t.Fatal("matches", got)
		}
		find := func(id setting) box {
			t.Helper()
			for _, c := range s.controls {
				if c.id == id {
					return c.box
				}
			}
			t.Fatal("missing control", id)
			return box{}
		}
		pressKeys(a, "Escape Escape")
		if a.settings == nil || a.form() != nil || s.keys.filter.text != "join lines" {
			t.Fatal("Escape should only leave the filter")
		}
		edit := shortcutSetting(join, editShortcut)
		b := find(edit)
		a.clickAt(b.x+b.w/2, b.y+b.h/2)
		if s.keys.recording != edit {
			t.Fatal("click did not start recording")
		}
		pressKeys(a, "J") // plain letters type text
		if len(s.keys.strokes) != 0 || s.keys.hint == "" {
			t.Fatal("accepted a letter", s.keys.strokes)
		}
		pressKeys(a, "Ctrl+P") // opens nothing while recording
		a.settingsView()
		if got := a.keymap().conflicts(join, "Ctrl+P"); len(got) != 1 || shortcutCommands[got[0]].name != "Quick Open" {
			t.Fatal("conflict", got)
		}
		pressKeys(a, "Enter")
		a.settingsView()
		if got := a.shortcutsFor(join); s.keys.recording != 0 || !slices.Equal(got, []string{"Ctrl+P"}) || len(a.shortcutsFor(commandNamed(t, "Quick Open"))) != 0 {
			t.Fatal("saved", got)
		}
		for _, c := range s.controls {
			if _, part, ok := c.id.shortcut(); ok && part != editShortcut {
				t.Fatal("buttons show without editing")
			}
		}
		a.changeSetting(edit)
		a.settingsView()
		b = find(shortcutSetting(join, removeShortcut))
		a.clickAt(b.x+4, b.y+b.h/2)
		if got := a.shortcutsFor(join); len(got) != 0 {
			t.Fatal("removed", got)
		}
		a.changeSetting(edit)
		a.settingsView()
		b = find(shortcutSetting(join, restoreShortcut))
		a.clickAt(b.x+4, b.y+b.h/2)
		if got := a.shortcutsFor(join); !slices.Equal(got, []string{"Ctrl+J"}) {
			t.Fatal("restored", got)
		}
		a.changeSetting(edit)
		pressKeys(a, "Delete")
		if got := a.shortcutsFor(join); s.keys.recording != 0 || len(got) != 0 {
			t.Fatal("Delete should remove the shortcut", got)
		}
		a.changeSetting(shortcutSetting(join, restoreShortcut))

		// Search by shortcut, from the keyboard only.
		a.settingsView()
		pressKeys(a, "Ctrl+F")
		a.typed("ctrl+shift+k")
		a.settingsView()
		pressKeys(a, "Down Enter Ctrl+K Ctrl+T Enter")
		if got := a.shortcutsFor(commandNamed(t, "Delete Line")); !slices.Equal(got, []string{"Ctrl+K Ctrl+T"}) {
			t.Fatal("two strokes", got)
		}
		a.changeSetting(shortcutSetting(join, editShortcut))
		pressKeys(a, "Ctrl+J Escape")
		if s.keys.recording != 0 || a.settings == nil {
			t.Fatal("Escape should only cancel the recording")
		}
		a.changeSetting(firstPreset + 2)
		p, err := loadPreferences()
		must(t, err)
		if p.Shortcuts != "Sublime Text" || len(a.shortcutsFor(commandNamed(t, "Delete Line"))) != 1 {
			t.Fatal("preset", p.Shortcuts)
		}
	}
}

// The filter stays in reach and rows behind it can't be clicked.
func TestShortcutFilterStaysVisible(t *testing.T) {
	a := settingsApp(1100)
	s := a.settings
	a.showSettings(shortcutSettings)
	a.settingsView()
	last := shortcutSetting(len(shortcutCommands)-1, editShortcut)
	s.scroll = 900
	a.settingsView()
	k := &s.keys
	if k.listTop == 0 || k.filterBox.y < a.barHeight() || k.filterBox.y > a.barHeight()+20 {
		t.Fatal("filter scrolled away", k.filterBox)
	}
	if id := a.settingsHit(k.filterBox.x+5, k.filterBox.y+5); id != shortcutFilter {
		t.Fatal("filter hit", id)
	}
	for y := a.barHeight(); y < k.listTop; y++ {
		if id := a.settingsHit(a.w/2+300, y); id >= firstShortcut {
			t.Fatal("clicked a row behind the filter", y, id)
		}
	}
	a.revealSetting(last)
	a.stopWheel()
	s.scroll = position(a.pageScroll().limit())
	a.settingsView()
	for _, c := range s.controls {
		if c.id == last && c.y+c.h > a.h {
			t.Fatal("last row out of reach", c)
		}
	}
	a.key(event{key: "X"})
	a.typed("x")
	if s.scroll > position(k.filterTop) {
		t.Fatal("typing left the matches out of view", s.scroll)
	}
}

func TestShortcutFilterInVim(t *testing.T) {
	a := settingsApp(1100)
	a.prefs.KeyboardMode = vimMode
	a.showSettings(shortcutSettings)
	a.settingsView()
	typeKeys(a, "save all")
	if a.settings.keys.filter.text != "save all" {
		t.Fatal(a.settings.keys.filter.text)
	}
	a.key(event{key: "Escape"})
	typeKeys(a, "db")
	if got := a.settings.keys.filter.text; got != "save l" {
		t.Fatal("Vim motion in the filter", got)
	}
	a.key(event{key: "Escape"}) // already in normal mode
	if a.settings == nil || a.settings.focus != 0 {
		t.Fatal("Escape should leave the filter and keep Settings open")
	}
}

func TestShortcutsInMergeEditor(t *testing.T) {
	for _, mode := range keyboardModes {
		a := shortcutApp(t, mode, "one\n")
		c := mergeFixture("top\nL1\nL2\nmid\n", "top\nR1\nmid\n", "top\n<<<<<<< HEAD\nL1\nL2\n=======\nR1\n>>>>>>> topic\nmid\n")
		a.syncUI.editor = c
		press := func(keys string) {
			for _, stroke := range strings.Fields(keys) {
				e := event{kind: evKey, key: stroke[len(stroke)-1:], ctrl: strings.Contains(stroke, "Ctrl+"), alt: strings.Contains(stroke, "Alt+")}
				if !a.mergeEvent(e) {
					a.key(e)
				}
			}
		}
		must(t, a.setShortcut(commandNamed(t, "Merge: Use Incoming Version"), "Ctrl+K Ctrl+I"))
		press("Alt+2") // no longer a shortcut
		if !strings.Contains(c.field.text, "<<<<<<<") {
			t.Fatal(mode, "the old key still works")
		}
		press("Ctrl+K Ctrl+I")
		if c.field.text != "top\nR1\nmid\n" {
			t.Fatalf("%s: %q", mode, c.field.text)
		}
		a.syncUI.editor = nil
		checkText(t, a, "one\n")
	}
}

func TestReturnToShortcutFilter(t *testing.T) {
	for _, mode := range keyboardModes {
		a := settingsApp(1100)
		a.prefs.KeyboardMode = mode
		a.showSettings(shortcutSettings)
		a.settingsView()
		pressKeys(a, "Down")
		if a.form() != nil {
			t.Fatal(mode, "Down should move to the first row")
		}
		pressKeys(a, "Ctrl+F")
		if a.settings == nil || a.form() != &a.settings.keys.filter {
			t.Fatal(mode, "Ctrl+F should return to the filter")
		}
	}
}

func TestStrokeKeys(t *testing.T) {
	for in, want := range map[string]string{"Ctrl+Shift+P": "Ctrl Shift P", "Ctrl++": "Ctrl +", "+": "+", ":w": ":w", "/": "/", "F1": "F1"} {
		if got := strings.Join(strokeKeys(in), " "); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// Keys and buttons stay inside the column at every width and in every preset.
func TestShortcutRowsFit(t *testing.T) {
	for _, w := range []int{540, 700, 1100} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		a := settingsApp(w)
		a.showSettings(shortcutSettings)
		custom := map[string]string{}
		for _, c := range shortcutCommands[:40] {
			custom[c.name] = "" // both buttons are only there with a shortcut
		}
		custom["Save File"] = "Ctrl+Alt+Shift+PageDown Ctrl+Shift+F12"
		for _, preset := range shortcutPresets {
			a.prefs.Shortcuts = preset
			a.shortcuts = newKeymap(preset, custom)
			for _, name := range []string{"Save File", "Command Palette"} {
				a.settings.controls = a.settings.controls[:0]
				a.changeSetting(shortcutSetting(commandNamed(t, name), editShortcut))
				a.settings.keys.strokes = strings.Fields(custom["Save File"])
				a.settingsView()
				for _, c := range a.settings.controls {
					if _, part, ok := c.id.shortcut(); ok && part != editShortcut && c.x+c.w > w-24 {
						t.Error("button outside the column", w, name, c)
					}
				}
				a.stopRecording()
			}
			a.settings.controls = a.settings.controls[:0]
			a.settingsView()
			field := box{}
			for _, c := range a.settings.controls {
				if c.id == shortcutFilter {
					field = c.box
				}
			}
			edge := 0
			for _, c := range a.settings.controls {
				i, part, ok := c.id.shortcut()
				if !ok {
					continue
				}
				if part == removeShortcut && c.x < edge {
					t.Fatal("the button overlaps the keys", w, preset, shortcutCommands[i].name)
				}
				edge = c.x + c.w
				if edge > field.x+field.w {
					t.Error("too wide", w, preset, shortcutCommands[i].name, edge-field.x-field.w)
				}
			}
		}
	}
}

// An open menu answers to the shortcuts it shows.
func TestCustomShortcutInMenu(t *testing.T) {
	for _, mode := range keyboardModes {
		a := shortcutApp(t, mode, "one\ntwo\n")
		must(t, a.setShortcut(commandNamed(t, "Cut"), "Ctrl+Alt+J"))
		a.doc().set(cursor{0, 3})
		open := func() {
			a.treeMenu = &treeMenu{selected: -1, doc: a.doc(), version: a.doc().version, symbolOffset: -1}
		}
		open()
		if got := a.menuShortcut(a.treeMenu.gitOffset() + 1); got != "Ctrl+Alt+J" {
			t.Fatal(mode, "menu shows", got)
		}
		// Without a clipboard, Cut keeps the text and says why.
		ran := func() bool { return contents(a.doc().root) == "\ntwo\n" || strings.Contains(a.notice, "clipboard") }
		pressKeys(a, "Ctrl+X")
		if ran() {
			t.Fatal(mode, "the old key still works")
		}
		open()
		pressKeys(a, "Ctrl+Alt+J")
		if a.treeMenu != nil || !ran() {
			t.Fatal(mode, "the new key did nothing", a.notice)
		}
	}
}

// The letters of a question must not come from a changed shortcut.
func TestShortcutsLeaveQuestionsAlone(t *testing.T) {
	a := shortcutApp(t, regularMode, "text")
	must(t, a.setShortcut(commandNamed(t, "Select Next Occurrence"), "Alt+J"))
	a.typed("x")
	a.dialog, a.closeFocus = "close", closeSave
	pressKeys(a, "Alt+J Ctrl+Shift+D")
	if a.dialog != "close" || a.doc() == nil || !a.current().dirty() {
		t.Fatal("answered the question", a.dialog)
	}
	a.dialog = "conflict"
	a.doc().conflict = []delta{{Add: []byte("kept")}}
	pressKeys(a, "Ctrl+D")
	if len(a.doc().conflict) != 1 {
		t.Fatal("discarded the edit")
	}
}

func TestShortcutsOfTwoWindows(t *testing.T) {
	a := shortcutApp(t, regularMode, "text")
	x, y := commandNamed(t, "Save File"), commandNamed(t, "Save All")
	must(t, a.setShortcut(x, "Ctrl+J"))
	other := &app{prefs: a.prefs}
	must(t, other.loadShortcuts())
	must(t, other.setShortcut(x, "Ctrl+L"))
	must(t, a.setShortcut(y, "Ctrl+J"))
	if got := a.keymap().bound; !slices.Equal(got[x], []string{"Ctrl+L"}) || !slices.Equal(got[y], []string{"Ctrl+J"}) {
		t.Fatal(got[x], got[y])
	}
}

func TestHeldFirstStroke(t *testing.T) {
	a := shortcutApp(t, regularMode, "text")
	must(t, a.setShortcut(commandNamed(t, "Save All"), "Ctrl+K S"))
	pressKeys(a, "Ctrl+K")
	for i := 0; i < 2; i++ {
		a.key(event{kind: evKey, key: "K", ctrl: i == 0, repeat: true}) // Ctrl goes up first
		if a.keys.stroke != "Ctrl+K" {
			t.Fatal("dropped the first stroke", i)
		}
	}
}

func TestPaletteShortcutRecording(t *testing.T) {
	a := shortcutApp(t, regularMode, "one\ntwo")
	a.h = 680
	a.openCommands()
	p := a.picker
	p.field.set("join lines")
	a.filterCommands()
	click := func(button int, b box) {
		t.Helper()
		e := event{kind: evDown, button: button, x: b.x + 10, y: b.y + 10}
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
	}
	edit := func() {
		t.Helper()
		click(3, a.commandLayout().list)
		if a.treeMenu == nil {
			t.Fatal("no shortcut menu")
		}
		click(1, a.treeMenuLayout().rows[0])
		if a.treeMenu != nil || a.picker.keys.recording == 0 {
			t.Fatal("recorder did not open")
		}
	}
	edit()
	pressKeys(a, "A")
	a.typed("a")
	if p.keys.hint == "" || p.field.text != "join lines" {
		t.Fatal("invalid key reached filter")
	}
	pressKeys(a, "Ctrl+P Escape")
	if p.keys.recording != 0 || a.picker != p || a.commandShortcut(p.matches[0]) == "Ctrl+P" {
		t.Fatal("cancel")
	}
	edit()
	pressKeys(a, "Ctrl+K J")
	a.typed("j")
	pressKeys(a, "Enter")
	if a.picker != p || p.keys.recording != 0 || p.field.text != "join lines" || a.commandShortcut(p.matches[0]) != "Ctrl+K J" {
		t.Fatal("shortcut not saved in palette")
	}
	checkText(t, a, "one\ntwo")
	pressKeys(a, "Enter")
	a.recentCommands()
	edit()
	pressKeys(a, "Delete")
	if a.commandShortcut(a.picker.matches[0]) != "" {
		t.Fatal("remove in recent commands")
	}
	a.finishCommands(false)
	a.choices("Choose", []string{"Join Lines"}, func(int) { t.Fatal("ran choice") })
	click(3, a.commandLayout().list)
	if a.treeMenu != nil {
		t.Fatal("non-command choice offered shortcut")
	}
}

func TestPaletteExtensionShortcut(t *testing.T) {
	a := shortcutApp(t, vimMode, "")
	c := command{name: "Example: Sort", id: extensionCommands}
	a.extensions.commands = []extensionCommand{{command: c}}
	a.shortcuts = nil
	a.openCommands()
	p := a.picker
	p.field.set(c.name)
	a.filterCommands()
	b := a.commandLayout().list
	a.mouse(event{kind: evDown, button: 3, x: b.x + 8, y: b.y + 8})
	pressKeys(a, "Down Enter Ctrl+Alt+J Enter")
	if a.picker != p || a.commandShortcut(c) != "Ctrl+Alt+J" {
		t.Fatal("failed to bind extension command")
	}
	p.field.set("ctrl+alt+j")
	a.filterCommands()
	if len(p.matches) == 0 || p.matches[0] != c {
		t.Fatal("missing shortcut match", p.matches)
	}
	a.extensions.commands[0].name = "Example: Another"
	a.shortcuts = nil
	if _, ok := a.shortcutIndex(c); ok {
		t.Fatal("stale extension command is editable")
	}
}

func TestCommandCatalog(t *testing.T) {
	// Adding an ID inside a dispatch range must also give it a catalog entry.
	lsp := map[commandID]bool{}
	for _, c := range appendLSPCommands(nil) {
		if lsp[c.id] || shortcutCommands[commandNamed(t, c.name)] != c {
			t.Errorf("inconsistent LSP command %v", c)
		}
		lsp[c.id] = true
	}
	for id := existingKey; id <= changePrograms; id++ {
		if id.isLSP() != lsp[id] {
			t.Errorf("LSP dispatch and catalog disagree for %d", id)
		}
	}
	for mod := modifiers(0); mod <= ctrl|shift|alt; mod++ {
		if got := (command{mod: mod}).event().modifiers(); got != mod {
			t.Errorf("modifiers %d became %d", mod, got)
		}
	}
}

func TestMergeCommandCatalog(t *testing.T) {
	a := shortcutApp(t, keyboardModes[0], "one\n")
	a.syncUI.editor = mergeFixture("L\n", "R\n", "<<<<<<< HEAD\nL\n=======\nR\n>>>>>>> topic\n")
	a.openCommands()
	want := []commandID{mergeUseCurrent, mergeUseIncoming, mergeUseBoth, mergeUndo, mergeNext, mergePrevious, mergeSave, mergeResolve}
	for i, id := range want {
		c := a.picker.all[i]
		if c.id != id {
			t.Errorf("merge action %d: got %v, want %d", i, c, id)
		}
		if slices.Contains(shortcutCommands, c) != (i < 3) {
			t.Errorf("unexpected shortcut eligibility for %v", c)
		}
	}
}
