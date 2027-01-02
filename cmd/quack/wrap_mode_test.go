package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWordWrapSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(600)
	a.showCategory(editorPreferences)
	a.settingsView()
	if a.prefs.WordWrap != wrapAuto {
		t.Fatal("expected Auto by default")
	}
	for i, mode := range []wrapMode{wrapOff, wrapOn, wrapAuto} {
		for _, c := range a.settings.controls {
			if c.id == firstWordWrap+setting(i) {
				a.clickAt(c.x+c.w/2, c.y+c.h/2)
				break
			}
		}
		p, err := loadPreferences()
		must(t, err)
		if a.prefs.WordWrap != mode || p.WordWrap != mode || (a.editor() == &wrappedEditor) != (mode == wrapOn) {
			t.Fatalf("want %s for code, live %s, saved %s", mode, a.prefs.WordWrap, p.WordWrap)
		}
		if a.wrapEnabled("notes.txt") != (mode != wrapOff) {
			t.Fatal("wrong plain text default", mode)
		}
	}
	path, err := settingsPath()
	must(t, err)
	for value, want := range map[string]wrapMode{`"On"`: wrapOn, `"Auto"`: wrapAuto, `"Off"`: wrapOff, `"unknown"`: wrapAuto} {
		must(t, os.WriteFile(path, []byte(`{"WordWrap":`+value+`,"FontSize":22}`), 0600))
		p, err := loadPreferences()
		must(t, err)
		if p.WordWrap != want || p.FontSize != 22 {
			t.Fatal("loading", value, p)
		}
		a.prefs = p
		a.changeSetting(showNumbers)
		saved, err := loadPreferences()
		must(t, err)
		if saved.WordWrap != want || saved.LineNumbers == p.LineNumbers {
			t.Fatal("saving another preference", value, saved)
		}
	}
}

func TestWordWrapAutoLanguage(t *testing.T) {
	a := previewApp(t)
	for _, tc := range []struct {
		name, prefix string
		wrap         bool
	}{
		{"README", "", true}, {"notes.txt", "", true}, {"guide.MD", "", true},
		{"story.markdown", "", true}, {"article.mdx", "", true}, {"manual.rst", "", true},
		{"script", "#!/bin/sh\n", false}, {"data.json", "", false}, {"a.go", "", false},
	} {
		must(t, os.WriteFile(filepath.Join(a.root, tc.name), []byte(tc.prefix+strings.Repeat("word ", 80)), 0600))
		a.open(tc.name)
		if a.activeName() != tc.name || (a.editor() == &wrappedEditor) != tc.wrap || a.wrapEnabled(tc.name) != tc.wrap || len(a.Wraps) != 0 {
			t.Fatal("wrong automatic mode for", tc.name)
		}
	}
	kind := plainCode
	a.setLanguage(a.current(), &kind)
	a.bindEditor()
	if a.editor() != &wrappedEditor || a.editorList().count < 2 {
		t.Fatal("expected plain text to wrap after changing language")
	}
	a.setLanguage(a.current(), nil)
	a.bindEditor()
	if a.editor() != &plainEditor || a.doc().wrap != nil {
		t.Fatal("expected Go after resetting language")
	}
}

func TestWordWrapClickAndClear(t *testing.T) {
	isolatedAvatarCache(t)
	a := previewApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "notes.md"), []byte(strings.Repeat("word ", 80)), 0600))
	prepareStatusPainter(a)
	click := func(name string, want bool) {
		t.Helper()
		a.open(name)
		a.drawStatus()
		b := a.status.wrap
		a.clickAt(b.x+b.w/2, b.y+b.h/2)
		if v, ok := a.Wraps[name]; !ok || v != want || (a.editor() == &wrappedEditor) != want {
			t.Fatal("status click", name, a.Wraps)
		}
	}
	restart := func() {
		t.Helper()
		root := a.root
		must(t, a.persist())
		a.session.close()
		s, err := openSession(root)
		must(t, err)
		a.session = s
		a.activate(a.Active)
	}
	click("notes.md", false)
	click("a.go", true)
	restart()
	for _, name := range []string{"notes.md", "a.go"} {
		a.open(name)
		if (a.editor() == &wrappedEditor) != (name == "a.go") {
			t.Fatal("lost file choice", name, a.Wraps)
		}
	}
	a.clearCaches()
	waitForCacheClear(t, a)
	if len(a.Wraps) != 0 || a.editor() != &plainEditor || a.doc().wrap != nil {
		t.Fatal("clearing caches left the code file wrapped")
	}
	restart()
	a.open("notes.md")
	if len(a.Wraps) != 0 || a.editor() != &wrappedEditor || a.prefs.WordWrap != wrapAuto {
		t.Fatal("did not return to Auto after clearing caches")
	}
}
