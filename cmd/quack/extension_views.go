package main

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// A view of an extension takes the place of the file tree. Its rows arrive
// whenever the extension has them, and the old ones stay until then.
type extensionView struct {
	extension, id, title string
	ext                  *installedExtension // nil until the scan has found it
	iconSource           string              // cache key for an optional packaged toolbar image
	buttons              []extbridge.ViewButton
	collapsed            map[string]bool
	top                  viewNode
	rows                 []viewRow
	expanded             map[string]bool // by item
	selected             string
	at                   int // of the selected item in rows
	row                  position
	due                  time.Time // when a restored view loads
	loadedAt             time.Time
	refreshAt            time.Time
	opening              uint64 // the run that opens an item
}

type viewNode struct {
	extbridge.Item
	children []*viewNode
	loaded   bool
	load     uint64 // the call that lists the children
	again    bool   // list them once more after that
	problem  string
}

// A row holds an item, or only a note about its parent.
type viewRow struct {
	node  *viewNode
	depth int
	note  string
	bad   bool
}

type viewLoad struct {
	view *extensionView
	node *viewNode
	at   int // depth of the children
}

type savedExtensionView struct {
	Extension, View, Title string
	Expanded               []string `json:",omitempty"`
	Selected               string   `json:",omitempty"`
	Row                    position `json:",omitempty"`
}

const (
	extensionFocus = "extension"
	viewRows       = -4 // marks the view among the sidebar panes
	viewDepth      = 10
	maxViewRows    = 10000
	viewRefresh    = 250 * time.Millisecond
	viewFocus      = time.Minute // between two refreshes for the window's focus
	viewQuiet      = time.Second // without input, before a restored view loads
)

var viewIcons = map[string]symbol{
	"flask": iconFlask, "play": iconPlay, "file-play": iconFilePlay, "cursor": iconTextCursor, "output": iconOutput, "trash": iconTrash, "refresh": iconReset,
	"branch": iconBranch, "check": iconCheck, "clock": iconClock, "close": iconClose, "commit": iconCommit, "dot": iconDot,
	"download": iconDownload, "file": iconFile, "folder": iconFolder, "info": iconInfo, "merge": iconMerge, "pencil": iconPencil,
	"plus": iconPlus, "search": iconSearch, "tag": iconTag, "upload": iconUpload, "warning": iconWarning,
}

func (a *app) viewInk(color string) ink {
	switch color {
	case "blue":
		return a.blue
	case "green":
		return a.gitNew
	case "purple":
		return a.purple
	case "red":
		return a.red
	case "yellow":
		return a.gold
	}
	return a.dim
}

// Extension views share the sidebar with the branch panel wherever the file tree would.
func (a *app) viewShown() bool {
	return a.extensions.view != nil && a.settings == nil && a.gitView == nil && a.history == nil && !a.rebaseShown() && !a.conflictsShown() && a.sidebarResults() == nil
}

func (a *app) openExtensionView(ext *installedExtension, id string) {
	if a.rebase != nil {
		a.showRebase()
		a.message("Start or cancel this rebase first")
		return
	}
	a.closeGitView()
	a.clearSearch()
	if a.history != nil {
		a.closeHistory()
	}
	a.stopScroll()
	a.focus, a.paint = extensionFocus, true
	v := a.extensions.view
	if v == nil || v.extension != ext.ID || v.id != id {
		a.closeExtensionView()
		v = &extensionView{extension: ext.ID, id: id, title: ext.Views[id].Title, expanded: make(map[string]bool)}
		a.extensions.view = v
		a.focus = extensionFocus
		a.checkpointSoon()
	}
	v.ext, v.due = ext, time.Time{}
	a.loadView(v, &v.top, 0)
}

func (a *app) closeExtensionView() {
	v := a.extensions.view
	if v == nil {
		return
	}
	if c := a.extensions.client; c != nil && c.query != nil && c.query.view == v {
		c.query.cancel()
	}
	a.cancelOpening(v)
	for id, l := range a.extensions.loads {
		if l.view == v {
			a.cancelExtension(id)
			delete(a.extensions.loads, id)
		}
	}
	a.extensions.view, a.paint = nil, true
	a.stopScroll()
	if a.focus == extensionFocus {
		a.focus = "tree"
	}
	a.checkpointSoon()
}

