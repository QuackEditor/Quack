package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *app) inputFace(f *input) *face {
	if f == &a.search || a.naming != nil && f == &a.field {
		return &a.files
	}
	return &a.ui
}

func (a *app) inputBox(f *input, r box, placeholder string, focused bool) {
	old := a.clip
	a.clip = r
	font := a.inputFace(f)
	mid := r.y + r.h/2
	y, h := mid+5, 20
	if font == &a.files {
		y = mid + a.fileBaseline
		h = min(r.h-4, a.prefs.FontSize+6)
	}
	x := r.x + 1
	if len(f.text) == 0 {
		left := x
		if focused {
			left += 3
		}
		a.label(font, left, y, placeholder, a.muted)
	}
	at := a.width(font, f.text[:f.at])
	f.scroll = clamp(f.scroll, max(0, at-r.w+6), max(0, at-2))
	x -= f.scroll
	if focused {
		anchor := a.width(font, f.text[:f.anchor])
		a.fill(x+min(at, anchor), mid-h/2, abs(at-anchor), h, a.selection)
	}
	a.label(font, x, y, f.text, a.fg)
	if focused {
		a.fill(x+at, mid-h/2+1, 2, h-2, a.blue)
	}
	a.clip = old
}
func (a *app) fileIcon(x, y int, name string) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	c := a.dim
	switch ext {
	case "go":
		c = a.teal
	case "tsx", "ts", "mts", "cts":
		ext = "ts"
		c = a.blue
	case "js", "jsx", "mjs", "cjs", "json":
		ext = "js"
		c = a.gold
	case "css", "rs", "py", "sh":
		c = a.purple
	case "html", "cpp", "c", "h":
		c = a.red
	case "md":
		c = a.green
	}
	if len(ext) > 2 || len(ext) == 0 {
		a.icon(iconFile, x+7, y, c)
	} else {
		a.note(x, y+4, strings.ToUpper(ext), c)
	}
}
func (a *app) sidebar() {
	a.fill(0, 0, a.Width, a.h, a.pane)
	a.fill(0, 0, a.Width, bar, a.top)
	a.drawLogo()
	field := a.searchBox()
	edge := a.border
	if a.focus == "search" {
		edge = a.blue
	}
	inset := clamp((bar-a.prefs.FontSize-8)/2, 2, 5)
	field.y, field.h = inset, bar-2*inset
	a.well(box{logoWidth + 1, field.y, a.Width - logoWidth - 7, field.h}, 8, edge, a.focus == "search")
	ph, short, icon, tint := "Search project", "Search", iconSearch, a.dim
	if a.quick {
		ph, short, icon, tint = "Quick open", "Open", iconQuickOpen, a.blue
	}
	if a.Width >= fullSearchWidth {
		a.icon(icon, logoWidth+18, bar/2, tint)
	}
	if a.search.text == "" && a.width(&a.files, ph)+3 > field.w {
		ph = short
		if a.width(&a.files, ph)+3 > field.w {
			ph = ""
			if a.Width < fullSearchWidth && a.focus != "search" {
				a.icon(icon, logoWidth+18, bar/2, tint)
			}
		}
	}
	a.inputBox(&a.search, field, ph, a.focus == "search")
	if a.searchMode() {
		if a.mx >= a.Width-32 && a.mx < a.Width && a.my >= 0 && a.my < bar {
			a.buttonFace(box{a.Width - 29, bar/2 - 11, 22, 22}, 5, a.buttonBase(true), false)
		}
		a.icon(iconClose, a.Width-18, bar/2, a.dim)
	}
	a.fill(0, bar-1, a.Width, 1, a.border)
	s := a.sidebarList()
	s.bound()
	if a.naming != nil {
		s.reveal(a.naming.row, 0)
	}
	onTrack := a.sidebarTrack(s).has(a.mx, a.my)
	onRows := a.treeMenu == nil && a.naming == nil && !a.confirming() && a.mx >= 0 && a.mx < a.Width-splitGrab && !onTrack
	a.clip = box{0, bar, a.Width - 1, s.height}
	searching := a.searchMode()
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	entryH := s.stride
	for i := s.index(bar - 1); i < s.count; i++ {
		y := origin + i*entryH
		if y > bar+s.height {
			break
		}
		mid := y + entryH/2
		baseline := mid + a.fileBaseline
		idx := i
		if n := a.naming; n != nil {
			if i == n.row {
				a.drawNaming()
				continue
			}
			if i > n.row && a.dialog != "rename" {
				idx--
			}
		}
		selected := false
		switch {
		case searching:
			selected = i == a.resultSelect
		case a.treeMenu != nil:
			selected = a.entries[idx].name == a.treeMenu.item.name
		case a.trash != nil:
			selected = a.entries[idx].name == a.trash.name
		case a.focus == "tree":
			selected = i == a.treeSelect
		case a.naming == nil:
			selected = a.entries[idx].name == a.activeName()
		}
		if selected {
			a.highlight(box{3, y, a.Width - 8, entryH}, 5, a.blue)
		} else if onRows && a.my >= max(bar, y) && a.my < min(bar+s.height, y+entryH) {
			a.rounded(box{3, y, a.Width - 8, entryH}, 5, a.hover)
		}
		if searching {
			v := a.results[i]
			if a.quick || v.group {
				a.fileIcon(12, mid, v.path)
				end := a.label(&a.files, 36, baseline, filepath.Base(v.path), a.fg)
				if dir := filepath.Dir(v.path); dir != "." {
					a.label(&a.files, end+8, baseline, dir, a.muted)
				}
			} else {
				a.fill(19, y, 1, entryH, a.border)
				s := v.preview
				idx := strings.Index(s, a.search.text)
				if idx < 0 {
					a.label(&a.files, 36, baseline, s, a.dim)
				} else {
					x := a.label(&a.files, 36, baseline, s[:idx], a.dim)
					x = a.label(&a.files, x, baseline, a.search.text, a.gold)
					a.label(&a.files, x, baseline, s[idx+len(a.search.text):], a.dim)
				}
			}
		} else {
			e := a.entries[idx]
			x := 12 + e.depth*16
			if e.dir {
				icon := iconRight
				if a.Expanded[e.name] {
					icon = iconDown
				}
				a.icon(icon, x+7, mid, a.dim)
			} else {
				a.fileIcon(x, mid, e.name)
			}
			color := a.fg
			kind := a.git.mark(e.name).kind
			if e.dir {
				kind = max(kind, a.git.folders[e.name])
			}
			if kind == gitIgnored || !e.dir && kind != gitClean {
				color = a.gitColor(kind)
			}
			clip := a.clip
			name := filepath.Base(e.name)
			if kind > gitIgnored {
				// Reserve the right gutter for the marker, even on long names.
				cx := a.Width - 21
				if e.dir {
					a.icon(iconDot, cx, mid, a.gitColor(kind))
				} else {
					badge := kind.badge()
					a.note(cx-a.width(&a.small, badge)/2, mid+4, badge, color)
				}
				a.clip.w = cx - 11
				name = a.fitName(&a.files, name, a.clip.w-x-24)
			}
			a.label(&a.files, x+24, baseline, name, color)
			a.clip = clip
		}
	}
	a.shiftY = scrollShift{}
	if s.count == 0 {
		label, icon := "Empty folder", iconInfo
		if searching {
			label, icon = "No matches", iconSearch
			if a.output != nil || !a.startSearch.IsZero() {
				label, icon = "Searching…", iconClock
			}
		}
		mid := bar + treePad + entryH/2
		a.icon(icon, 19, mid, a.dim)
		a.label(&a.files, 36, mid+a.fileBaseline, a.fitName(&a.files, label, a.Width-44), a.dim)
	}
	if y, thumb := s.thumb(); thumb > 0 {
		col := a.thumb
		if a.drag == "sideScroll" || onTrack {
			col = a.muted
		}
		a.fill(a.Width-8, y, 4, thumb, col)
	}
	if searching && a.searchInfo != "" {
		top := bar + s.height
		a.clip = box{0, top, a.Width, a.contentBottom() - top}
		mid := (a.contentBottom() + top) / 2
		a.well(box{5, top + 2, a.Width - 10, a.contentBottom() - top - 4}, 6, a.border, false)
		a.icon(iconInfo, 20, mid, a.gold)
		a.label(&a.files, 34, mid+a.fileBaseline, a.fitName(&a.files, a.searchInfo, a.Width-48), a.gold)
	}
	a.full()
	a.fill(a.Width-1, 0, 1, a.h, a.border)
}
func (a *app) hasDrafts() bool {
	for _, t := range a.Tabs {
		if t.dirty() {
			return true
		}
	}
	return false
}

