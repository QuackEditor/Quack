package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A picker owns its callbacks and data only while it is open. The key on
// a choice is an index, so duplicate labels are unambiguous after filtering.
func (a *app) choices(hint string, names []string, pick func(int)) {
	if len(names) == 0 {
		a.message("No results")
		return
	}
	p := &commandPalette{focus: a.focus, hint: hint, choose: pick, all: make([]command, len(names))}
	for i, s := range names {
		p.all[i] = command{name: s, key: strconv.Itoa(i), id: pickerChoice}
	}
	a.showPicker(p)
}

type commandUsage struct {
	recent []command
	count  map[command]int
}

func (a *app) usedCommand(c command) {
	switch c.id {
	case pickerChoice, pickGitFile, tabNumber, recentCommands, toggleLSP, toggleSemantic, lspDefinition, lspTypeDefinition, lspImplementation, lspReferences, lspRename:
		return
	}
	u := &a.usage
	if u.count == nil {
		u.count = make(map[command]int)
	}
	u.count[c]++
	if i := slices.Index(u.recent, c); i >= 0 {
		u.recent = slices.Delete(u.recent, i, i+1)
	}
	u.recent = append(u.recent, c)
}
func (a *app) recentCommands() {
	p := &commandPalette{focus: a.focus, hint: "Recent commands"}
	for i := len(a.usage.recent) - 1; i >= 0; i-- {
		c := a.usage.recent[i]
		if a.commandAvailable(c) {
			p.all = append(p.all, c)
		}
	}
	if len(p.all) == 0 {
		a.message("No recent commands")
		return
	}
	a.showPicker(p)
}

func (a *app) lastUsedTab() {
	for i, t := range a.Tabs {
		if t.Name == a.nav.previous && i != a.Active {
			a.switchTab(i)
			return
		}
	}
	a.message("No previous open tab")
}

func (a *app) pickJump() {
	list := slices.Clone(a.nav.back)
	slices.Reverse(list)
	names := make([]string, len(list))
	for i, v := range list {
		label := fmt.Sprintf("%s · byte %d", v.name, v.caret.Head)
		for _, t := range a.Tabs {
			if t.Name == v.name && t.doc != nil && !t.doc.binary() && (t.doc.src == nil || t.doc.src.ready == nil || t.doc.indexedThrough(v.caret.Head)) {
				x, y := t.doc.root.xy(min(v.caret.Head, t.doc.root.len()), t.doc.indent.size())
				label = fmt.Sprintf("%s:%d:%d", v.name, y+1, x+1)
				break
			}
		}
		names[i] = label
	}
	a.choices("Jump history", names, func(i int) {
		from := a.location()
		if a.restoreLocation(list[i], false) {
			a.remember(from)
		}
	})
}
func (a *app) switchTest() {
	name := a.activeName()
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(filepath.Base(name), ext)
	dir := filepath.Dir(name)
	var files []string
	if strings.HasPrefix(base, "test_") {
		files = []string{strings.TrimPrefix(base, "test_")}
	} else {
		for _, suffix := range []string{"_test", ".test", ".spec", "Test"} {
			if strings.HasSuffix(base, suffix) {
				files = []string{strings.TrimSuffix(base, suffix)}
				break
			}
		}
	}
	if len(files) == 0 {
		switch ext {
		case ".go":
			files = []string{base + "_test"}
		case ".py":
			files = []string{"test_" + base, base + "_test"}
		case ".java", ".kt", ".cs":
			files = []string{base + "Test"}
		default:
			files = []string{base + ".test", base + ".spec", base + "_test"}
		}
	}
	for _, file := range files {
		target := filepath.Join(dir, file+ext)
		if a.projectFile(target) {
			a.keepPreview()
			a.open(target)
			return
		}
	}
	a.message("No matching source or test in this folder")
}

func (a *app) pinTab(t *tab) {
	t.Pinned = !t.Pinned
	if t.Pinned {
		t.Preview = false
		a.message("Tab pinned")
	} else {
		a.message("Tab unpinned")
	}
	a.checkpoint = time.Now()
}
