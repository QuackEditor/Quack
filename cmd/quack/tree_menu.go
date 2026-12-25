package main

import (
	"slices"
	"strings"
)

// The file tree, editor, tabs and title bar duck share an anchored menu.
type treeMenu struct {
	git          *stageRequest
	preview      *revisionPreview
	gitOnly      bool
	discard      bool
	blame        bool
	fileTree     bool
	fileHistory  bool
	actions      []menuAction
	gitLabel     string
	logo         bool
	tab          *tab // nil on empty tab bar space
	tabs         []tabMenuAction
	doc          *document
	symbolOffset int // -1 when the editor menu has no symbol actions
	version      uint64
	item         entry // An empty path denotes blank space below the tree.
	x, y         int
	selected     int
	keyboard     bool
	remote       bool
	pressed      menuPress
}

// An action of a context menu. Pickers list the same ones without icons.
type menuAction struct {
	icon  symbol
	label string
	run   func()
	refs  []menuRef
}

// A branch, tag or commit ID inside a label, drawn as in the graph.
type menuRef struct {
	start, end      int
	color           ink
	commit, current bool
}

// The room that the backgrounds of branches and tags add to a label.
func (v menuAction) badges() (width int) {
	for _, ref := range v.refs {
		if !ref.commit {
			width += 2 * historyBadgePad
		}
	}
	return width
}

// Each %s in the label takes the short form of the next branch, tag or
// commit ID.
func (a *app) refAction(s syncSnapshot, icon symbol, label string, run func(), refs ...string) menuAction {
	v := menuAction{icon: icon, run: run}
	for i, text := range strings.Split(label, "%s") {
		if i > 0 {
			name := refs[i-1]
			color := a.graphColor(s, name)
			commit := !strings.HasPrefix(name, "refs/")
			current := name == "refs/heads/"+s.Branch
			if commit {
				name = name[:7]
			}
			for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
				name = strings.TrimPrefix(name, prefix)
			}
			v.refs = append(v.refs, menuRef{len(v.label), len(v.label) + len(name), color, commit, current})
			v.label += name
		}
		v.label += text
	}
	return v
}

// Branches and commit IDs take the color of the commit's lane. Those not
// loaded yet look like the rest of the text.
func (a *app) graphColor(s syncSnapshot, ref string) ink {
	if strings.HasPrefix(ref, "refs/tags/") {
		return a.gold
	}
	id := ref
	if strings.HasPrefix(ref, "refs/") {
		id = s.Refs[ref]
	}
	for h := a.commits(); h != nil; h = h.graph {
		for i := range h.rows {
			if h.rows[i].id == id {
				return a.laneColor(h.rows[i].lane)
			}
		}
	}
	return a.fg
}

func withoutIcons(actions []menuAction) (list []revisionAction) {
	for _, v := range actions {
		list = append(list, revisionAction{v.label, v.run})
	}
	return list
}

func (a *app) showRevisionMenu(e event, actions ...menuAction) {
	if len(actions) > 0 {
		a.treeMenu = &treeMenu{x: e.x, y: e.y, selected: -1, actions: actions}
		a.paint = true
	}
}

type treeAction struct {
	mode, label string
	icon        symbol
}

var treeActions = []treeAction{
	{"newFile", "New File", iconNewFile},
	{"newFolder", "New Folder", iconNewFolder},
	{"rename", "Rename", iconRename},
	{"copyPath", "Copy Path", iconClipboard},
	{"duplicate", "Duplicate", iconDuplicate},
	{"delete", "Delete", iconTrash},
}

// treeItems lists the file tree actions for the clicked item. Search and
// history follow the creation actions, Delete always comes last.
func (m *treeMenu) treeItems() []treeAction {
	items := slices.Clone(treeActions[:2])
	if m.item.name != "" {
		if m.item.dir {
			items = append(items, treeAction{"search", "Search in Folder", iconSearch})
		} else if m.fileHistory {
			items = append(items, treeAction{"fileHistory", "Git History", iconBranch})
		}
		for _, action := range treeActions[2:] {
			// Duplicate and Delete require a local filesystem.
			if action.mode != "delete" && (action.mode != "duplicate" || !m.remote) {
				items = append(items, action)
			}
		}
	}
	if m.fileTree {
		items = append(items, treeAction{"collapseAll", "Collapse All", iconCollapseAll})
	}
	if m.item.name != "" && !m.remote {
		items = append(items, treeActions[len(treeActions)-1])
	}
	return items
}