// Keep the document usable. A loaded tab gets a brief notice. A session
// tab without a buffer shows the original path until it can be opened.
func (a *app) missingFilePanel(t *tab, bottom int) {
	const hint = "Restore the file, then press Ctrl+R."
	w := a.width(&a.small, hint) + 56
	b := box{a.w - w - 12, bottom - 72, w, 60}
	if t.doc == nil {
		b.w = min(a.w-a.Width-24, max(w, a.width(&a.ui, t.Name)+56))
		b.h += 26
		b.x = a.Width + (a.w-a.Width-b.w)/2
		b.y = bar + (bottom-bar-b.h)/2
	}
	a.panel(b, 9)
	a.badge(b.x+20, b.y+20, 12, iconFile, a.red)
	a.text(b.x+39, b.y+25, missingFileTitle, a.red)
	if t.doc == nil {
		a.text(b.x+39, b.y+49, a.fitName(&a.ui, t.Name, b.w-54), a.fg)
	}
	a.note(b.x+39, b.y+b.h-15, hint, a.fg)
}

func (a *app) overlay() {
	if a.confirming() {
		a.drawConfirmation(a.dialogLayout())
		return
	}
	if a.findOpen() {
		a.findPanel(a.dialogLayout())
	} else if a.dialog == "goto" {
		a.gotoPanel(a.dialogLayout())
	} else if a.dialog == "conflict" {
		a.conflictPanel()
	}
	a.drawNotice()
}