func (a *app) cancelExtension(id uint64) {
	if c := a.extensions.client; c != nil && c.query != nil && c.query.run == id {
		c.query.cancel()
	}
	if c := a.extensions.client; c != nil && !c.send(extbridge.Message{ID: id, Kind: extbridge.Cancel}) {
		a.stopExtensions() // it no longer reads
	}
}

func (a *app) cancelOpening(v *extensionView) {
	if id := v.opening; id != 0 && a.extensions.runs[id] != nil {
		a.cancelExtension(id)
		delete(a.extensions.runs, id) // whatever it still asks for comes too late
	}
	v.opening = 0
}

func (a *app) loadView(v *extensionView, n *viewNode, depth int) {
	if depth == 0 {
		defer v.layout()
	}
	a.paint = true
	if v.ext == nil {
		return
	}
	if n.load != 0 {
		n.again = true
		return
	}
	n.problem = ""
	id, err := a.callExtension(v.ext, extbridge.ListItems, extbridge.Run{View: v.id, Item: n.ID})
	if err != nil {
		n.problem = err.Error()
		return
	}
	n.load, n.again = id, false
	if n == &v.top {
		v.loadedAt = time.Now()
	}
	a.extensions.loads[id] = viewLoad{v, n, depth}
}

func (a *app) finishView(l viewLoad, items []extbridge.Item, err *extbridge.Error) {
	v, n := l.view, l.node
	n.load = 0
	a.paint = true
	if v != a.extensions.view {
		return
	}
	if err != nil {
		if err.Code != extbridge.Cancelled {
			first, _, _ := strings.Cut(err.Message, "\n")
			n.problem = extensionText(first, 200)
		}
		v.layout()
		return
	}
	// Keep what is known about items that stay, such as their children.
	old := make(map[string]*viewNode, len(n.children))
	for _, c := range n.children {
		old[c.ID] = c
	}
	n.children, n.loaded = make([]*viewNode, len(items)), true
	suggested := false
	for i, item := range items {
		c := old[item.ID]
		if c == nil {
			c = new(viewNode)
		}
		// Open at most one suggested branch per reply, so a provider
		// can't fan out into thousands of calls just by showing a view.
		if item.Expandable && item.Expanded && v.ext != nil && v.ext.API >= 11 && !v.collapsed[item.ID] && !suggested && len(v.expanded) < 1000 {
			v.expanded[item.ID] = true
			suggested = true
		}
		item.OpenOnClick = item.OpenOnClick && v.ext != nil && v.ext.API >= 13
		c.Item = item
		n.children[i] = c
	}
	for _, c := range n.children {
		if c.Expandable && v.expanded[c.ID] && l.at < viewDepth {
			a.loadView(v, c, l.at+1)
		}
	}
	if n.again {
		n.again = false
		a.loadView(v, n, l.at)
	}
	v.layout()
}

// List the visible rows again and find the selected one.
func (v *extensionView) layout() {
	v.rows = v.rows[:0]
	var add func(n *viewNode, depth int)
	add = func(n *viewNode, depth int) {
		if n.problem != "" {
			v.rows = append(v.rows, viewRow{depth: depth, note: n.problem, bad: true})
		}
		switch {
		case len(n.children) > 0:
		case n.load != 0:
			v.rows = append(v.rows, viewRow{depth: depth, note: "Loading…"})
		case n.loaded:
			v.rows = append(v.rows, viewRow{depth: depth, note: "Nothing here"})
		}
		for _, c := range n.children {
			if len(v.rows) >= maxViewRows {
				return
			}
			v.rows = append(v.rows, viewRow{node: c, depth: depth})
			if c.Expandable && v.expanded[c.ID] && depth < viewDepth {
				add(c, depth+1)
			}
		}
	}
	if v.ext == nil || !v.due.IsZero() {
		v.rows = append(v.rows, viewRow{note: "Loading…"})
	} else {
		add(&v.top, 0)
	}
	at := slices.IndexFunc(v.rows, func(r viewRow) bool { return r.node != nil && r.node.ID == v.selected })
	if at < 0 {
		at = clamp(v.at, 0, max(0, len(v.rows)-1))
	}
	v.at = at
}

