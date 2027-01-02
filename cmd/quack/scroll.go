package main

import (
	"math"
	"time"
)

// Keep the fractional row / column in the session so zoom and DPI changes
// preserve the visible text. Input, clipping and hit testing use logical pixels.
type position float64

func (p position) pixels(stride int) int { return int(math.Round(float64(p) * float64(stride))) }

// On composited X11 displays a successful swap interval request can still
// leave swaps unthrottled. Keep accepting wheel input between display frames.
type scrollClock struct {
	interval time.Duration
	next     time.Time
}

func (c *scrollClock) ready(now time.Time, scrolling bool) bool {
	if !scrolling || c.interval == 0 {
		c.next = time.Time{}
		return true
	}
	if now.Before(c.next) {
		return false
	}
	// Advance from the deadline so millisecond timer rounding doesn't
	// accumulate. After a stall, resume without a burst of catch-up swaps.
	if now.Sub(c.next) >= c.interval {
		c.next = now
	}
	c.next = c.next.Add(c.interval)
	return true
}

func (c *scrollClock) timeout(ms int, now time.Time) int {
	if c.next.IsZero() {
		return ms
	}
	return max(0, int((c.next.Sub(now)+time.Millisecond-1)/time.Millisecond))
}

const (
	codePad      = 6
	treePad      = 5
	wheelPixels  = 64
	axisDebounce = 120 * time.Millisecond
)

// Direct Manipulation reports how far the content moved in physical pixels.
// The wheel path expects positive right/up, in units of wheelPixels. Keep
// fractions all the way to scrollShift so a 1px pan at 200% stays 1px.
func (e *event) panPixels(dpi scale) {
	unit := float64(dpi) * wheelPixels
	e.dx, e.dy = -e.dx/unit, e.dy/unit
}

// Wheel deltas can be fractions of a notch. At zero, map one notch
// to one row, but keep native pixel gestures at their original resolution.
func (p preferences) wheelDistance(e event, line int) float64 {
	if p.ScrollSpeed > 0 {
		return wheelPixels * p.ScrollSpeed
	}
	if e.continuous {
		return wheelPixels
	}
	return float64(line)
}

// Track cadence separately from the animation. A step can arrive after
// the previous animation has settled, or several can queue in one frame.
type wheelCadence struct {
	device               uint32
	pos                  *position
	last                 uint32
	positive, horizontal bool
	discrete             bool
	gain                 float64
}

// Use SDL arrival times (unsigned subtraction also handles tick rollover).
// A high-resolution stream can occasionally contain an exact whole notch.
func (c *wheelCadence) sample(pos *position, e event, delta float64, now time.Time, p preferences) {
	at := e.wheelTime
	if at == 0 {
		at = uint32(now.UnixMilli())
	}
	gap := at - c.last
	horizontal := e.shift || math.Abs(e.dx) > math.Abs(e.dy)
	discrete := !e.continuous && math.Trunc(e.dx) == e.dx && math.Trunc(e.dy) == e.dy
	same := c.pos == pos && c.device == e.wheelDevice
	if same && !c.discrete && gap < uint32(axisDebounce/time.Millisecond) {
		discrete = false
	}
	if !same || c.positive != (delta > 0) || c.horizontal != horizontal || !c.discrete {
		gap = 300
	}
	*c = wheelCadence{device: e.wheelDevice, pos: pos, last: at, positive: delta > 0, horizontal: horizontal, discrete: discrete, gain: 1}
	if discrete && p.ScrollSpeed > 0 && p.AdaptivePower > 0 {
		// Start gently after a pause or reversal. 30 ms between steps is 1x.
		rate := 30 / float64(max(1, min(300, gap)))
		c.gain = max(0.10, min(3, math.Pow(rate, p.AdaptivePower)))
	}
}