var logoActions = [...]treeAction{
	{"switchProject", switchProjectLabel, iconFolder},
	{"newWindow", "New Window", iconRestore},
}

type editorAction struct {
	command
	method string
	icon   symbol
}

var clipboardActions = [...]editorAction{
	{command{"Copy", "C", ctrl, existingKey}, "", iconDuplicate},
	{command{"Cut", "X", ctrl, existingKey}, "", iconCut},
	{command{"Paste", "V", ctrl, existingKey}, "", iconClipboard},
}

func editorMenuAction(i int) editorAction {
	if i < len(clipboardActions) {
		return clipboardActions[i]
	}
	return symbolActions[i-len(clipboardActions)]
}

func (a *app) openEditorMenu(x, y int) {
	d := a.doc()
	m := &treeMenu{x: x, y: y, selected: -1, doc: d, version: d.version, symbolOffset: -1}
	selection := a.selectionAt(x, y)
	at := a.at(x, y)
	if a.lspAvailable() {
		if token, _, hit := a.symbolAt(x, y); hit {
			m.symbolOffset = token.lo()
		} else if !selection.empty() {
			if token := selectedSymbol(d.root, selection, at); !token.empty() {
				m.symbolOffset = token.lo()
			}
		}
	}
	// Paste at the clicked insertion point, independently of the LSP target.
	if selection.empty() {
		d.rememberSelection()
		d.set(point(at))
		a.block = boxSelection{}
	}
	m.blame = !d.readOnly && !d.binary() && a.git.branch != "" && a.remote == nil
	a.stageEditorMenu(m)
	a.treeMenu = m
}

func (m *treeMenu) gitOffset() int {
	switch {
	case m.git == nil:
		return 0
	case m.discard:
		return 2
	}
	return 1
}
func (m *treeMenu) count() int {
	if m.gitOnly {
		return m.gitOffset()
	}
	if m.blame {
		return m.standardCount() + m.gitOffset() + 2
	}
	return m.standardCount() + m.gitOffset()
}
func (m *treeMenu) standardCount() int {
	if m.actions != nil {
		return len(m.actions)
	}
	if m.tabs != nil {
		return len(m.tabs)
	}
	if m.logo {
		return len(logoActions)
	}
	if m.doc != nil {
		if m.doc.readOnly {
			return 1
		}
		if m.symbolOffset >= 0 {
			return len(clipboardActions) + len(symbolActions)
		}
		return len(clipboardActions)
	}
	return len(m.treeItems())
}
func (m *treeMenu) action(i int) treeAction {
	if m.actions != nil {
		return treeAction{"revision", m.actions[i].label, m.actions[i].icon}
	}
	if m.git != nil && i == 0 {
		return m.git.action(m.gitLabel)
	}
	if m.discard && i == 1 {
		return treeAction{"discard", "Discard Changes", iconUndo}
	}
	i -= m.gitOffset()
	if m.tabs != nil {
		return m.tabs[i].treeAction
	}
	if m.logo {
		return logoActions[i]
	}
	if m.doc != nil {
		if m.blame && i >= m.standardCount() {
			if i == m.standardCount() {
				return treeAction{"lineBlame", "Toggle Current Line Blame", iconBranch}
			}
			return treeAction{"fileBlame", "Toggle File Blame", iconBranch}
		}
		action := editorMenuAction(i)
		return treeAction{action.method, action.name, action.icon}
	}
	return m.treeItems()[i]
}

func (m *treeMenu) disabled(i int) bool {
	return m.tabs != nil && m.tabs[i].disabled
}

type treeMenuLayout struct {
	panel box
	rows  []box
}

// Prefer below and to the right. Flip each axis independently when the
// menu fits on the other side of the pointer.
func menuOrigin(at, size, start, end int) int {
	const gap = 2
	if at+gap+size > end && at-gap-size >= start {
		return at - gap - size
	}
	return clamp(at+gap, start, end-size)
}

