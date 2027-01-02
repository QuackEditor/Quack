package main

import (
	"math"
	"path/filepath"
	"time"
)

// The three ways to read a Git comparison, in toolbar order.
type diffView int

const (
	unifiedView diffView = iota // both versions in one column
	splitView                   // one pane for each version
	gutterView                  // the file, with changes in its gutter
)

const (
	unifiedLayout = "unified"
	splitLayout   = "split"
)

var diffViews = [...]struct {
	label string
	width int
}{{"Unified", 60}, {"Split", 44}, {"Gutter", 54}}

func (a *app) diffViewBar() box {
	w := 0
	for _, v := range diffViews {
		w += v.width
	}
	// Fill the heading down to the line below it, right up to Close.
	return box{a.revisionClose().x - w, a.barHeight(), w, revisionBar}
}

func (a *app) diffViewBox(view diffView) box {
	b := a.diffViewBar()
	for _, v := range diffViews[:view] {
		b.x += v.width
	}
	b.w = diffViews[view].width
	return b
}

func (a *app) diffViewAt(x, y int) (diffView, bool) {
	for i := range diffViews {
		if a.diffViewBox(diffView(i)).has(x, y) {
			return diffView(i), true
		}
	}
	return 0, false
}

// Whether the pointer is over a button in the heading of the Gutter view or
// of a review. Split and unified comparisons use revisionHover.
func (a *app) overHeadingButton(x, y int) bool {
	views := a.workBar() || a.compactReview() && len(a.review.lines) > 0
	return views && a.diffViewBar().has(x, y) || (a.workBar() || a.compactReview()) && a.revisionClose().has(x, y)
}

func (a *app) currentDiffView() diffView {
	p := a.revision
	switch {
	case p == nil || !p.split:
		return gutterView
	case p.stacked:
		return unifiedView
	}
	return splitView
}

func (a *app) drawDiffViews() {
	current := a.currentDiffView()
	for i, v := range diffViews {
		b := a.diffViewBox(diffView(i))
		a.toolTab(b, -1, v.label, diffView(i) == current)
	}
}

// Two narrow panes break most lines, so one column is the default there.
func (a *app) splitFits(p *revisionPreview) bool {
	return (a.w-a.Width-scrollW)/2-a.revisionGutter(p) >= splitMinColumns*a.cw
}

func (a *app) wantsUnified(p *revisionPreview) bool {
	switch a.prefs.DiffLayout {
	case unifiedLayout:
		return true
	case splitLayout:
		return false
	}
	return !a.splitFits(p)
}

func (a *app) setDiffView(view diffView) {
	if view == a.currentDiffView() {
		return
	}
	old := a.prefs
	if view != gutterView {
		a.prefs.DiffLayout = unifiedLayout
		if view == splitView {
			a.prefs.DiffLayout = splitLayout
		}
		// Picking what the window would get anyway hands control back to it.
		if p := a.revision; p != nil && p.old != nil && a.splitFits(p) == (view == splitView) {
			a.prefs.DiffLayout = ""
		}
	}
	a.prefs.GitGutter = view == gutterView
	a.diffViewChanged(old)
}

// A file shown from a commit or the index isn't one of the open tabs. Give
// it a tab of its own while it fills the editor.
func (a *app) guestFile() string {
	if c := a.syncUI.editor; c != nil {
		if a.mergeTabOpen() {
			return ""
		}
		return c.wrapName()
	}
	if a.showingKept() {
		return ""
	}
	if v := a.inspection(); v != nil {
		if v.selected >= 0 && v.selected < len(v.paths) {
			return v.paths[v.selected]
		}
		return ""
	}
	if a.review != nil {
		return a.review.item.name
	}
	return ""
}