func (a *app) plainEditorList() scrollList {
	topBar := a.editorTop()
	d := a.doc()
	s := scrollList{
		header: topBar, pos: &d.row, stride: a.lh, pad: codePad, height: a.editorFloor() - topBar,
		count: d.root.lines(), motion: &a.wheel, scrollPastEnd: a.prefs.ScrollPastEnd,
		minimap: a.mapWidth() > 0,
	}
	if p := a.revision; p != nil && p.old != nil {
		s.inset = revisionBar
		s.height -= s.inset
		s.pos = &p.row
		s.count = p.rowCount()
		s.marked = !s.minimap && p.split && a.prefs.Minimap
		return s
	}
	if a.workBar() {
		s.inset = revisionBar
	} else {
		s.inset = a.breadcrumbHeight(d)
	}
	s.height -= s.inset
	if d.binary() {
		grid := a.hexGrid()
		if d.hexCols != grid.cols {
			// Keep the same bytes in view when the pane changes width.
			a.stopScroll()
			d.row *= position(d.hexCols) / position(grid.cols)
			d.hexCols = grid.cols
		}
		s.inset = a.hexHeaderHeight()
		s.height -= s.inset
		s.count = (d.root.len()-1)/grid.cols + 1
		return s
	}
	if h := a.changes.open; h != nil {
		s.pos = &a.changes.row
		s.count += h.removed + 1
	} else if d.folds != nil {
		s.count = d.folds.view(s.count)
	}
	return s
}
func (a *app) plainEditorColumns() scrollList {
	return a.documentColumns(a.doc(), a.codeRight()-a.codeX())
}

// A unified comparison scrolls sideways as a whole. Drawing and hit
// testing must agree on its position for removed lines too.
func (p *revisionPreview) oneColumn() bool {
	return p != nil && p.old != nil && p.split && p.stacked
}

func (a *app) columnPos(d *document) *position {
	if p := a.revision; p.oneColumn() {
		return &p.draft.col
	}
	return &d.col
}

func (a *app) documentColumns(d *document, space int) scrollList {
	width := d.root.widestLine(d.indent.size())
	if v := a.providerChoices(); v != nil {
		width = max(width, v.preview.grid.roots[0].widestLine(d.indent.size()))
	}
	if p := a.revision; p != nil && p.open != nil {
		width = max(width, p.draft.root.widestLine(p.draft.indent.size()))
	}
	if h := a.changes.open; h != nil && h.removed > 0 {
		width = max(width, a.changes.before.widestLine(d.indent.size()))
	}
	if p := a.revision; p.oneColumn() {
		width = max(p.old.root.widestLine(p.old.indent.size()), p.draft.root.widestLine(p.draft.indent.size()))
		d = p.draft
	}
	width += 3
	if a.prefs.LineBlame {
		width = max(width, a.inlineBlameColumns(d, space))
	}
	return scrollList{pos: a.columnPos(d), stride: a.cw, height: space, count: width, motion: &a.horizontal}
}

func (a *app) startDrag(s scrollList, y int, mode string) {
	shown, offset, _ := a.displayedTrack(s, s.offset())
	start, h := shown.thumbAt(offset)
	if h == 0 || y < s.top() || y >= s.top()+s.height {
		return
	}
	arrow := s.arrowHeight()
	if y < s.top()+arrow || y >= s.top()+s.height-arrow {
		a.startArrow(s, mode, y < s.top()+arrow, time.Now())
		return
	}
	a.arrow = arrowMotion{}
	a.drag = mode
	a.grab = y - start
	// Dense diffs keep the usual grab target around a shorter indicator.
	margin := 0
	if s.marked {
		margin = max(0, minThumbH-h) / 2
	}
	if a.grab < -margin || a.grab >= h+margin {
		a.grab = h / 2
		a.dragList(s, y)
	}
}

