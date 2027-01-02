package main

import (
	"image"
	"math"
	"time"
)

const (
	tabTop   = 5
	tabMin   = 112
	tabIcon  = 19 // left of the file icon, 7 before its center
	tabFade  = 30
	tabLabel = 44 // left inset with a file icon
	tabEnd   = 40 // close button and right slant
	tabBadge = 20 // Git status letter before the close button
)

type tabArea struct {
	box
	idx int // live tab index, or the complemented slot index while closing
}

func (a *app) tabClose(b box) box {
	return tabArea{box: a.tabRow.profile.content(b)}.closeBox()
}

func (t tabArea) closeBox() box {
	if t.w < tabLabel+tabEnd {
		return box{}
	}
	return box{t.x + t.w - 35, t.y + t.h/2 - 11, 22, 22}
}

type tabLook struct {
	selected, hover bool
	ghost           bool
	inactive        bool // Front tab of an unfocused editor group.
}

type tabTitle struct {
	// The look last painted. A closing tab keeps it while it shrinks, since
	// falling back to the dim colors reads as a fade.
	look tabLook

	owner        *tab
	path, label  string
	folder       string
	name         string // the full label, before fitting
	width, inset int
	x, w         int
	shift        float64 // animated displacement from the normal slot
	kind         gitKind
}

// A commit file moves from the temporary slot to the regular strip when
// switching tabs. Reserve the same room for its filename and revision in both.
func (a *app) diffTabWidth(space, width int) int {
	return min(space, clamp(width+tabLabel+tabEnd, tabMin, max(280, int(a.prefs.InterfaceSize*14)))+2*a.tabRow.profile.pad)
}

func (a *app) measureTab(title *tabTitle, t *tab, space int) {
	path := t.Name
	name := t.title()
	folder := ""
	if a.session != nil && a.workspace != nil && !t.Untitled && t.diff == nil && t.page == nil {
		if f, _ := a.folderFor(path); f != nil {
			folder = f.shortName()
			// Cache the combined title as well as its width. Neither the file
			// basename nor its folder changes during ordinary tab layout.
			if title.path == path && title.folder == folder {
				name = title.name
			} else {
				name += " · " + folder
			}
		}
	}
	if title.path != path {
		*title = tabTitle{owner: t, path: path, name: name, width: a.width(&a.files, name)}
	} else if title.name != name {
		// Typing renames an unnamed tab. Keep its place in any animation.
		title.name, title.width, title.w = name, a.width(&a.files, name), 0
	}
	title.folder = folder
	kind := a.displayMark(path).kind
	end := tabEnd
	if kind.badge() != "" {
		end += tabBadge
	}
	limit := max(220, int(a.prefs.InterfaceSize*14))
	if folder != "" {
		limit = max(300, int(a.prefs.InterfaceSize*19))
	}
	if t.diff.whole() {
		limit = max(limit, title.width+tabLabel+end) // always short, and ends in what tells it apart
	}
	padding := 2 * a.tabRow.profile.pad
	w := min(space, clamp(title.width+tabLabel+end, tabMin, limit)+padding)
	if t.page != nil || t.diff != nil && !t.diff.merge && !t.diff.whole() {
		w = a.diffTabWidth(space, title.width)
	}
	if title.w == w && title.kind == kind {
		return
	}
	title.w, title.inset, title.kind = w, tabLabel, kind
	// On narrow windows, give the filename priority over the icon.
	if w-padding < tabLabel+end+min(title.width, int(3*a.prefs.InterfaceSize)) {
		title.inset = 16
	}
	title.label = name
	if available := w - padding - title.inset - end; title.width > available {
		at := ellipsisMiddle
		if t.Untitled && t.diff == nil && (t.page == nil || t.page.web != nil) {
			at = ellipsisEnd // a line of text, not a file name
		}
		title.label = a.fitLabel(&a.files, name, available, at)
	}
}

type tabStrip struct {
	space         int // full strip width before reserving the temporary Git tab
	profile       tabProfile
	view          box
	gitDigest     [32]byte
	folderVersion uint64
	extent        int
	offset        position
	follow        bool // Reveal the selection until the user scrolls away.
	titles        []tabTitle
	drag          *tabDrag
	landing       *tabLanding
	transition    *tabTransition
	swapPreview   bool
	guest         closingGuest
	opening       time.Time // first temporary Git tab in an empty preview slot
	overview      string    // the last title of the commit's own tab
	last          time.Time
}