// A temporary commit uses one slot after the open tabs, for either the
// overview or the file selected in it.
func (a *app) layoutGuest(space int) int {
	r := &a.tabRow
	r.space = space
	r.profile = a.prefs.tabProfile(a.barHeight() - tabTop)
	name, path := a.overviewName(), a.guestFile()
	if name == "" && path == "" {
		r.opening = time.Time{}
	} else if r.view.h > 0 && a.overviewTab.w == 0 && a.guest.w == 0 && r.guest.start.IsZero() && a.syncUI.editor == nil && !r.swapPreview {
		r.opening = time.Now()
		r.last = r.opening
	}
	if name == "" {
		if w := a.overviewTab.w; w > 0 {
			// Everything after the open tabs collapses as one.
			a.tabRow.guest = closingGuest{overview: a.tabRow.overview, start: time.Now(), from: w}
			a.guest = box{}
		}
		a.overviewTab = box{}
		return a.layoutFileGuest(space, path)
	}
	a.tabRow.overview = name
	a.guest, r.guest = box{}, closingGuest{}
	w := r.openingWidth(a.guestWidth(name, space/2))
	a.layoutTabs(max(0, space-w+r.profile.overlap))
	x := max(0, min(r.view.w, r.extent)-r.profile.overlap)
	a.overviewTab = box{a.tabStart() + x, tabTop, w, a.barHeight() - tabTop}
	return x + w
}

func (a *app) guestWidth(name string, room int) int {
	pad := 2 * a.tabRow.profile.pad
	return clamp(a.width(&a.italic, name)+tabLabel+tabEnd, tabMin, min(260, max(tabMin, room-pad))) + pad
}

func (r *tabStrip) openingWidth(width int) int {
	if r.opening.IsZero() {
		return width
	}
	progress := tabProgress(r.last, r.opening, tabResizeTime)
	return r.profile.overlap + int(math.Round(float64(width-r.profile.overlap)*progress))
}

// It stays in view when the open tabs scroll.
func (a *app) layoutFileGuest(space int, path string) int {
	r := &a.tabRow
	w := 0
	if path != "" {
		title := filepath.Base(path)
		if v := a.inspection(); v != nil && v.id != "" && a.syncUI.editor == nil {
			label, _ := v.diffLabel()
			title = diffTitle(path, label)
			w = a.diffTabWidth(space, a.width(&a.files, title))
		} else {
			w = a.guestWidth(title, space/2)
		}
		w = r.openingWidth(w)
		r.guest = closingGuest{path: path, title: title}
	} else if a.guest.w > 0 {
		r.guest.start, r.guest.from = time.Now(), a.guest.w
	}
	a.guest = box{}
	if path == "" {
		return a.layoutClosingGuest(space)
	}
	a.layoutTabs(max(0, space-w+r.profile.overlap))
	x := max(0, min(a.tabRow.view.w, a.tabRow.extent)-r.profile.overlap)
	a.guest = box{a.tabStart() + x, tabTop, w, a.barHeight() - tabTop}
	return x + w
}

// The guest that just closed. It keeps its place after the open tabs while it
// collapses, but no longer accepts clicks.
type closingGuest struct {
	box
	path     string
	title    string
	overview string    // the title of an overview, instead of a path
	start    time.Time // zero unless closing
	from     int
	progress float64
}

func (a *app) layoutClosingGuest(space int) int {
	r := &a.tabRow
	g := &r.guest
	w := 0
	if !g.start.IsZero() {
		w = g.from - int(math.Round(float64(g.from-r.profile.overlap)*g.progress))
	}
	if w <= r.profile.overlap {
		*g = closingGuest{}
		a.layoutTabs(space)
		return r.extent
	}
	a.layoutTabs(max(0, space-w+r.profile.overlap))
	// Swapping a preview stops the strip's own animation, but not this one.
	if r.last.IsZero() {
		r.last = g.start
	}
	x := max(0, min(r.view.w, r.extent)-r.profile.overlap)
	g.box = box{a.tabStart() + x, tabTop, w, a.barHeight() - tabTop}
	return x + w
}