func (a *app) scrollTarget(mode string) scrollList {
	switch mode {
	case "scroll", "minimap":
		if a.doc() != nil {
			return a.editorList()
		}
	case "overviewScroll":
		if a.overview() != nil {
			return a.overviewList()
		}
	case "reviewScroll":
		if a.compactReview() {
			return a.reviewList()
		}
	case "problemScroll":
		return a.problemsList()
	case "sideScroll":
		return a.sidebarList()
	case "graphScroll":
		return a.graphPane().scrollList
	case "conflictScroll":
		return a.conflictPane().scrollList
	case "rebaseScroll":
		if a.rebaseShown() {
			return a.rebasePane().scrollList
		}
	case "viewScroll":
		if a.viewShown() {
			return a.viewPane().scrollList
		}
	case "mergeScroll", "mergeTopScroll":
		if c := a.merging(); c != nil {
			v, f := a.mergeView(c)
			return a.mergeList(c, v, f, mode == "mergeScroll")
		}
	case "stagedScroll":
		_, staged := a.sidebarPanes()
		return staged.scrollList
	case "dropdown":
		if a.treeMenu != nil && a.treeMenu.dropdown != nil {
			return a.treeMenuLayout().scroll
		}
	case "sidebarCommands":
		return a.sidebarCommandLayout(a.rightSidebarLayout()).scrollbar()
	case "commands":
		if a.picker != nil {
			return a.commandLayout().scrollbar()
		}
	case "completionScroll":
		if a.assist != nil {
			return a.completionList(a.assist)
		}
	case "hoverScroll":
		if c := a.selectableCard(); c != nil {
			return a.hoverList(c).withTrack(c.track())
		}
	case "settings":
		if a.settings != nil && !a.settings.open {
			return a.pageScroll()
		}
	case "fonts":
		if a.settings != nil && a.settings.open {
			return a.fontList()
		}
	case "recent":
		if a.welcome != nil {
			return a.welcomeLayout().recent
		}
	}
	return scrollList{}
}

func (a *app) dragList(s scrollList, y int) {
	shown, offset, live := a.displayedTrack(s, int(math.Round(s.destination())))
	start, h := shown.thumbAt(offset)
	// A single thumb pixel can represent thousands of lines. Moving
	// sideways must preserve the exact destination, even mid-animation.
	if h == 0 || y-a.grab == start {
		return
	}
	arrow := s.arrowHeight()
	track := max(1, s.height-2*arrow-h)
	at := clamp(y-s.top()-arrow-a.grab, 0, track)
	px := (at*shown.limit() + track - 1) / track
	if live != nil {
		if at == track {
			px = s.limit()
		} else {
			px = (wrapIndex{rows: a.paneMap().rows}).mapOffset(px, s.stride, *live)
		}
	}
	a.scrollTo(s, float64(px))
}

// A caret can cross both edges at once, and a search can reveal a match
// in the editor and its entry in the sidebar in the same frame.
func (a *app) motions() [4]*wheelMotion {
	return [4]*wheelMotion{&a.wheel, &a.horizontal, &a.sideMotion, &a.fieldMotion}
}

// Keys interrupt wheel inertia, but must not discard a pending reveal.
func (a *app) stopWheel() {
	if a.cadence.pos != nil {
		for _, m := range a.motions() {
			if m.pos == a.cadence.pos {
				*m = wheelMotion{}
			}
		}
	}
	a.cadence.pos = nil // keep the last input visible in Settings
	a.gesture = scrollGesture{}
}

func (a *app) stopScroll() {
	a.stopWheel()
	for _, m := range a.motions() {
		*m = wheelMotion{}
	}
	a.selectionFrame = time.Time{}
}
func (a *app) scrolling() bool {
	return a.movingExcept(nil) || (a.drag == "select" || a.drag == "hoverSelect" || a.drag == "termSelect" || a.drag == messageDrag) && !a.selectionFrame.IsZero()
}

func (a *app) movingExcept(pos *position) bool {
	for _, m := range a.motions() {
		if m.pos != nil && m.pos != pos {
			return true
		}
	}
	return false
}

const selectionScrollCap = 1200 // logical pixels per second

func (s scrollList) selectionSpeed(y int) float64 {
	distance := y - clamp(y, s.top(), s.top()+s.height-1)
	return float64(clamp(12*distance, -selectionScrollCap, selectionScrollCap))
}