func (a *app) refreshView(v *extensionView) {
	if v.ext == nil {
		return
	}
	v.due, v.refreshAt = time.Time{}, time.Time{}
	a.loadView(v, &v.top, 0) // expanded items follow
}

// An extension can ask for this from its own list of items, so slow it down.
func (a *app) refreshSoon(ext, id string) {
	if v := a.extensions.view; v != nil && v.extension == ext && v.id == id && v.refreshAt.IsZero() && v.due.IsZero() {
		v.refreshAt = v.loadedAt.Add(viewRefresh)
	}
}

// The user may have changed something in the browser. This never starts a host.
func (a *app) focusView(now time.Time) {
	v, c := a.extensions.view, a.extensions.client
	if c == nil || c.ctx.Err() != nil || !a.viewShown() || v.ext == nil || !v.ext.Views[v.id].RefreshOnFocus || now.Sub(v.loadedAt) < viewFocus {
		return
	}
	v.refreshAt = now
}

func (a *app) pollView(now time.Time) {
	v := a.extensions.view
	if v == nil || v.ext == nil {
		return
	}
	if !v.refreshAt.IsZero() && !now.Before(v.refreshAt) || !v.due.IsZero() && !now.Before(a.viewDue(v)) {
		a.refreshView(v)
	}
}

func (a *app) viewDue(v *extensionView) time.Time {
	if quiet := a.extensions.input.Add(viewQuiet); quiet.After(v.due) {
		return quiet
	}
	return v.due
}

// The view of the last time shows its place at once. It loads when the
// extension is known and the user pauses.
func (a *app) restoreExtensionView(s *savedExtensionView) {
	if s == nil || !a.desktopExtensions() {
		return
	}
	v := &extensionView{extension: s.Extension, id: s.View, title: extensionText(s.Title, 40), selected: s.Selected, row: s.Row, expanded: make(map[string]bool)}
	for _, id := range s.Expanded {
		v.expanded[id] = true
	}
	v.layout()
	a.extensions.view = v
}

func (v *extensionView) save() *savedExtensionView {
	s := &savedExtensionView{Extension: v.extension, View: v.id, Title: v.title, Selected: v.selected, Row: v.row}
	for id := range v.expanded {
		s.Expanded = append(s.Expanded, id)
	}
	slices.Sort(s.Expanded)
	s.Expanded = s.Expanded[:min(len(s.Expanded), 1000)]
	return s
}

// The installed extensions have changed.
func (a *app) resolveView(installed []*installedExtension) {
	v := a.extensions.view
	if v == nil {
		return
	}
	for _, x := range installed {
		if view, ok := x.Views[v.id]; ok && x.ID == v.extension && a.extensionAllowed(x) {
			restored := v.ext == nil
			v.ext, v.title, v.iconSource = x, view.Title, ""
			if restored {
				v.due = time.Now().Add(viewQuiet)
			} else {
				a.refreshView(v)
			}
			v.layout()
			a.paint = true
			return
		}
	}
	a.closeExtensionView()
}

// The host ended, so nothing arrives anymore.
func (a *app) stopView(why string) {
	v := a.extensions.view
	if v == nil {
		return
	}
	v.opening = 0
	loading := false
	var clear func(n *viewNode)
	clear = func(n *viewNode) {
		loading = loading || n.load != 0
		n.load, n.again = 0, false
		for _, c := range n.children {
			clear(c)
		}
	}
	clear(&v.top)
	if loading && why != "" {
		v.top.problem = why
	}
	v.layout()
	a.paint = true
}

func (a *app) selectView(v *extensionView, i int) {
	i = clamp(i, 0, max(0, len(v.rows)-1))
	if i >= len(v.rows) {
		return
	}
	v.at, v.selected = i, ""
	if n := v.rows[i].node; n != nil {
		v.selected = n.ID
	}
	a.paint = true
	a.revealRow(a.viewPane().scrollList, i, 0)
}

func (v *extensionView) collapse(id string) {
	if v.collapsed == nil {
		v.collapsed = make(map[string]bool)
	}
	if len(v.collapsed) < maxViewRows {
		v.collapsed[id] = true
	}
	delete(v.expanded, id)
}

