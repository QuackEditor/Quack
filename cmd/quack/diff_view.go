package main

import "path/filepath"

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
	return box{a.w - 36 - w, a.barHeight() + 3, w, revisionBar - 7}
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
	bar := a.diffViewBar()
	a.rounded(bar, 5, a.border)
	a.rounded(bar.inset(1), 4, a.top)
	current := a.currentDiffView()
	for i, v := range diffViews {
		b := a.diffViewBox(diffView(i))
		tint := a.dim
		if diffView(i) == current {
			a.rounded(b, 5, a.active)
			tint = a.fg
		} else if b.has(a.mx, a.my) && !a.popupOpen() {
			a.rounded(b.inset(1), 4, a.hover)
			tint = a.fg
		}
		x := b.x + (b.w-a.width(&a.small, v.label))/2
		a.note(x, b.y+b.h/2+4, v.label, tint)
		if diffView(i) == current {
			a.fill(b.x+6, b.y+b.h-2, b.w-12, 2, a.blue)
		}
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
	a.setGitGutter(view == gutterView)
}

// A file shown from a commit or the index isn't one of the open tabs. Give
// it a tab of its own while it fills the editor.
func (a *app) guestFile() string {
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

// Lay out the guest after the open tabs. It stays in view when they scroll.
func (a *app) layoutGuest(space int) int {
	path := a.guestFile()
	a.guest = box{}
	if path == "" {
		a.layoutTabs(space)
		return a.tabRow.extent
	}
	w := clamp(a.width(&a.italic, filepath.Base(path))+tabLabel+tabEnd, tabMin, min(260, max(tabMin, space/2)))
	a.layoutTabs(max(0, space-w+tabOverlap))
	x := max(0, min(a.tabRow.view.w, a.tabRow.extent)-tabOverlap)
	a.guest = box{a.Width + x, tabTop, w, a.barHeight() - tabTop}
	return x + w
}

func (a *app) guestClose() box { return tabArea{box: a.guest}.closeBox() }

func (a *app) drawGuest() {
	b := a.guest
	if b.w == 0 {
		return
	}
	mid := b.y + b.h/2
	path := a.guestFile()
	a.tabShape(b, a.bg, a.blue.opacity(45), true)
	a.fileIcon(b.x+tabIcon, mid, path)
	close := a.guestClose()
	tint := a.dim
	if close.has(a.mx, a.my) && !a.popupOpen() {
		a.rounded(close.inset(1), 10, a.fg.opacity(35))
		tint = a.fg
	}
	a.icon(iconTabClose, close.x+close.w/2, mid, tint)
	x := b.x + tabLabel
	a.label(&a.italic, x, mid+a.fileBaseline, a.fitName(&a.italic, filepath.Base(path), close.x-x), a.fg)
}

func (a *app) guestPress(e event) {
	if e.button == 2 || e.button == 1 && a.guestClose().has(e.x, e.y) {
		a.exitHistory()
	} else if e.button == 1 && a.revision != nil {
		a.focus = "code"
	}
}

// Stage or unstage a file from its row in Changes.
func (a *app) stageBox(s scrollList, row int) box {
	h := min(22, s.stride-2)
	return box{a.Width - 36 - 24, s.origin() + row*s.stride + (s.stride-h)/2, 24, h}
}

func (a *app) canStageRow(e entry) bool {
	return a.gitView != nil && !e.dir && e.name != "" && (e.staged || a.git.paths[e.name].kind != gitConflict)
}

// A plain sign marks what each file offers. The row in use gets a button.
func (a *app) drawStageButton(b box, e entry, raised bool) {
	icon := iconPlus
	if e.staged {
		icon = iconMinus
	}
	tint := a.muted
	if raised {
		fill := uint8(28)
		if b.has(a.mx, a.my) && a.sidebarHover() {
			fill = 60
		}
		a.rounded(b, 5, a.fg.opacity(fill))
		tint = a.fg
	}
	a.icon(icon, b.x+b.w/2, b.y+b.h/2, tint)
}