func (a *app) treeMenuLayout() treeMenuLayout {
	topBar := a.barHeight()
	m := a.treeMenu
	gaps := 12
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			gaps += 9
		}
	}
	rowH := min(30, (a.h-topBar-gaps-6)/m.count())
	h := m.count()*rowH + gaps
	width := 200
	if m.blame || m.actions != nil || m.tabs != nil || m.doc != nil && m.symbolOffset >= 0 {
		width = 288
	}
	// Grow to show every label and shortcut in full. Only the window limits it.
	for i := 0; i < m.count(); i++ {
		row := 58 + a.width(&a.ui, m.action(i).label)
		if m.actions != nil {
			row += m.actions[i].badges()
		}
		if key := a.menuShortcut(i); key != "" {
			row += a.width(&a.small, key) + 20
		}
		width = max(width, row)
	}
	width = min(width, a.w-12)
	b := box{menuOrigin(m.x, width, 6, a.w-6), menuOrigin(m.y, h, topBar, a.h-6), width, h}
	l := treeMenuLayout{panel: b, rows: make([]box, m.count())}
	y := b.y + 6
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			y += 9
		}
		l.rows[i] = box{b.x + 6, y, b.w - 12, rowH}
		y += rowH
	}
	return l
}

func (m *treeMenu) divider(i int) bool {
	if n := m.gitOffset(); n > 0 {
		if i <= n {
			return i == n
		}
		i -= n
	}
	if m.tabs != nil {
		return i > 0 && (m.tabs[i].mode == "closeTab" || m.tabs[i].mode == "reopenTab")
	}
	if m.doc != nil {
		return m.blame && i == m.standardCount() || m.symbolOffset >= 0 && (i == len(clipboardActions) || i == m.standardCount()-1)
	}
	mode := m.action(i + m.gitOffset()).mode
	return i == 2 || mode == "delete" || mode == "collapseAll"
}

func (a *app) menuShortcut(i int) string {
	m, mode := a.treeMenu, a.treeMenu.action(i).mode
	var key string
	if m.tabs != nil {
		key = m.tabs[i].shortcut
	} else if m.doc != nil && mode != "git" && i-m.gitOffset() < m.standardCount() {
		key = editorMenuAction(i - m.gitOffset()).shortcut()
	} else if mode == "rename" {
		key = "F2"
	}
	return profileShortcut(a.prefs.KeyboardMode, key)
}

func (a *app) drawTreeMenu() {
	m, l := a.treeMenu, a.treeMenuLayout()
	a.full()
	a.panel(l.panel, 10)
	for i, r := range l.rows {
		if r.w == 0 {
			break
		}
		action := m.action(i)
		fg, glyph, accent, hint := a.fg, a.dim, a.blue, a.dim
		if action.mode == "delete" {
			fg, glyph, accent = a.red, a.red, a.red
		}
		if m.disabled(i) {
			fg, glyph, hint = a.muted, a.muted, a.muted
		} else if i == m.selected {
			a.menuHighlight(r, accent, m.keyboard, int(m.pressed) == i+1)
			glyph = accent
		}
		if m.divider(i) {
			a.divider(r.x+6, r.y-5, r.w-12)
		}
		width := r.w - 46
		if key := a.menuShortcut(i); key != "" {
			width -= a.keycap(r.x+r.w-9, r.y+r.h/2, key, hint) + 8
		}
		a.icon(action.icon, r.x+18, r.y+r.h/2, glyph)
		x, y := r.x+37, r.y+r.h/2+5
		if m.actions == nil || a.width(&a.ui, action.label)+m.actions[i].badges() > width {
			a.label(&a.ui, x, y, a.fitName(&a.ui, action.label, width), fg)
			continue
		}
		at, shift := 0, 0
		part := func(end int, color ink) {
			a.label(&a.ui, x+shift+a.width(&a.ui, action.label[:at]), y, action.label[at:end], color)
			at = end
		}
		for _, ref := range m.actions[i].refs {
			part(ref.start, fg)
			if ref.commit {
				part(ref.end, ref.color)
				continue
			}
			w := a.width(&a.ui, action.label[ref.start:ref.end]) + 2*historyBadgePad
			a.historyBadge(x+shift+a.width(&a.ui, action.label[:ref.start]), r.y+r.h/2, w, 20, a.bg.mix(a.fg, 5), ref.color, ref.current)
			shift += historyBadgePad
			part(ref.end, ref.color)
			shift += historyBadgePad
		}
		part(len(action.label), fg)
	}
}