func (a *app) tabList() scrollList {
	r := &a.tabRow
	return scrollList{pos: &r.offset, stride: 1, height: r.view.w, count: r.extent, motion: &a.wheel}
}

// Measure in content coordinates. Only visible tabs need drawing and hit
// testing, but the full extent includes both partially visible ends.
func (a *app) layoutTabs(space int) {
	topBar := a.barHeight()
	r := &a.tabRow
	r.profile = a.prefs.tabProfile(topBar - tabTop)
	// Avoid looking up every open path and its ancestors on each frame.
	refresh := r.view.w != space || r.gitDigest != a.git.digest || r.folderVersion != a.git.panel.version
	r.gitDigest, r.folderVersion = a.git.digest, a.git.panel.version
	r.syncTitles(a.Tabs, a.Active)
	r.view = box{a.tabStart(), 0, space, topBar}
	r.extent = 0
	for i, t := range a.Tabs {
		title := &r.titles[i]
		if refresh || title.path != t.Name || t.Untitled && title.name != t.title() {
			a.measureTab(title, t, space)
		}
		title.x = max(0, r.extent-r.profile.overlap)
		r.extent = title.x + title.w
	}
	a.tabs = a.tabs[:0]
	if r.transition != nil {
		a.layoutTransition(r.transition)
		return
	}
	s := a.tabList()
	s.bound()
	if r.follow && r.drag == nil && r.last.IsZero() && len(r.titles) > 0 {
		s.moveTo(r.revealOffset(a.Active))
	}

	start := s.visualOffset()
	for i, t := range r.titles {
		x := t.x + int(math.Round(t.shift))
		if x >= start+space && r.last.IsZero() && r.drag == nil {
			break
		}
		if x < start+space && x+t.w > start {
			b := box{r.view.x + x - start, tabTop, t.w, topBar - tabTop}
			a.tabs = append(a.tabs, tabArea{b, i})
		}
	}
}

const (
	originalTabRun    = 10.0
	originalTabRadius = 6.0
)

// All measurements are in logical pixels. The original 10 pixel run and
// 6 pixel corners are the defaults, even with a taller interface font.
type tabProfile struct {
	run, radius  float64
	overlap, pad int
}

func (p preferences) tabProfile(height int) tabProfile {
	h := float64(height)
	run, radius := originalTabRun, originalTabRadius
	if p.TabSlantAngle != originalTabShape {
		run = h * math.Tan(p.TabSlantAngle*math.Pi/180)
	}
	if p.TabCurveRadius != originalTabShape {
		radius = h * p.TabCurveRadius / 200
	}
	// The two edges meet just above mid-height. Leave room inside steep
	// sides for the icons and close button, including their hover circles.
	overlap := int(math.Round(run + radius + min(3, 0.3*run)))
	pad := max(0, int(math.Ceil(0.75*(run-originalTabRun)+0.5*(radius-originalTabRadius))))
	return tabProfile{run, radius, overlap, pad}
}

func (t tabProfile) content(b box) box {
	b.x += t.pad
	b.w -= 2 * t.pad
	return b
}

// Round the shoulders into the slanted sides and flare out at the base.
// Drawing and picking use the same inset at each height.
func (t tabProfile) inset(y, h float64) float64 {
	r := t.radius
	corner := func(d float64) float64 {
		if d >= r {
			return 0
		}
		return r - math.Sqrt(d*(2*r-d))
	}
	return 0.5*r + t.run*(1-y/h) + corner(y) - 0.5*corner(h-y)
}

func (t tabProfile) contains(b box, x, y int) bool {
	if !b.has(x, y) || y < tabTop {
		return false
	}
	inset := t.inset(float64(y-b.y)+0.5, float64(b.h))
	return float64(min(x-b.x, b.x+b.w-1-x))+0.5 >= inset
}

// A file from a commit has its own tab while it fills the editor. No tab in
// the strip is selected or in front then.
func (a *app) fileTabSelected() bool {
	return a.extensions.page == nil && (a.mergeTabOpen() || a.syncUI.editor == nil && (a.inspection() == nil && a.review == nil || a.showingKept()))
}