func (a *app) expandView(v *extensionView, i int, open bool) {
	r := v.rows[i]
	if r.node == nil || !r.node.Expandable || r.depth >= viewDepth {
		return
	}
	if open {
		delete(v.collapsed, r.node.ID)
		v.expanded[r.node.ID] = true
	} else {
		v.collapse(r.node.ID)
	}
	if open && !r.node.loaded && r.node.load == 0 {
		a.loadView(v, r.node, r.depth+1)
	}
	v.layout()
	a.paint = true
	a.checkpointSoon()
}

func (a *app) openViewRow(v *extensionView, i int) {
	if i < 0 || i >= len(v.rows) || v.ext == nil {
		return
	}
	n := v.rows[i].node
	switch {
	case n == nil:
		if v.rows[i].bad {
			a.refreshView(v)
		}
	case n.Expandable && !n.OpenOnClick:
		a.expandView(v, i, !v.expanded[n.ID])
	default:
		a.cancelOpening(v)
		v.opening = a.launchExtension(v.ext, n.Label, extbridge.OpenItem, extbridge.Run{View: v.id, Item: n.ID})
	}
}

func (a *app) viewMenu(v *extensionView, i int, e event) {
	if i < 0 || i >= len(v.rows) || v.rows[i].node == nil || v.ext == nil {
		return
	}
	n := v.rows[i].node
	item, ext, view := n.ID, v.ext, v.id
	var list []menuAction
	for _, m := range n.Menu {
		list = append(list, choice(iconRight, m.Label, func() {
			a.launchExtension(ext, m.Label, extbridge.RunAction, extbridge.Run{View: view, Item: item, Action: m.ID})
		}))
	}
	a.showRevisionMenu(e, list...)
}

type viewLayout struct {
	area, refresh, close, tools box
	shown                       int
	stop                        *extensionRun
	list                        scrollList
}

func (a *app) viewLayout() viewLayout {
	v, row := a.extensions.view, a.searchRow()
	top, bottom := row.y+row.h+a.searchFilters().h, a.contentBottom()-a.graphPanelHeight()
	l := viewLayout{area: box{0, top, a.Width, bottom - top}}
	l.close = panelClose(box{0, top, l.area.w, gitHeaderHeight})
	l.refresh = l.close
	l.refresh.x -= l.refresh.w
	if n := len(v.buttons); n > 0 {
		// The overflow menu also owns Refresh, leaving room for the title.
		l.refresh.x, l.refresh.w = l.close.x, 0
		slots := min(n+1, max(1, (l.refresh.x-106)/panelHeaderHeight))
		if v.buttons[0].Icon == "play" {
			// Keep Play/Stop reachable even in the narrowest sidebar.
			slots = max(2, slots)
			var newest uint64
			for id, r := range a.extensions.runs {
				if id > newest && r.programStarted && r.view != nil && r.ext == v.ext && r.view.id == v.id {
					newest, l.stop = id, r
				}
			}
		}
		l.shown = slots - 1
		l.tools = box{l.refresh.x - panelHeaderHeight*slots, top, panelHeaderHeight * slots, gitHeaderHeight}
	}
	l.list = scrollList{pos: &v.row, stride: a.sidebarStride(), header: top, inset: gitHeaderHeight, pad: treePad, height: max(0, bottom-top-gitHeaderHeight), count: len(v.rows), motion: &a.sideMotion}
	return l
}

func (a *app) viewPane() sidebarPane { return sidebarPane{a.viewLayout().list, viewRows} }

func (a *app) overView(x, y int) bool {
	if !a.viewShown() {
		return false
	}
	l := a.viewLayout()
	if l.tools.has(x, y) {
		_, _, _, disabled := a.extensions.view.tool(l, (x-l.tools.x)/panelHeaderHeight)
		return !disabled
	}
	return a.sidebarRow(sidebarPane{l.list, viewRows}, x, y) >= 0 || l.close.has(x, y) || l.refresh.has(x, y)
}