func (a *app) conflictPanel() {
	d := a.doc()
	if d == nil || len(d.conflict) == 0 {
		return
	}
	w := min(a.w-16, 625)
	r := box{a.w - w - 8, bar + 7, w, 82}
	a.panel(r, 10)
	a.clip = r
	a.badge(r.x+24, r.y+23, 12, iconWarning, a.gold)
	title := fmt.Sprintf("Unresolved edit at byte %d   %.64q", d.conflict[0].At, d.conflict[0].Add)
	a.text(r.x+46, r.y+28, a.fitName(&a.ui, title, r.w-60), a.fg)
	a.divider(r.x+14, r.y+42, r.w-28)
	action := "Insert"
	if d.binary() {
		action = "Overwrite"
	}
	x := r.x + 14
	for _, item := range []struct{ key, label string }{
		{"C", "Copy"}, {"I", action + " at cursor"}, {"D", "Discard"}, {"Esc", "Cancel"},
	} {
		x += a.width(&a.small, item.key) + 12
		a.keycap(x, r.y+61, item.key, a.blue)
		x = a.note(x+7, r.y+65, item.label, a.fg) + 18
	}
	a.full()
}

func (a *app) drawNotice() {
	t := a.current()
	s, id := a.notice, a.noticeIcon
	if a.naming != nil && a.naming.problem != "" {
		s, id = a.naming.problem, iconWarning
	}
	if s == "" && a.saving != nil {
		s, id = "Saving…", iconClock
	}
	if s == "" && a.copying != nil {
		s, id = "Copying…", iconClock
	}
	if t != nil && s == "" {
		if t.problem != "" && !t.missing {
			s, id = t.problem, iconWarning
		} else if t.doc != nil && len(t.doc.conflict) > 0 {
			s, id = "Unresolved edits   Ctrl+Shift+R", iconWarning
		} else if t.doc != nil && t.doc.src.ready != nil {
			s, id = "Indexing…", iconClock
		}
	}
	if s == "" {
		return
	}
	bottom := a.contentBottom()
	if a.dialog == "goto" || a.findOpen() && a.findBottom {
		bottom = a.dialogLayout().panel.y
	}
	if a.status.menu {
		bottom = min(bottom, a.indentLayout().panel.y)
	}
	if s == missingFileTitle {
		if t != nil && t.missing && t.doc != nil {
			a.missingFilePanel(t, bottom)
		}
		return
	}
	accent := a.blue
	switch id {
	case iconCheck:
		accent = a.teal
	case iconWarning:
		accent = a.red
	}
	// If there is no document to draw, show its load error in the
	// empty editor instead of duplicating it in a corner notification.
	center := t != nil && t.doc == nil && s == t.problem
	space := a.w
	if center {
		space -= a.Width
	}
	s = a.fitName(&a.ui, s, space-84)
	w := a.width(&a.ui, s) + 58
	b := box{a.w - w - 12, max(bar, bottom-54), w, 42}
	if center {
		b.x, b.y = a.Width+(space-w)/2, bar+(bottom-bar-b.h)/2
	}
	a.panel(b, 11)
	a.badge(b.x+21, b.y+21, 12, id, accent)
	a.text(b.x+42, b.y+26, s, a.fg)
}

func (a *app) render() {
	a.hasCaret, a.splitFrame = false, false
	a.w, a.h = a.win.size()
	if a.scale != a.win.pixelScale {
		a.fonts()
	}
	a.Width = clamp(a.Width, 150, max(150, a.w-300))
	a.full()
	a.fill(0, 0, a.w, a.h, a.bg)
	if a.settings != nil {
		a.settingsView()
	} else {
		a.sidebar()
		a.tabBar()
		a.codeView()
		a.drawStatus()
		a.overlay()
		if a.status.menu {
			a.drawIndentMenu()
		}
		if a.picker != nil {
			a.drawCommands()
		}
		if a.treeMenu != nil {
			a.drawTreeMenu()
		}
	}
	a.flush()
	if !a.hasCaret {
		a.blink = caretBlink{}
	}
	a.win.present()
	if !a.opened.IsZero() && a.trace {
		fmt.Fprintf(os.Stderr, "open %s %s\n", a.activeName(), time.Since(a.opened))
	}
	a.opened = time.Time{}
	a.paint = false
}