func (a *app) animateScroll(now time.Time) {
	a.animateArrow(now)
	wheel := a.wheel.pos != nil || a.horizontal.pos != nil
	for _, m := range a.motions() {
		if m.pos != nil {
			m.advance(now, a.prefs)
			a.paint = true
		}
	}
	last := a.selectionFrame
	a.selectionFrame = time.Time{}
	var s scrollList
	var pane *termPane
	switch {
	case a.drag == "termSelect":
		pane = a.terminalInput()
		if pane == nil {
			return
		}
		s = a.termScroll(pane)
	case a.drag == "hoverSelect":
		s = a.hoverList(a.selectableCard())
	case a.drag == messageDrag && a.inspection() != nil:
		s = a.sidebarList()
	case a.drag == "select" && a.doc() != nil:
		s = a.editorList()
	default:
		return
	}
	speed := s.selectionSpeed(a.my)
	if speed != 0 {
		// Stop at the last page. If the user already scrolled farther,
		// allow a smooth drag back up without snapping the viewport.
		s.scrollPastEnd = false
		limit := max(*s.pos, position(s.limit())/position(s.stride))
		// Keep fractional pixels across frames. Let an active wheel gesture
		// finish before taking over its position, even on its last frame.
		if !wheel && !last.IsZero() {
			dt := min(0.05, max(0.0, now.Sub(last).Seconds()))
			step := position(speed * dt / float64(s.stride))
			*s.pos = max(0, min(limit, *s.pos+step))
			a.paint = true
		}
		if speed < 0 && *s.pos > 0 || speed > 0 && *s.pos < limit {
			a.selectionFrame = now
		}
	}
	if wheel || !last.IsZero() {
		if pane != nil {
			pane.head = a.termSelectionPoint(pane, s, a.mx, a.my)
		} else if a.drag == "hoverSelect" {
			a.hoverPointer(a.selectableCard())
		} else if a.drag == messageDrag {
			a.extendMessage()
		} else {
			a.extendSelection(s)
		}
	}
}

func (a *app) scroll(e event) {
	a.scrollAt(e, time.Now())
}