func (a *app) chooseTreeAction(i int) {
	m := a.treeMenu
	a.treeMenu, a.paint = nil, true
	if i < 0 || i >= m.count() || m.disabled(i) {
		return
	}
	if m.actions != nil {
		m.actions[i].run()
		return
	}
	if m.git != nil && i == 0 {
		if m.preview != nil && !a.liveComparison(m.preview) || m.doc != nil && (m.doc != a.doc() || m.doc.version != m.version) {
			a.message(errChangeMoved.Error())
			return
		}
		a.startStage(m.git)
		return
	}
	if m.discard && i == 1 {
		a.discardChanges(m.item)
		return
	}
	if m.tabs != nil {
		a.chooseTabAction(m.tab, m.tabs[i].mode)
		return
	}
	if m.doc != nil {
		if a.doc() != m.doc || m.doc.version != m.version {
			return
		}
		if m.blame && i-m.gitOffset() >= m.standardCount() {
			id := toggleLineBlame
			if i-m.gitOffset() > m.standardCount() {
				id = toggleFileBlame
			}
			a.runCommand(command{id: id})
			return
		}
		action := editorMenuAction(i - m.gitOffset())
		if action.id == existingKey {
			a.runCommand(action.command)
		} else {
			a.askLSPAt(action.id, m.symbolOffset)
		}
		return
	}
	switch mode := m.action(i).mode; mode {
	case "fileHistory":
		a.clearSearch()
		a.closeGitView()
		a.focus = "tree"
		a.loadHistory(m.item.name)
	case "switchProject":
		a.runCommand(command{id: switchProject})
	case "newWindow":
		a.runCommand(command{id: openNewWindow})
	case "copyPath":
		a.copyEntryPath(m.item.name)
	case "collapseAll":
		a.collapseTree()
	case "search":
		a.clearSearch()
		a.closeGitView()
		a.setSearchFolder(m.item.name)
		a.focus = "search"
	case "delete":
		a.promptTrash(m.item)
	default:
		item := m.item
		if item.name == "" && a.options.Folder != "" {
			item = entry{name: a.options.Folder, dir: true}
		}
		a.beginNaming(mode, item)
	}
}

func (a *app) treeMenuKey(e event) {
	m := a.treeMenu
	m.keyboard, m.pressed = true, 0
	if m.tabs != nil && e.ctrl && !e.alt {
		c := command{key: e.key, mod: ctrl}
		if e.shift {
			c.mod |= shift
		}
		key := c.shortcut()
		for i, action := range m.tabs {
			if !action.disabled && profileShortcut(a.prefs.KeyboardMode, action.shortcut) == key {
				a.chooseTreeAction(i)
				return
			}
		}
	}
	if m.doc != nil && e.ctrl && !e.alt && !e.shift {
		for i, action := range clipboardActions {
			if e.key == action.key && profileShortcut(a.prefs.KeyboardMode, action.shortcut()) != "" {
				a.chooseTreeAction(i + m.gitOffset())
				return
			}
		}
	}
	switch e.key {
	case "Escape":
		a.treeMenu = nil
	case "Up", "Down":
		step := 1
		if e.key == "Up" {
			step = -1
			m.selected = max(0, m.selected)
		}
		from := m.selected
		m.selected = -1
		for i := 0; i < m.count(); i++ {
			from = (from + step + m.count()) % m.count()
			if !m.disabled(from) {
				m.selected = from
				break
			}
		}
	case "Return", "Keypad Enter":
		if m.selected >= 0 {
			a.chooseTreeAction(m.selected)
		}
	case "F2":
		if m.item.name != "" {
			i := m.count() - 1
			for i >= 0 && m.action(i).mode != "rename" {
				i--
			}
			a.chooseTreeAction(i)
		} else if m.doc != nil && m.symbolOffset >= 0 {
			a.chooseTreeAction(m.standardCount() + m.gitOffset() - 1)
		}
	}
	a.paint = true
}

func (a *app) treeMenuMouse(e event) {
	a.mx, a.my = e.x, e.y
	l := a.treeMenuLayout()
	// In a small window the symbol menu can cover the click on both axes.
	// Keep that point outside for both hover and dismissal.
	inside := l.panel.has(e.x, e.y) && (e.x != a.treeMenu.x || e.y != a.treeMenu.y)
	hit := -1
	if inside {
		for i, r := range l.rows {
			if r.has(e.x, e.y) && !a.treeMenu.disabled(i) {
				hit = i
				break
			}
		}
	}
	switch e.kind {
	case evMouse:
		if a.win != nil {
			a.win.pointer(cursorArrow)
		}
		if a.treeMenu.selected != hit || a.treeMenu.keyboard {
			a.treeMenu.keyboard = false
			a.treeMenu.selected, a.paint = hit, true
		}
	case evDown, evUp:
		a.paint = true
		if e.kind == evDown && !inside {
			a.treeMenu = nil
		} else if a.treeMenu.pressed.clicked(e, hit+1) {
			a.chooseTreeAction(hit)
		}
	}
}
