package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *app) inputBox(f *input, r box, placeholder string, focused bool) {
	old := a.clip
	a.clip = r
	y := r.y + r.h/2 + 5
	x := r.x + 1
	if len(f.text) == 0 {
		a.text(x, y, placeholder, muted)
	}
	at := a.width(&a.ui, f.text[:f.at])
	f.scroll = clamp(f.scroll, max(0, at-r.w+6), max(0, at-2))
	x -= f.scroll
	if focused {
		anchor := a.width(&a.ui, f.text[:f.anchor])
		a.fill(x+min(at, anchor), y-16, abs(at-anchor), 20, selection)
	}
	a.text(x, y, f.text, fg)
	if focused {
		a.fill(x+at, y-15, 2, 18, blue)
	}
	a.clip = old
}
func (a *app) fileIcon(x, y int, name string) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	c := dim
	switch ext {
	case "go":
		c = teal
	case "tsx", "ts":
		ext = "ts"
		c = blue
	case "js", "jsx", "json":
		ext = "js"
		c = gold
	case "css", "rs", "py", "sh":
		c = purple
	case "html", "cpp", "c", "h":
		c = red
	case "md":
		c = green
	}
	if len(ext) > 2 || len(ext) == 0 {
		a.fill(x+2, y-6, 10, 13, c)
		a.fill(x+3, y-5, 8, 11, pane)
		a.fill(x+4, y-2, 5, 1, c)
		a.fill(x+4, y+1, 5, 1, c)
	} else {
		a.note(x, y+4, strings.ToUpper(ext), c)
	}
}
func (a *app) sidebar() {
	a.fill(0, 0, a.Width, a.h, pane)
	a.fill(0, 0, a.Width, bar, top)
	c := dim
	ph := "Search project"
	if a.quick {
		ph = "Quick open"
		a.note(10, 25, "›_", blue)
	} else {
		a.magnifier(17, 19, c)
	}
	a.inputBox(&a.search, box{35, 0, a.Width - 65, bar}, ph, a.focus == "search")
	if a.searchMode() {
		a.cross(a.Width-18, bar/2, dim)
	}
	a.fill(0, bar-1, a.Width, 1, border)
	if a.focus == "search" {
		a.fill(0, bar-2, a.Width, 2, blue)
	}
	a.clip = box{0, bar, a.Width - 1, a.h - bar}
	n, off := len(a.entries), a.TreeRow
	searching := a.searchMode()
	if searching {
		n = len(a.results)
		off = a.resultRow
	}
	off = clamp(off, 0, max(0, n-a.sideRows()))
	if searching {
		a.resultRow = off
	} else {
		a.TreeRow = off
	}
	for i := off; i < n && i <= off+a.sideRows(); i++ {
		y := bar + 5 + (i-off)*entryH
		mid := y + entryH/2
		selected := false
		if searching {
			selected = i == a.resultSelect
		} else if a.focus == "tree" {
			selected = i == a.treeSelect
		} else {
			selected = a.entries[i].name == a.activeName()
		}
		if selected {
			a.fill(0, y, a.Width, entryH, active)
			a.fill(0, y, 2, entryH, blue)
		} else if a.mx < a.Width && a.my >= y && a.my < y+entryH {
			a.fill(0, y, a.Width, entryH, hover)
		}
		if searching {
			v := a.results[i]
			if a.quick || v.group {
				a.fileIcon(12, mid, v.path)
				end := a.text(36, mid+5, filepath.Base(v.path), fg)
				if dir := filepath.Dir(v.path); dir != "." {
					a.note(end+8, mid+4, dir, muted)
				}
			} else {
				a.fill(19, y, 1, entryH, border)
				s := v.preview
				idx := strings.Index(s, a.search.text)
				if idx < 0 {
					a.note(36, mid+4, s, dim)
				} else {
					x := a.note(36, mid+4, s[:idx], dim)
					x = a.note(x, mid+4, a.search.text, gold)
					a.note(x, mid+4, s[idx+len(a.search.text):], dim)
				}
			}
		} else {
			e := a.entries[i]
			x := 12 + e.depth*16
			if e.dir {
				a.arrow(x+6, mid, a.Expanded[e.name], dim)
			} else {
				a.fileIcon(x, mid, e.name)
			}
			color := fg
			if e.dir {
				color = blue
			}
			a.text(x+24, mid+5, filepath.Base(e.name), color)
		}
	}
	if n == 0 {
		label := "Empty folder"
		if searching {
			label = "No matches"
			if a.output != nil || !a.startSearch.IsZero() {
				label = "Searching…"
			}
		}
		a.text(15, bar+32, label, dim)
	}
	if searching && a.searchInfo != "" {
		a.fill(0, a.h-32, a.Width, 32, top)
		a.note(8, a.h-11, a.searchInfo, gold)
	}
	if n > a.sideRows() {
		h := a.h - bar
		thumb := max(20, h*a.sideRows()/n)
		a.fill(a.Width-6, bar+(h-thumb)*off/(n-a.sideRows()), 4, thumb, 0x414855)
	}
	a.full()
	a.fill(a.Width-1, 0, 1, a.h, border)
}
func (a *app) buttons() bool {
	for _, t := range a.Tabs {
		if t.dirty() {
			return true
		}
	}
	return false
}
func (a *app) tabBar() {
	a.fill(a.Width, 0, a.w-a.Width, bar, top)
	a.fill(a.Width, bar-1, a.w-a.Width, 1, border)
	end := a.w
	if a.buttons() {
		end -= 146
		a.text(end+13, 26, "Save", dim)
		a.text(end+71, 26, "Save all", blue)
	}
	space := end - a.Width
	a.tabs = a.tabs[:0]
	width := func(i int) int { return min(space, clamp(a.width(&a.ui, filepath.Base(a.Tabs[i].Name))+68, 102, 220)) }
	a.tabStart = min(a.tabStart, a.Active)
	if len(a.Tabs) > 0 {
		total := width(a.Active)
		for i := a.Active - 1; i >= a.tabStart; i-- {
			total += width(i)
			if total > space {
				a.tabStart = i + 1
				break
			}
		}
	}
	x := a.Width
	for i := a.tabStart; i < len(a.Tabs) && x < end; i++ {
		t := a.Tabs[i]
		w := width(i)
		b := box{x, 0, min(w, end-x), bar}
		a.tabs = append(a.tabs, tabArea{b, i})
		a.clip = b
		on := b.has(a.mx, a.my)
		col := dim
		if i == a.Active {
			a.fill(x, 0, w, bar, bg)
			a.fill(x, 0, w, 2, blue)
			col = fg
		} else if on {
			a.fill(x, 0, w, bar-1, hover)
		}
		a.fill(x+w-1, 0, 1, bar, border)
		if t.dirty() && !(on && a.mx > x+w-26) {
			a.dot(x+w-15, bar/2, blue)
		} else if on || i == a.Active {
			a.cross(x+w-16, bar/2, dim)
		}
		a.fileIcon(x+12, bar/2, t.Name)
		a.clip.w = min(b.w, w-26)
		a.text(x+35, 26, filepath.Base(t.Name), col)
		x += w
	}
	a.full()
}
func (a *app) dialogBox() box {
	w := min(a.w-a.Width-16, 455)
	h := 46
	if a.dialog == "replace" {
		h = 103
	}
	if a.dialog == "conflict" || a.dialog == "close" {
		h = 82
		w = min(a.w-16, 625)
	}
	return box{a.w - w - 8, bar + 7, w, h}
}
func (a *app) overlay() {
	if a.dialog != "" {
		r := a.dialogBox()
		a.fill(r.x-1, r.y-1, r.w+2, r.h+2, 0x47546c)
		a.fill(r.x, r.y, r.w, r.h, pane)
		a.clip = r
		switch a.dialog {
		case "close":
			a.text(r.x+14, r.y+27, "Save changes to "+filepath.Base(a.activeName())+"?", fg)
			a.text(r.x+14, r.y+60, "Enter   Save      D   Discard      Esc   Cancel", blue)
		case "conflict":
			if d := a.doc(); d != nil && len(d.conflict) > 0 {
				a.text(r.x+14, r.y+27, fmt.Sprintf("Unresolved edit at byte %d   %q", d.conflict[0].At, string(d.conflict[0].Add)), gold)
				a.text(r.x+14, r.y+60, "C   Copy      I   Insert at cursor      D   Discard      Esc   Cancel", blue)
			}
		default:
			label := map[string]string{"find": "Find", "replace": "Find", "goto": "Go to line", "rename": "Rename"}[a.dialog]
			a.text(r.x+12, r.y+27, label, blue)
			a.inputBox(&a.field, box{r.x + 99, r.y, r.w - 112, 42}, "", a.focus == "dialog")
			if a.dialog == "replace" {
				a.text(r.x+12, r.y+64, "Replace", blue)
				a.inputBox(&a.replacement, box{r.x + 99, r.y + 38, r.w - 112, 42}, "", a.focus == "replacement")
				a.note(r.x+12, r.y+93, "Tab   Switch fields      Enter   Next      Ctrl Enter   Replace all", dim)
			}
		}
		a.full()
	}
	s := a.notice
	if s == "" && a.saving != nil {
		s = "Saving…"
	}
	c := fg
	if t := a.current(); t != nil && s == "" {
		if t.problem != "" {
			s = t.problem
			c = red
		} else if t.doc != nil && len(t.doc.conflict) > 0 {
			s = "Unresolved edits   Ctrl Shift R"
			c = gold
		} else if t.doc != nil && t.doc.src.ready != nil {
			s = "Indexing…"
			c = dim
		}
	}
	if s != "" {
		x := max(2, a.w-34-a.width(&a.ui, s))
		a.fill(x, a.h-39, a.w-x-8, 31, active)
		a.text(x+10, a.h-18, s, c)
	}
}
func (a *app) render() {
	a.w, a.h = a.win.size()
	if a.scale != a.win.pixelScale {
		a.fonts(a.Font)
	}
	a.Width = clamp(a.Width, 150, max(150, a.w-300))
	a.title()
	a.full()
	a.fill(0, 0, a.w, a.h, bg)
	a.sidebar()
	a.tabBar()
	a.codeView()
	a.overlay()
	a.flush()
	a.win.present()
	if !a.opened.IsZero() && a.trace {
		fmt.Fprintf(os.Stderr, "open %s %s\n", a.activeName(), time.Since(a.opened))
	}
	a.opened = time.Time{}
	a.paint = false
}