func (a *app) tabAt(x, y int) (tabArea, bool) {
	if view := a.tabRow.view; view.w > 0 && !view.has(x, y) || a.tabRow.profile.contains(a.guest, x, y) {
		return tabArea{}, false
	}
	var hit tabArea
	found := false
	for _, t := range a.tabs {
		if t.idx < 0 || !a.tabRow.profile.contains(t.box, x, y) {
			continue
		}
		// Several input events can arrive before the next layout.
		if t.idx >= len(a.Tabs) || t.idx < len(a.tabRow.titles) && a.tabRow.titles[t.idx].owner != a.Tabs[t.idx] {
			continue
		}
		// The selected tab is in front. Otherwise the right tab overlaps
		// the left, matching the back-to-front order in tabBar.
		if t.idx == a.Active && a.fileTabSelected() {
			return t, true
		}
		hit, found = t, true
	}
	if a.overOverviewTab(x, y) {
		return tabArea{}, false
	}
	return hit, found
}

// A hidden project tree gives its width to the editor. The tabs still
// start after the duck or the native macOS window controls.
func (a *app) tabStart() int {
	if a.Width == 0 {
		return a.titleInset()
	}
	return a.Width
}

func (a *app) tabBar() {
	a.muteProblems()
	topBar, width := a.barHeight(), a.windowWidth()
	stripClip := box{0, 0, width, topBar}
	a.clip = stripClip
	defer a.full()
	a.fill(a.Width, 0, width-a.Width, topBar, a.top)
	a.bottomLine(a.Width, topBar, width-a.Width, a.border)
	drafts, t := a.hasDrafts(), a.current()
	layout, space := layoutBar(width, a.tabStart(), topBar, drafts || t != nil && t.Untitled && t.dirty(), a.frameStyle())
	if !drafts && layout.buttons[saveAllButton].w > 0 {
		space += layout.dropSaveAll()
	}
	if a.grouped() {
		a.groupBar(layout)
		return
	}
	space = max(0, space-newTabWidth)
	extent := a.layoutGuest(space)
	// Inactive tabs and fades stop above the divider. Only the active
	// tab's curved base extends through it to meet the document.
	view := a.tabRow.view
	a.clip = view
	a.shiftX = a.tabShift()
	hover, on := a.tabAt(a.mx, a.my)
	on = on && !a.popupOpen() && !a.confirming() && a.tabRow.drag == nil && a.drag == ""
	var active *tabArea
	detached := a.tabRow.drag != nil && a.tabRow.drag.outside
	if detached {
		extent = 0
	}
	for i := range a.tabs {
		b := &a.tabs[i]
		if b.idx == a.Active && a.fileTabSelected() {
			active = b
		} else {
			a.drawTab(*b, on && hover.idx == b.idx)
			if detached {
				extent = max(extent, b.x+b.w-view.x)
			}
		}
	}
	// The tab a commit's file is closing is the last in the strip.
	shift := a.shiftX
	a.shiftX = scrollShift{}
	a.drawClosingGuest()
	a.shiftX = shift
	if active != nil && !detached {
		// The selected tab also covers the commit's tab on its right.
		a.shiftX = scrollShift{}
		a.drawOverviewTab()
		a.shiftX = shift
		a.clip = a.tabRow.view
		a.drawTab(*active, on && hover.idx == active.idx)
	}
	a.shiftX = scrollShift{}
	a.tabFades(view, a.tabsHidden(space))
	a.clip = stripClip
	if active == nil {
		a.drawOverviewTab() // above the fade of the tabs on its left
	}
	a.drawGuest()
	left := a.tabStart() + max(4, min(space, extent))
	layout.buttons[newTabButton] = box{left, 0, newTabWidth, topBar}
	left += newTabWidth
	layout.drag.w += layout.drag.x - left
	layout.drag.x = left
	a.strip = layout
	a.setDragArea(layout.drag)
	a.drawButtons()
}

// At the right stop, snap in window coordinates so fractional DPI cannot
// move a fixed tab by a pixel as the content origin changes.
func (a *app) tabShift() scrollShift {
	s := a.tabList()
	if s.motion.distance(s.pos, 1) == float64(s.limit()) {
		return scrollShift{}
	}
	return s.shift(a.scale)
}

func (a *app) drawTab(b tabArea, hover bool) {
	a.drawFileTab(&a.tabRow, b, tabLook{selected: b.idx == a.Active && a.fileTabSelected(), hover: hover})
}

