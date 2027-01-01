package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLanguagePicker(t *testing.T) {
	a := keyApp(t, regularMode, "def greet():\n    pass\n")
	a.w, a.h = 540, 300
	prepareStatusPainter(a)
	d := a.doc()
	d.set(cursor{4, 9})
	before := a.mapKey(d)
	click := func(b box) { a.clickAt(b.x+b.w/2, b.y+b.h/2) }
	a.drawStatus()
	click(a.status.language)
	b := a.serverLayout().buttons[serverLanguage]
	a.mouse(event{kind: evDown, button: 1, x: b.x + 5, y: b.y + 5})
	a.mouse(event{kind: evUp, button: 1, x: 0, y: 0})
	if a.status.menu != statusLanguage || a.picker != nil {
		t.Fatal("releasing outside the button should cancel")
	}
	click(b)
	p := a.picker
	if a.status.menu != 0 || p == nil || !a.picking(languagePicker) || len(p.matches) != len(languages)+1 {
		t.Fatal("expected all highlighters and Auto-detect")
	}
	if v := p.action(p.matches[0]); v.label != "Auto-detect" || v.icon != iconCheck {
		t.Fatal("missing automatic choice", v)
	}
	a.typed(".py")
	r := a.commandLayout().list
	a.clickAt(r.x+20, r.y+menuHeight/2)
	if a.picker != nil || a.focus != "code" || before.kind != goCode || a.mapKey(d).kind != pythonCode {
		t.Fatal("filtered choice did not update highlighting")
	}
	if marker, _ := d.commentMarkers(); marker != "# " || d.dirty() || !a.current().Preview || d.main() != (cursor{4, 9}) {
		t.Fatal("language change should affect comments and preserve the preview and selection")
	}
	a.drawStatus()
	if a.status.language.w != a.width(&a.small, "Python")+20 {
		t.Fatal("stale language label")
	}
	click(a.status.language)
	press(a, "Tab", shift)
	press(a, "Space", 0)
	a.typed(" ")
	if p := a.picker; p == nil || p.field.text != "" || p.selected != 1 || p.menu[1].label != "Python" || p.menu[1].icon != iconCheck {
		t.Fatal("keyboard activation should show the current language next to Auto-detect")
	}
	a.typed("Rust")
	press(a, "Escape", 0)
	if a.mapKey(d).kind != pythonCode || a.prefs.EnableLSP {
		t.Fatal("cancel changed the highlighter or enabled LSP")
	}
}

func TestLanguageOverrideSession(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	pick := func(query string) {
		t.Helper()
		choose(t, a, "change language", pickLanguage)
		a.typed(query)
		press(a, "Return", 0)
	}
	pick("Plain text")
	a.open("b.go")
	if k, _ := a.doc().languageFor("b.go"); k != goCode {
		t.Fatal("override leaked to a different file with the same extension")
	}
	must(t, a.session.rename("a.go", "moved.py", a.prefs))
	a.session.close()
	s, err := openSession(a.root)
	must(t, err)
	a.session = s
	a.open("moved.py")
	d := a.doc()
	if k, _ := d.languageFor(d.path); k != plainCode || d.canPair('"') {
		t.Fatal("explicit plain text lost after rename and restart")
	}
	a.extensions.associations = &fileAssociations{".py": rustCode}
	a.useFileAssociations()
	if k, _ := d.languageFor(a.activeName()); k != plainCode {
		t.Fatal("extension reload replaced the manual choice")
	}
	pick("auto")
	if k, _ := d.languageFor(d.path); k != rustCode || len(a.Languages) != 0 {
		t.Fatal("reset did not restore the extension association")
	}
	a.extensions.associations = nil
	a.useFileAssociations()
	if k, _ := d.languageFor(d.path); k != pythonCode {
		t.Fatal("reset ignored the new filename")
	}
}

func TestLanguageOverrideUntitled(t *testing.T) {
	a := previewApp(t)
	a.newUntitled()
	name := a.activeName()
	a.pickLanguage()
	a.typed("C++")
	press(a, "Return", 0)
	untitledSave(a, "sample.txt")
	if a.Languages["sample.txt"] != "C++" || a.Languages[name] != "" {
		t.Fatal("language did not follow Save As", a.Languages)
	}
	a.newUntitled()
	a.pickLanguage()
	a.typed("SQL")
	press(a, "Return", 0)
	a.removeTab(a.Active, false)
	if len(a.Languages) != 1 || a.Languages[name] != "" {
		t.Fatal("closed untitled tab left an override", a.Languages)
	}
}

func TestLanguageOverrideAutoDetect(t *testing.T) {
	a := previewApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "tool"), []byte("#!/usr/bin/env python3\n"), 0600))
	a.open("tool")
	d := a.doc()
	a.pickLanguage()
	a.typed("bash")
	press(a, "Return", 0)
	if k, _ := d.languageFor(d.path); k != shellCode {
		t.Fatal("could not select Shell by extension")
	}
	a.pickLanguage()
	press(a, "Up", 0)
	press(a, "Return", 0)
	if k, _ := d.languageFor(d.path); k != pythonCode {
		t.Fatal("reset lost the shebang")
	}
}

func TestLanguagePickerMatches(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	a.pickLanguage()
	p := a.picker
	for query, want := range map[string]string{
		"ts": "TypeScript", ".ts": "TypeScript", "JS": "JavaScript",
		"csharp": "C#", "go.work": "Go module", "XML": "HTML",
	} {
		p.field.set(query)
		a.filterCommands()
		if len(p.matches) == 0 || p.action(p.matches[0]).label != want {
			t.Errorf("%q should put %s first", query, want)
		}
	}
	for i := range languages {
		name := languages[i].name
		p.field.set(name)
		a.filterCommands()
		if len(p.matches) == 0 || p.action(p.matches[0]).label != name {
			t.Errorf("missing highlighter %q", name)
		}
	}
}

func TestLanguageOverrideSemanticColors(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	d := a.doc()
	c := a.languageClient()
	defer a.stopLSP()
	c.diagnostics.doc, c.diagnostics.name = d, a.activeName()
	c.semantic = &semanticState{rows: map[int]*semanticLine{0: {}}}
	for _, k := range []syntaxKind{pythonCode, goCode} {
		a.setLanguage(a.current(), &k)
		if (a.semanticRows(d) != nil) != (k == goCode) {
			t.Fatal("server colors should only refine the matching highlighter")
		}
	}
}