func (a *app) pressView(e event) bool {
	if !a.viewShown() {
		return false
	}
	l, v := a.viewLayout(), a.extensions.view
	if !l.area.has(e.x, e.y) || a.sidebarTrack(l.list).has(e.x, e.y) {
		return false // the sidebar's scrollbars share their code
	}
	a.paint = true
	i := a.sidebarRow(sidebarPane{l.list, viewRows}, e.x, e.y)
	switch {
	case e.button == 1 && l.tools.has(e.x, e.y):
		a.pressViewTool(v, l, e)
	case e.button == 1 && l.close.has(e.x, e.y):
		a.closeExtensionView()
	case e.button == 1 && l.refresh.has(e.x, e.y):
		a.refreshView(v)
	case i < 0:
		a.focus = extensionFocus
	default:
		a.focus = extensionFocus
		a.selectView(v, i)
		if e.button == 3 {
			a.viewMenu(v, i, e)
		} else if e.button == 1 {
			// Toggle on every press, but launch actions only once per click sequence.
			r := v.rows[i]
			if n := r.node; n != nil && n.Expandable && (!n.OpenOnClick || e.x < r.contentX()) {
				a.expandView(v, i, !v.expanded[n.ID])
			} else if e.clicks < 2 {
				a.openViewRow(v, i)
			}
		}
	}
	return true
}

func (a *app) viewKey(e event) bool {
	if a.focus == "tree" && a.viewShown() && a.treeMenu == nil && a.naming == nil {
		a.focus = extensionFocus // what covered it is gone
	}
	if a.focus != extensionFocus {
		return false
	}
	if !a.viewShown() {
		a.focus = "code" // something covers it
		return false
	}
	v, s := a.extensions.view, a.viewPane().scrollList
	if e.ctrl || e.alt {
		if e.ctrl && !e.alt && !e.shift && e.key == "R" {
			a.refreshView(v)
			return true
		}
		return false
	}
	a.paint = true
	switch e.key {
	case "Escape":
		if a.page() != nil {
			a.closePage()
		} else {
			a.closeExtensionView()
		}
	case "Up":
		a.selectView(v, v.at-1)
	case "Down":
		a.selectView(v, v.at+1)
	case "PageUp", "PageDown":
		a.selectView(v, v.at+e.pageDirection()*s.pageStep())
	case "Home":
		a.selectView(v, 0)
	case "End":
		a.selectView(v, len(v.rows)-1)
	case "Right", "Left":
		if v.at >= len(v.rows) {
			break
		}
		r := v.rows[v.at]
		if open := r.node != nil && r.node.Expandable && v.expanded[r.node.ID]; open != (e.key == "Right") && r.node != nil && r.node.Expandable {
			a.expandView(v, v.at, !open)
		} else if e.key == "Left" {
			for i := v.at - 1; i >= 0; i-- {
				if v.rows[i].depth < r.depth {
					a.selectView(v, i)
					break
				}
			}
		}
	case "Return", "Keypad Enter":
		if !e.repeat && e.shift {
			a.viewMenu(v, v.at, event{x: 12, y: s.origin() + (v.at+1)*s.stride})
		} else if !e.repeat {
			a.openViewRow(v, v.at)
		}
	case "Tab":
		if a.graphPanelOpen() {
			a.focus = "graph"
		} else {
			a.focus = "code"
		}
	default:
		// Leave function keys to commands. Everything else would edit the file.
		return len(e.key) < 2 || e.key[0] != 'F'
	}
	return true
}

func (a *app) drawViewIcon(v *extensionView, x, y int) {
	var name string
	if v.ext != nil {
		name = v.ext.Views[v.id].Icon
	}
	a.drawExtensionGlyph(v.ext, name, &v.iconSource, x, y, a.blue)
}

func (a *app) drawPageTabIcon(p *extensionPage, x, y int, color ink) {
	ext := p.owner
	var name string
	if p.web != nil && p.web.extension != nil {
		w := p.web.extension
		ext = w.owner
		name = ext.WebViews[w.name].Icon
	}
	if name == "" && ext != nil {
		name = ext.Icon
	}
	a.drawExtensionGlyph(ext, name, &p.iconSource, x, y, color)
}