func (a *app) drawFileTab(r *tabStrip, b tabArea, look tabLook) {
	var title tabTitle
	if b.idx < 0 {
		title = *r.transition.slots[^b.idx].closing
	} else {
		title = r.titles[b.idx]
	}
	// Snap the combined translation once. During auto-scroll the dragged
	// tab moves exactly against the strip and stays fixed under the mouse.
	if title.shift != 0 {
		scroll := a.shiftX
		a.shiftX.logical -= int(math.Round(title.shift))
		origin := r.view.x + title.x
		distance := a.wheel.distance(&r.offset, 1) - title.shift
		a.shiftX.physical = a.px(origin) - int(math.Round((float64(origin)-distance)*float64(a.scale)))
		defer func() { a.shiftX = scroll }()
	}

	if b.idx < 0 {
		look = title.look
	} else {
		r.titles[b.idx].look = look
	}
	a.paintFileTab(b, title, look)
}

func (a *app) paintFileTab(b tabArea, title tabTitle, look tabLook) {
	t := title.owner
	tabMid := b.y + b.h/2
	hover := look.hover
	look.hover = hover || a.treeMenu != nil && a.treeMenu.tab == t
	text := a.tabFace(a.tabRow.profile, b.box, a.bg, look)
	b.box = a.tabRow.profile.content(b.box)
	close := b.closeBox()
	if title.inset == tabLabel {
		clip := a.clip
		if close.w == 0 {
			a.clip.w = min(clip.w, b.x+b.w-16-clip.x)
		}
		if t.page != nil {
			a.drawPageTabIcon(t.page, b.x+tabIcon+7, tabMid, text)
		} else if t.diff.whole() {
			a.icon(iconGitDiff, b.x+tabIcon+7, tabMid, text)
		} else {
			a.fileIcon(b.x+tabIcon, tabMid, t.path())
		}
		a.clip = clip
	}
	if close.w == 0 {
		return
	}
	cx := close.x + close.w/2
	hot := hover && b.idx >= 0 && close.has(a.mx, a.my)
	if hot {
		a.roundFace(close.inset(1))
	}
	if t.Pinned {
		color := a.blue
		if hot {
			color = a.fg
		}
		a.icon(iconPin, cx, tabMid, color)
		if t.dirty() {
			a.icon(iconDot, cx+7, tabMid+7, a.blue)
		}
	} else if hot {
		a.icon(iconTabClose, cx, tabMid, a.fg)
	} else if t.dirty() {
		a.icon(iconDot, cx, tabMid, a.blue)
	} else if hover || look.selected {
		a.icon(iconTabClose, cx, tabMid, a.dim)
	}
	font := &a.files
	if t.Preview && !t.dirty() {
		font = &a.italic
	}
	if title.kind != gitClean {
		text = a.gitColor(title.kind)
	}
	right := close.x
	if badge := title.kind.badge(); badge != "" && b.w >= title.inset+tabEnd+tabBadge {
		a.noteCenter(right-tabBadge/2, tabMid+4, badge, text)
		right -= tabBadge
	}
	clip := a.clip
	a.clip.w = min(clip.w, right-clip.x)
	if t.missing {
		text = a.red
	}
	x := b.x + title.inset
	end := a.label(font, x, tabMid+a.fileBaseline, title.label, text)
	if t.missing || title.kind == gitDeleted {
		a.fill(x, tabMid, end-x, 1, text)
	} else if t.diff == nil && !t.Untitled {
		if severity := a.session.problems.severity(t.Name); severity != 0 {
			bottom := min(b.y+b.h-1, tabMid+(a.sidebarStride()-1)/2)
			a.drawSquiggle(x, x, end, bottom, a.diagnosticColor(severity))
		}
	}
	a.clip = clip
}

// Cache the silhouette, gradient and edge together in the glyph atlas.
// All tabs reuse the same end caps and repeat the flat center as needed.
func (profile tabProfile) masks(dpi scale, bar int) *image.Alpha {
	// Reserve both ends at 45 degrees and full radius, with a flat
	// strip between. Reuse this atlas slot throughout a slider drag.
	w, h := dpi.px(4*(bar-tabTop)+16), dpi.px(bar)-dpi.px(tabTop)
	img := image.NewAlpha(image.Rect(0, 0, w, 3*h))
	s := float64(dpi)
	for y := 0; y < h; y++ {
		t := (float64(y) + 0.5) / float64(h)
		shade := 1 - t*t*(3-2*t)
		var edge [4]float64
		for i := range edge {
			f := (float64(y) + (float64(i)+0.5)/4) / float64(h)
			edge[i] = profile.inset(f*float64(bar-tabTop), float64(bar-tabTop)) * s
		}
		for x := 0; x < w; x++ {
			coverage, rim := 0.0, 0.0
			for _, inset := range edge {
				d := float64(min(x+1, w-x)) - inset
				outer := min(1.0, max(0.0, d))
				coverage += outer
				rim += outer - min(1.0, max(0.0, d-s))
			}
			if y < dpi.px(1) {
				rim = coverage
			}
			i := y*w + x
			img.Pix[i] = uint8(255*coverage/4 + 0.5)
			img.Pix[i+w*h] = uint8(255*coverage*shade/4 + 0.5)
			img.Pix[i+2*w*h] = uint8(255*rim/4 + 0.5)
		}
	}
	return img
}