// Draw this after the open tabs, except the selected one.
func (a *app) drawClosingGuest() {
	g := a.tabRow.guest
	if g.start.IsZero() {
		return
	}
	clip := a.clip
	a.clip = g.box
	// Keep the open tab's colors, so that it only shrinks.
	a.tabFace(a.tabRow.profile, g.box, a.bg, tabLook{selected: true})
	a.bottomLine(g.x, g.y+g.h, g.w, a.border)
	g.box = a.tabRow.profile.content(g.box)
	g.from -= 2 * a.tabRow.profile.pad
	a.clip = g.box
	mid := g.y + g.h/2
	a.clip.w = max(0, g.w-16)
	name := g.title
	if g.overview != "" {
		name = g.overview
		a.icon(iconGitDiff, g.x+tabIcon+7, mid, a.fg)
	} else {
		a.fileIcon(g.x+tabIcon, mid, g.path)
	}
	x := g.x + tabLabel
	a.clip.w = max(0, g.w-tabEnd)
	if a.clip.w > tabLabel {
		a.label(&a.italic, x, mid+a.fileBaseline, a.fitName(&a.italic, name, g.from-35-tabLabel), a.fg)
	}
	a.clip.w = g.w
	if close := (tabArea{box: g.box}).closeBox(); close.w > 0 {
		a.iconIn(close, iconTabClose, a.dim)
	}
	a.clip = clip
}

// The file whose comparison fills the editor, in either kind of tab.
func (a *app) comparedFile() string {
	if a.mergeTabOpen() {
		return a.syncUI.editor.wrapName()
	}
	if a.syncUI.editor == nil && a.showingKept() {
		return a.current().path()
	}
	return a.guestFile()
}

func (a *app) guestClose() box { return a.tabClose(a.guest) }

func (a *app) drawGuest() {
	b := a.guest
	if b.w == 0 {
		return
	}
	mid := b.y + b.h/2
	path := a.guestFile()
	a.tabFace(a.tabRow.profile, b, a.bg, tabLook{selected: true})
	clip := a.clip
	a.clip = b
	defer func() { a.clip = clip }()
	b = a.tabRow.profile.content(b)
	a.fileIcon(b.x+tabIcon, mid, path)
	close := a.guestClose()
	if close.w == 0 {
		return
	}
	a.closeButton(close, a.overTool(close))
	x := b.x + tabLabel
	a.label(&a.italic, x, mid+a.fileBaseline, a.fitName(&a.italic, a.tabRow.guest.title, close.x-x), a.fg)
}

// Give the menu or a drag a stable tab even before the diff has loaded.
func (a *app) selectGuestTab() bool {
	v := a.inspection()
	if v == nil || v.id == "" || v.selected < 0 || a.syncUI.editor != nil {
		return false
	}
	a.stashCommit()
	i := a.keptTab(v, v.paths[v.selected])
	if i < 0 {
		return false
	}
	a.selectKept(i)
	if a.revision == nil {
		v.restoring = a.current()
	}
	return true
}

func (a *app) guestPress(e event) {
	if e.button == 3 {
		if a.selectGuestTab() {
			a.openTabMenuAt(e.x, e.y, a.Active)
		}
		return
	}
	if e.button == 2 || e.button == 1 && a.guestClose().has(e.x, e.y) {
		a.closePreview()
	} else if e.button == 1 {
		if a.revision != nil || a.syncUI.editor != nil {
			a.focus = "code"
		}
		if e.clicks == 2 && a.syncUI.editor == nil {
			a.keepDiff()
		} else if v := a.inspection(); v != nil && v.id != "" && v.selected >= 0 && a.syncUI.editor == nil && len(a.Tabs) > 0 {
			a.tabRow.drag = &tabDrag{press: e.x, grab: e.x - a.guest.x, grabY: e.y - a.guest.y, guest: true}
		}
	}
}

// Stage or unstage a file from its row in Changes.
func (a *app) stageBox(s scrollList, row int) box {
	h := min(22, s.stride-2)
	return box{a.Width - 36 - 24, s.origin() + row*s.stride + (s.stride-h)/2, 24, h}
}

func (a *app) canStageRow(e entry) bool {
	return a.gitView != nil && a.changesRepo() == nil && !e.dir && e.name != "" && (e.staged || a.git.paths[e.name].kind != gitConflict)
}

// A plain sign marks what each file offers. The row in use gets a button.
func (a *app) drawStageButton(b box, e entry, raised bool) {
	icon := iconPlus
	if e.staged {
		icon = iconMinus
	}
	tint := a.muted
	if raised {
		a.fillBox(b, a.toolRest())
		a.toolFace(b, a.overSidebar(b), false)
		tint = a.fg
	}
	a.iconIn(b, icon, tint)
}