func (a *app) scrollAt(e event, now time.Time) {
	a.wrapWork = nil
	if e.dx == 0 && e.dy == 0 {
		return
	}
	var s scrollList
	var d *document
	card, merge := a.activeHoverCard(), a.merging()
	switch {
	case a.assist != nil && len(a.assist.items) > 0 && a.assist.panel.has(e.x, e.y):
		s = a.completionList(a.assist)
	case a.treeMenu != nil && a.treeMenu.dropdown != nil:
		s = a.treeMenuLayout().scroll
	case card != nil && (a.commitHint == nil || card.panel.has(e.x, e.y)):
		s = a.hoverList(card)
	case a.picker != nil:
		s = a.commandLayout().scroll
	case a.settings != nil:
		s = a.pageScroll()
		if a.settings.open {
			s = a.fontList()
		}
	case a.web.width > 0 && a.web.panes[webSide] == nil && a.rightSidebarLayout().has(e.x, e.y):
		s = a.sidebarCommandLayout(a.rightSidebarLayout()).scroll
	case a.drag == "termSelect":
		p := a.terminalInput()
		if p == nil {
			return
		}
		s = a.termScroll(p)
	case a.drag != "select" && e.x < a.Width:
		s = a.sidebarAt(e.y).scrollList
		if s.height <= 0 {
			return
		}
		a.searchBar.hold = false
	case a.drag != "select" && e.y < a.barHeight() && a.tabRow.view.w > 0:
		s = a.tabList()
		if !a.tabRow.view.has(e.x, e.y) || s.limit() == 0 {
			return
		}
		a.tabRow.follow = false
	case a.drag != "select" && a.problemsPanel().has(e.x, e.y):
		if a.termVisible() {
			section := a.terminalAt(e.x, e.y)
			if section == nil {
				return
			}
			s = a.termScroll(section.active)
		} else {
			s = a.problemsList()
		}
	case a.page() != nil:
		s = a.hoverList(&a.page().card)
	case merge != nil:
		v, f := a.mergeView(merge)
		merge.versionsLead = e.y < f.bar.y
		s = a.mergeList(merge, v, f, !merge.versionsLead)
	case a.compactReview():
		s = a.reviewList()
	case a.overview() != nil:
		s = a.overviewList()
	case a.workspace != nil && a.current() == nil && a.dialog == "":
		s = a.startLayout().folders
		if s.height == 0 || e.y < s.header || e.y >= s.header+s.height || s.limit() == 0 {
			return
		}
	default:
		d = a.doc()
		if d == nil {
			return
		}
		s = a.editorList()
	}
	horizontal, delta := false, -e.dy
	commits := a.commits()
	graph := commits != nil && s.pos == &commits.row && a.historyScroll().limit() > 0
	columns := merge != nil && (s.pos == &merge.at || s.pos == &merge.above)
	if graph || columns || d != nil && !d.binary() || a.compactReview() && s.pos == &a.review.row {
		horizontal, delta = a.gesture.axis(s.pos, e, now)
	} else if s.pos == &a.tabRow.offset {
		// Both wheel axes move the same strip. Count a diagonal sample once.
		a.gesture = scrollGesture{}
		if math.Abs(e.dx) > math.Abs(delta) {
			delta = e.dx
		}
	} else {
		// Vertical lists can't use a horizontal lock. Ignore sideways
		// noise without letting it suppress the next vertical sample.
		a.gesture = scrollGesture{}
		if math.Abs(e.dx) > math.Abs(e.dy) {
			return
		}
	}
	if delta == 0 {
		return
	}
	if horizontal {
		if graph {
			s = a.historyScroll()
		} else if columns {
			v, f := a.mergeView(merge)
			if v.key.wrap {
				return
			}
			s = a.mergeColumns(merge, v, f)
		} else if a.handlers == &wrappedEditor || a.compactReview() && a.wrapEnabled(a.wrapPath()) {
			return
		} else if a.compactReview() {
			s = a.reviewColumns()
		} else {
			s = a.editorColumns()
			if p := a.revision; p != nil && p.split {
				d = p.old
				side := a.revisionSide(e.x, e.y)
				if side {
					d = p.draft
				}
				edge, right := a.revisionPane(side)
				s = a.documentColumns(d, right-edge-a.documentGutter(d))
			}
		}
	}
	limit := s.limit()
	if horizontal && d != nil && d.src != nil && d.src.ready != nil {
		// A restored position may be beyond the widest line indexed so far.
		limit = max(limit, s.offset())
	}
	a.cadence.sample(s.pos, e, delta, now, a.prefs)
	if a.settings != nil {
		a.paint = true
	}
	// An outward nudge at a hard edge shouldn't capture the next swipe.
	if !a.prefs.OverscrollBounce && (delta < 0 && *s.pos == 0 || delta > 0 && s.offset() >= limit) {
		a.gesture = scrollGesture{}
		if s.motion.pos != s.pos {
			return
		}
	}
	if a.commitHint != nil && s.pos != &a.commitHint.row {
		a.dismissCommitHint()
	}
	// Wheel gestures still follow one axis, even during a diagonal reveal.
	for _, m := range a.motions() {
		if m != s.motion && m != &a.fieldMotion && m.pos != nil {
			*m = wheelMotion{}
		}
	}
	line := s.stride
	if horizontal || line == 1 {
		line = a.lh
	}
	step := delta * a.prefs.wheelDistance(e, line) * a.cadence.gain
	if a.cadence.discrete && a.prefs.ScrollSpeed > 0 && a.prefs.AdaptivePower > 0 {
		// A small reversal should stop a fast swipe immediately, even when
		// there is still a long way to go to its previous target.
		m := s.motion
		if m.pos == s.pos && m.pull == 0 && m.stretch == 0 {
			current := float64(*s.pos) * float64(s.stride)
			if (m.target-current)*step < 0 {
				m.target = current
				m.velocity = 0
			}
		}
	}
	stepped := a.cadence.discrete && a.win != nil && a.win.touchpadSource != ""
	s.motion.push(s.pos, s.stride, limit, s.height, step, stepped, now, a.prefs)
	// With the filter disabled push can settle without another animation tick.
	if a.drag == "select" && a.prefs.instantScroll() {
		a.extendSelection(a.editorList())
	} else if a.drag == "termSelect" && a.prefs.instantScroll() {
		if p := a.terminalInput(); p != nil {
			p.head = a.termSelectionPoint(p, a.termScroll(p), a.mx, a.my)
		}
	}
	a.paint = true
}