// Both front tab styles run into the page below, so they take its color.
func (p *painter) tabFace(profile tabProfile, b box, page ink, look tabLook) ink {
	base, tint, text := p.pane, p.fg.opacity(19), p.dim
	if look.selected {
		base, tint, text = page, p.blue.opacity(45), p.fg
	} else if look.inactive {
		base, tint = page, p.fg.opacity(28)
		if look.hover {
			tint, text = p.fg.opacity(35), p.fg
		}
	} else if look.hover {
		base, tint, text = p.hover, p.fg.opacity(23), p.fg
	}
	if look.ghost {
		base = base.opacity(218)
	}
	p.tabShape(profile, b, base, tint, look)
	return text
}

func (p *painter) tabShape(profile tabProfile, b box, base, tint ink, look tabLook) {
	if p.tabMask.w == 0 || p.maskProfile != profile {
		img := profile.masks(p.scale, tabTop+b.h)
		if p.tabMask.w != img.Rect.Dx() || p.tabMask.h != img.Rect.Dy() {
			p.tabMask = p.cacheMask(img)
		} else if p.win != nil && p.win.context != nil {
			m := p.tabMask
			upload(m.x, m.y, m.w, m.h, img.Pix)
		}
		p.maskProfile = profile
	}
	m := p.tabMask
	d := p.drawRect(b)
	// A tab inside a scrolling page can start at any fractional pixel.
	// Keep the mask rows aligned and anchor the bottom to the divider.
	if b.y != tabTop {
		d.y += d.h - m.h/3
		d.h = m.h / 3
	}
	edge := p.px(int(math.Ceil(profile.run+1.5*profile.radius)) + 1)
	cap := min(edge, d.w/2)
	right := min(edge, d.w-cap)
	layer := func(row, h int, c ink) {
		v := m.y + row*d.h
		p.emit(d.x, d.y, cap, h, m.x, v, c)
		for x := cap; x < d.w-right; {
			w := min(m.w-2*cap, d.w-right-x)
			p.emit(d.x+x, d.y, w, h, m.x+cap, v, c)
			x += w
		}
		p.emit(d.x+d.w-right, d.y, right, h, m.x+m.w-right, v, c)
	}
	height := d.h
	if !look.selected && !look.inactive {
		height-- // leave the last device pixel for the divider
	}
	layer(0, height, base)
	layer(1, height, tint)
	if look.selected {
		layer(2, d.h, p.blue.opacity(100))
		layer(0, p.px(2), p.blue)
	} else {
		layer(2, height, p.fg.opacity(35))
	}
}

// Measure how much is hidden past each end. While tabs expand or shrink, use
// the final layout so that the fades never grow or dissolve along with them.
func (a *app) tabsHidden(space int) [2]int {
	r := &a.tabRow
	if m := r.transition; m != nil {
		return m.hidden
	}
	s := a.tabList()
	limit := s.limit()
	if !r.guest.start.IsZero() {
		// A closing guest is still giving its room back to the strip.
		limit = max(0, r.extent-space)
	}
	offset := s.visualOffset()
	return [2]int{offset, limit - offset}
}

func (p *painter) tabFades(view box, sides [2]int) {
	b := p.rect(view)
	for side, hidden := range sides {
		if hidden <= 0 {
			continue
		}
		w := min(p.px(tabFade), b.w/4, p.px(hidden*2))
		for i := 0; i < w; i++ {
			x := b.x + i
			if side == 1 {
				x = b.x + b.w - 1 - i
			}
			t := float64(i) / float64(w)
			p.emit(x, b.y, 1, b.h-1, -1, 0, p.top.opacity(uint8(255*(1-t*t*(3-2*t))+0.5)))
		}
	}
}