// Sidebar headings and tabs share packaged artwork at the same display scale.
// Never consult the online catalog while drawing editor chrome.
func (a *app) drawExtensionGlyph(ext *installedExtension, name string, source *string, x, y int, color ink) {
	if id, ok := viewIcons[name]; ok {
		a.icon(id, x, y, color)
		return
	}
	if name != "" {
		dir := ext.dir
		if *source == "" {
			*source = filepath.Join(dir, name) + "\x00" + ext.source.Commit
		}
		c := &a.extensions.catalog
		c.initImages()
		key := registryImageKey{*source, a.px(18)}
		tiles := c.imageTiles(key, func(context.Context) []*image.NRGBA {
			return extensionTiles(readExtensionIcon(dir, name), key.size)
		})
		if len(tiles) != 0 {
			a.drawImageTiles(box{x - 9, y - 9, 18, 18}, key, tiles)
			return
		}
	}
	a.icon(iconExtension, x, y, color)
}

func (a *app) drawView() {
	v, l := a.extensions.view, a.viewLayout()
	hover := a.rowHover()
	a.clip = l.area
	a.fillBox(l.area, a.pane)
	h := a.beginPanelHeader(l.area)
	mid := h.mid
	a.drawViewIcon(v, 19, mid)
	a.note(34, mid+4, a.fitName(&a.small, v.title, max(0, l.refresh.x-l.tools.w-40)), a.fg)
	if l.refresh.w > 0 {
		a.toolIcon(l.refresh, iconReset, hover && l.refresh.has(a.mx, a.my), v.top.load != 0 && len(v.top.children) > 0)
	}
	a.drawViewTools(v, l)
	h.finishWithClose()

	a.drawSidebarRows(sidebarPane{l.list, viewRows}, hover, a.drawViewRow)
	a.full()
}

func (r viewRow) contentX() int { return 30 + 14*r.depth }

func (a *app) drawViewRow(i, y, h int, over bool) {
	v := a.extensions.view
	r, mid := v.rows[i], y+h/2
	if i == v.at && (r.node != nil || r.bad) {
		a.fill(0, y, a.Width, h, a.active)
		if a.focus == extensionFocus {
			a.fill(0, y, 2, h, a.blue)
		}
	} else if over && (r.node != nil || r.bad) {
		a.fill(0, y, a.Width, h, a.hover)
	}
	x, right := r.contentX()-15, a.clip.x+a.clip.w-10
	if r.node == nil {
		tint := a.dim
		if r.bad {
			a.badge(x+6, mid, 7, iconWarning, a.red)
			x, tint = x+18, a.red
		}
		a.note(x, mid+4, a.fitName(&a.small, r.note, right-x), tint)
		return
	}
	n := r.node
	if n.Expandable {
		a.icon(foldIcon(v.expanded[n.ID]), x, mid, a.dim)
	}
	x += 15
	if icon, ok := viewIcons[n.Icon]; ok {
		a.icon(icon, x+3, mid, a.viewInk(n.Color))
		x += 18
	}
	// The label matters more, so a long note gives way.
	if w := a.width(&a.small, n.Note); n.Note != "" && w < (right-x)/2 {
		right -= w
		a.note(right, mid+4, n.Note, a.dim)
		right -= 8
	}
	a.label(&a.files, x, mid+a.fileBaseline, a.fitName(&a.files, n.Label, max(0, right-x)), a.fg)
}

// Check the rows in the reader and shorten their texts to one line.
func extensionItems(list []extbridge.Item) ([]extbridge.Item, *extbridge.Error) {
	if len(list) > maxExtensionChoices {
		return nil, extbridge.Errorf(extbridge.TooLarge, "A list can have at most 1,000 items")
	}
	seen := make(map[string]bool, len(list))
	for i := range list {
		v := &list[i]
		if v.ID == "" || len(v.ID) > 800 || seen[v.ID] || len(v.Menu) > 20 {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, fmt.Sprintf("Item %d is not valid", i+1))
		}
		seen[v.ID] = true
		v.Label, v.Note = extensionText(v.Label, 300), extensionText(v.Note, 40)
		for j := range v.Menu {
			v.Menu[j].Label = extensionText(v.Menu[j].Label, 60)
		}
	}
	return list, nil
}

func (v *extensionView) setButtons(list []extbridge.ViewButton) {
	v.buttons = nil
	if v.ext == nil || v.ext.API < 11 {
		return
	}
	for _, b := range list {
		cmd, ok := v.ext.Commands[b.Command]
		if _, known := viewIcons[b.Icon]; !known || !ok {
			continue
		}
		b.Tooltip = extensionText(b.Tooltip, 60)
		if b.Tooltip == "" {
			b.Tooltip = cmd.Title
		}
		v.buttons = append(v.buttons, b)
	}
}

