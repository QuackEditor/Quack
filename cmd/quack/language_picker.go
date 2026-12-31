package main

import (
	"sort"
	"strings"
)

func (a *app) pickLanguage() {
	t := a.current()
	if t == nil || t.doc == nil || a.comparedFile() != "" {
		return
	}
	d := t.doc
	choose := func(kind *syntaxKind) func() {
		return func() {
			if a.current() == t && t.doc == d {
				a.setLanguage(t, kind)
			}
		}
	}
	list := make([]menuAction, len(languages)+1)
	list[0] = choice(iconReset, "Auto-detect", choose(nil))
	for i := range languages {
		lang := &languages[i]
		kind := syntaxKind(i)
		ext := "." + strings.ReplaceAll(lang.ext, " ", " .")
		list[i+1] = choice(iconFile, lang.name, choose(&kind)).noted(ext)
	}
	// Keep the current choice next to Auto-detect, even in a short window.
	selected := 0
	if k := d.languageOverride; k != nil {
		i := int(*k) + 1
		list[1], list[i] = list[i], list[1]
		selected = 1
	}
	list[selected].icon = iconCheck
	rest := list[selected+1:]
	sort.Slice(rest, func(i, j int) bool {
		return strings.ToLower(rest[i].label) < strings.ToLower(rest[j].label)
	})
	a.syncMenu(choice(iconEditor, languagePicker, nil), list...)
	a.picker.prompt = "Filter by language or extension"
	a.picker.selected = selected
	// Give "ts" and ".ts" priority over TSX. Markdown fence aliases such
	// as "golang" and "csharp" also work here.
	a.picker.alias = func(query string) string {
		if k, ok := fences[strings.TrimPrefix(query, ".")]; ok {
			return languages[k].name
		}
		return ""
	}
}

func (a *app) setLanguage(t *tab, kind *syntaxKind) {
	if kind == nil {
		delete(a.Languages, t.Name)
	} else {
		if a.Languages == nil {
			a.Languages = make(map[string]string)
		}
		a.Languages[t.Name] = languages[*kind].name
	}
	t.doc.languageOverride = kind
	cfg, _ := readProjectSettings(a.root)
	a.configureFile(t, cfg)
	if p := a.revision; p != nil && p.draft == t.doc && p.old != nil {
		p.old.languageOverride = kind
	}
	a.paint = true
	if a.state != "" {
		a.checkpointSoon()
	}
}
