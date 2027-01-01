package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Only the click asks for children. Keep a copy of the hit because the next
// frame (including a background scan's progress) reuses the hit slice.
func (a *app) pickBreadcrumb(h scopeHit) {
	if h.path != "" && h.path != a.activeName() {
		a.pickFolder(h.box, h.path)
		return
	}
	d := h.doc
	show := func(list []declaration, err error) {
		if err != nil {
			a.message(err.Error())
			return
		}
		if len(list) == 0 {
			a.message("No symbols in this file")
			return
		}
		icon := iconFile
		if h.line >= 0 {
			icon = iconCode
		}
		p := a.newMenu(choice(icon, h.label, nil))
		p.anchor, p.brief = h.box, len(list) < 8
		items := make([]menuAction, len(list))
		for i, s := range list {
			items[i] = choice(iconCode, s.name, nil).noted(strconv.Itoa(s.row))
		}
		p.setMenu(items)
		p.choose = func(i int) {
			if a.doc() != d || d.version != h.version || a.paneGroup() != h.group {
				return
			}
			a.keepPreview()
			a.goTo(jumpTarget{at: list[i].pos}, a.location())
			a.blink.restart()
		}
		a.showPicker(p)
	}
	if h.line < 0 {
		a.withSymbols(show)
		return
	}
	t, size, hints := d.root, d.indent.size(), d.foldCandidates()
	kind, _ := d.languageFor(a.activeName())
	start := t.start(h.line + 1)
	work := func(ctx context.Context) func() {
		list, err := scopeChildren(ctx, t, h.line, kind, size, hints)
		return func() {
			if err == nil && len(list) == 0 {
				// A one-line declaration has no body. Offer its peers instead.
				a.withSymbols(show)
				return
			}
			show(list, err)
		}
	}
	if t.len()-start > 128<<10 {
		a.asyncScan(work)
	} else {
		work(context.Background())()
	}
}

// Scan only the selected body, keeping the direct children in source order.
// A statement is useful even in a leaf block with no named declarations.
func scopeChildren(ctx context.Context, t *tree, line int, kind syntaxKind, size int, hints *foldSet) ([]declaration, error) {
	head := classifyFold(scopePrefix(t, line), kind, size)
	span, known := hints.at(line)
	depth := -1
	var fence string
	var children []declaration
	err := visitLinesFrom(ctx, t, t.start(line+1), foldPrefix, func(row, at, _ int, b []byte) bool {
		index := line + row
		if known && index > span.EndLine {
			return false
		}
		l := classifyFold(b, kind, size)
		if l.blank || l.comment != 0 {
			return true
		}
		indent := l.indent
		if kind == markdown {
			if fence != "" {
				if bytes.HasPrefix(bytes.TrimSpace(b), []byte(fence)) {
					fence = ""
				}
				return true
			}
			text := bytes.TrimSpace(b)
			if bytes.HasPrefix(text, []byte("```")) || bytes.HasPrefix(text, []byte("~~~")) {
				fence = string(text[:3])
				return true
			}
			if l.heading == 0 {
				return true
			}
			indent = l.heading
		}
		if end, _ := head.ends(l); !known && end {
			return false
		}
		if l.close != 0 && l.open == 0 {
			return true
		}
		if depth < 0 {
			depth = indent
		}
		if indent != depth {
			return true
		}
		text := bytes.TrimSpace(b)
		name := string(bytes.TrimSpace(bytes.TrimSuffix(text, []byte("{"))))
		if kind == markdown {
			name = strings.TrimSpace(name[l.heading:])
		}
		if name != "" {
			children = append(children, declaration{name, index + 1, at + len(b) - len(bytes.TrimLeft(b, " \t"))})
		}
		return true
	})
	return children, err
}

func (a *app) pickFolder(anchor box, dir string) {
	title := filepath.Base(dir)
	if dir == "." {
		title = a.title()
	}
	var items []menuAction
	add := func(path string, isDir bool) {
		label := filepath.Base(path)
		if isDir {
			items = append(items, choice(iconFolder, label, func() { a.pickFolder(anchor, path) }).more())
		} else {
			item := choice(iconFile, label, func() { a.open(path) })
			item.filePrefix = true
			items = append(items, item)
		}
	}
	root, rel, r, err := a.fileTarget(dir)
	if a.workspace != nil && dir == "." {
		for _, f := range a.workspace.folders {
			items = append(items, choice(iconFolder, f.label(), func() { a.pickFolder(anchor, f.key) }).more())
		}
	} else if err != nil {
		a.message(err.Error())
		return
	} else if r != nil {
		expanded := map[string]bool{}
		for parent := rel; parent != "."; parent = filepath.Dir(parent) {
			expanded[parent] = true
		}
		entries, err := r.list(expanded)
		if err != nil {
			a.message(err.Error())
			return
		}
		for _, e := range entries {
			if filepath.Dir(e.name) == rel && !(a.saving != nil && uploading(e)) {
				add(filepath.Join(dir, filepath.Base(e.name)), e.dir)
			}
		}
	} else {
		entries, err := os.ReadDir(filepath.Join(root, rel))
		if err != nil {
			a.message(err.Error())
			return
		}
		// Local entries use bare names at the root, while filepath.Dir
		// returns "." for those same entries in the SSH listing.
		if dir == "." {
			dir = ""
		}
		a.visitLocalItems(dir, entries, add)
	}
	if len(items) == 0 {
		a.message("Empty folder")
		return
	}
	a.syncMenu(choice(iconFolder, title, nil), items...)
	a.picker.anchor = anchor
}