func (a *app) pressViewTool(v *extensionView, l viewLayout, e event) {
	index := (e.x - l.tools.x) / panelHeaderHeight
	if r := l.stop; index == 0 && r != nil {
		// Cancel this run's programs, including later jobs in a batch.
		// Keep its context alive to report cancellation and refresh the view.
		if !r.stopPrograms && !r.cancelled {
			r.stopPrograms = true
			a.extensions.programs.stop(func(p *extensionProgram) bool { return p.run == r })
		}
		return
	}
	var actions []menuAction
	buttons := v.buttons[l.shown:]
	if index < l.shown {
		buttons = v.buttons[index : index+1]
	}
	for _, b := range buttons {
		if b.Disabled {
			continue
		}
		for _, cmd := range a.extensions.commands {
			if cmd.ext == v.ext && !cmd.view && cmd.id == b.Command {
				if index < l.shown {
					a.startExtension(cmd)
					return
				}
				actions = append(actions, choice(viewButtonIcon(b.Icon), b.Tooltip, func() { a.startExtension(cmd) }))
				break
			}
		}
	}
	if index < l.shown {
		return
	}
	if len(v.expanded) > 0 {
		actions = append(actions, choice(iconCollapseAll, "Collapse all", func() {
			for id := range v.expanded {
				v.collapse(id)
			}
			v.layout()
			a.checkpointSoon()
			a.paint = true
		}))
	}
	actions = append(actions, choice(iconReset, "Refresh list", func() { a.refreshView(v) }))
	a.showRevisionMenu(e, actions...)
}

func (a *app) drawViewTools(v *extensionView, l viewLayout) {
	for i := 0; i < l.tools.w/panelHeaderHeight; i++ {
		b, icon, _, disabled := v.tool(l, i)
		if disabled {
			a.iconIn(b, icon, a.dim.opacity(115))
		} else if icon == iconStop {
			a.toolFace(b, a.overTool(b), false)
			a.iconIn(b, icon, a.red)
		} else if icon == iconPlay {
			a.toolFace(b, a.overTool(b), false)
			a.iconIn(b, icon, a.gitNew)
		} else {
			a.toolIcon(b, icon, a.overTool(b), false)
		}
	}
}

// Toolbar warnings need their own outline, unlike the mark inside a badge.
func viewButtonIcon(name string) symbol {
	if name == "warning" {
		return iconAlertTriangle
	}
	return viewIcons[name]
}

func (v *extensionView) tool(l viewLayout, i int) (box, symbol, string, bool) {
	b := box{l.tools.x + i*panelHeaderHeight, l.tools.y, panelHeaderHeight, l.tools.h}
	if r := l.stop; i == 0 && r != nil {
		if r.stopPrograms || r.cancelled {
			return b, iconStop, "Stopping…", true
		}
		return b, iconStop, "Stop " + r.name, false
	}
	if i >= l.shown {
		return b, iconMore, "More actions", false
	}
	t := v.buttons[i]
	return b, viewButtonIcon(t.Icon), t.Tooltip, t.Disabled
}
func (a *app) extensionToolHint() (box, string) {
	if a.session == nil || !a.focused || a.drag != "" || a.popupOpen() || a.confirming() {
		return box{}, ""
	}
	if a.viewShown() && a.mx < a.Width {
		l := a.viewLayout()
		if l.tools.has(a.mx, a.my) {
			b, _, label, _ := a.extensions.view.tool(l, (a.mx-l.tools.x)/panelHeaderHeight)
			return b, label
		}
		if l.refresh.has(a.mx, a.my) {
			return l.refresh, "Refresh list"
		}
	}
	if a.panelToolsAt(a.mx, a.my) {
		t := a.panelTools()
		switch {
		case t.clear.has(a.mx, a.my):
			return t.clear, "Clear output"
		case t.copy.has(a.mx, a.my):
			return t.copy, "Copy all"
		case t.prev.has(a.mx, a.my):
			return t.prev, "Previous output channel"
		case t.next.has(a.mx, a.my):
			return t.next, "Next output channel"
		case t.pick.has(a.mx, a.my):
			return t.pick, "Choose output channel"
		}
	}
	return box{}, ""
}
