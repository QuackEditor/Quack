package main

import (
	"image"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/vector"
)

func (a *app) historyAt(x, y int) int {
	h := a.commits()
	if h == nil || x < 0 || x >= a.Width-splitGrab || a.wantsResults() || a.rebaseShown() {
		return -1
	}
	i := a.sidebarRow(a.commitPane(), x, y)
	if h.file != "" && i >= 0 {
		return h.display[i].entry
	}
	return i
}

func (a *app) historyKey(e event) {
	if v := a.inspection(); v != nil && a.focus != "graph" {
		a.inspectorKey(v, e)
		return
	}
	h := a.commits()
	if h == nil || len(h.rows) == 0 {
		return
	}
	previous := h.selected
	switch e.key {
	case "Left", "Right":
		x := a.historyScroll()
		if x.limit() > 0 {
			step := 1
			if e.key == "Left" {
				step = -1
			}
			a.scrollPage(x, step)
		}
		return
	case "Up":
		h.selected--
	case "Down":
		h.selected++
	case "PageUp", "PageDown":
		h.selected += e.pageDirection() * a.commitPane().pageStep()
	case "Home":
		h.selected = 0
	case "End":
		h.selected = len(h.rows) - 1
	case "Return", "Keypad Enter":
		a.chooseHistory(h.selected, -1, false)
		if a.revision != nil {
			a.focus = "code"
		}
		return
	default:
		return
	}
	h.selected = clamp(h.selected, 0, len(h.rows)-1)
	// Arrows preview file revisions. Repository rows wait for inspection.
	// Reveal last because opening a tab stops scrolling.
	if h.file != "" && h.selected != previous {
		// Dismiss the previous row's tooltip until the pointer moves.
		if a.historyAt(a.mx, a.my) >= 0 {
			a.mx, a.my = -1, -1
		}
		a.chooseHistory(h.selected, -1, false)
		a.focus = "tree"
	}
	// The lane scrollbar can appear with the row that needs it.
	s := a.commitPane().scrollList
	track := a.graphPx(historyTrackHeight)
	if s.height >= s.stride+track && h.rows[h.selected].lanes() > a.historyColumns() && !a.historyLanes(s) {
		s.height -= track
	}
	if h.file != "" {
		row := h.entryRows[h.selected]
		if row == 1 {
			a.scrollTo(s, 0)
		} else {
			a.revealRow(s, row, 0)
		}
		return
	}
	a.revealRow(s, h.selected, 0)
	if x := a.historyScroll(); x.limit() > 0 {
		a.revealRow(x, h.rows[h.selected].lane, 0)
	}
}

// Keep the graph and its hit targets at least their default size.
func (a *app) graphPx(n int) int {
	size := max(16, a.prefs.InterfaceSize)
	return int((float64(n)*size + 8) / 16)
}

// Leave room for a ref or overflow count in a narrow sidebar.
func (a *app) graphLeft() int {
	return min(a.graphPx(historyGraphX), max(historyGraphX, a.Width/3))
}

func (a *app) graphFont() *face {
	if a.graphText.Face != nil {
		return &a.graphText
	}
	return &a.small
}

func (a *app) graphNote(x, baseline int, s string, c ink) int {
	return a.label(a.graphFont(), x, baseline, s, c)
}

type historyLabel struct {
	x, w int
	text string
}

const historyBadgePad = 4
const historyHashWidth = 71 // seven hexadecimal digits and a gap

func (a *app) historyBadge(x, mid, width, height int, bg, tint ink, highlighted bool) {
	fill := bg.mix(tint, 35)
	if highlighted {
		fill = bg.mix(tint, 65)
	}
	a.rounded(box{x, mid - height/2, width, height}, 4, fill)
}

func (h *gitHistory) currentBranch(ref historyRef) bool {
	return ref.name == h.branch && ref.branch()
}

type historyLayout struct {
	avatar, hash, subject int
	hideHash              bool // larger text in a narrow sidebar
	labels                [2]historyLabel
	more                  historyLabel
}

// Share label geometry between painting and hit testing. Overflow goes
// through the same branch picker as the rest of a shared commit row.
func (a *app) historyLayout(c *historyCommit) historyLayout {
	return a.historyLayoutAt(c, a.historyTextOffset())
}

// Painting measures the graph once for all rows.
func (a *app) historyLayoutAt(c *historyCommit, offset int) historyLayout {
	font := a.graphFont()
	l := historyLayout{hash: a.graphLeft() + offset}
	if a.prefs.GitAvatars != avatarOff {
		l.avatar = 7
		if a.Width >= 215 {
			l.avatar = l.hash
			l.hash += avatarSize + 5
		}
	}
	x := l.hash + a.graphPx(historyHashWidth)
	end := a.Width - scrollW - 6
	shared := len(c.refs) > 0 && c.subject != ""
	if (shared || a.graphPx(16) > 16) && end-x < a.graphPx(60) {
		x, l.hideHash = l.hash, true // The branch and message say more.
	}
	// All badges, gaps and the overflow picker share the first half.
	// Short branches leave the rest of their space to the subject.
	if shared {
		end = x + (end-x)/2
	}
	n := len(c.refs)
	more := func(count int) historyLabel {
		text := "+" + strconv.Itoa(count)
		return historyLabel{x, a.width(font, text) + 6, text}
	}
	for i, ref := range c.refs {
		if i >= len(l.labels) {
			break
		}
		gap := a.graphPx(4)
		space := end - x - gap
		if n > 1 {
			space -= more(n - 1).w
		}
		if space < 20 {
			break
		}
		name := a.fitName(font, ref.name, space-2*a.graphPx(historyBadgePad))
		if name == "" {
			break
		}
		w := a.width(font, name) + 2*a.graphPx(historyBadgePad)
		l.labels[i] = historyLabel{x, w, name}
		x += w + gap
		n--
	}
	if n > 0 {
		l.more = more(n)
		x += l.more.w
	}
	l.subject = x
	return l
}

type historyHit struct {
	commit     *historyCommit
	ref        int
	hash, more bool
}

func (a *app) historyTarget(i, x int) historyHit {
	c := &a.commits().rows[i]
	l := a.historyLayout(c)
	ref := -1
	for j, label := range l.labels {
		if x >= label.x && x < label.x+label.w {
			ref = j
		}
	}
	return historyHit{c, ref, !l.hideHash && x >= l.hash-2 && x < l.hash+a.graphPx(historyHashWidth-3), l.more.w > 0 && x >= l.more.x && x < l.subject}
}

func (a *app) laneColor(i int) ink {
	colors := [...]ink{a.blue, a.teal, a.purple, a.gold, a.green, a.red}
	return colors[i%len(colors)]
}

func (s scale) historyPen() int { return int(math.Round(1.8 * float64(s))) }

type historyCurve struct{ dx, height int }

// Trace both sides of one cubic Bézier. Vertical tangents at the dot
// centers and a constant normal offset keep the stroke smooth through
// the diagonal. Rasterize each physical size once in the glyph atlas.
func (c historyCurve) mask(pen int) *image.Alpha {
	w, h := abs(c.dx)+pen, c.height
	img := image.NewAlpha(image.Rect(0, 0, w, h))
	path := vector.NewRasterizer(w, h)
	const bend = .62
	half := float64(pen) / 2
	for _, side := range []int{-1, 1} {
		for i := 0; i <= h; i++ {
			t := float64(i) / float64(h)
			if side > 0 {
				t = 1 - t
			}
			u := 1 - t
			x := float64(max(0, -c.dx)) + half + float64(c.dx)*t*t*(3-2*t)
			y := float64(h) * t * (3*u*u*bend + 3*u*t*(1-bend) + t*t)
			dx := float64(c.dx) * 2 * t * u
			dy := float64(h) * (bend*(t*t+u*u) + 2*t*u*(1-2*bend))
			k := float64(side) * half / math.Hypot(dx, dy)
			px, py := float32(x+k*dy), float32(y-k*dx)
			if side < 0 && i == 0 {
				path.MoveTo(px, py)
			} else {
				path.LineTo(px, py)
			}
		}
	}
	path.ClosePath()
	path.Draw(img, img.Bounds(), image.Opaque, image.Point{})
	return img
}

func (p *painter) historyEdge(from, to, top, bottom int, tint ink) {
	pen := p.historyPen()
	if from == to {
		p.emit(from-pen/2, top, pen, bottom-top, -1, 0, tint)
		return
	}
	// A merge may span thousands of pixels. Keep the two bends at
	// the commit centers and extend only the horizontal middle so no
	// mask depends on the full width of a large repository graph.
	limit := 2 * p.px(4*historyStride)
	c := historyCurve{clamp(to-from, -limit, limit), bottom - top}
	b, ok := p.historyBends[c]
	if !ok {
		if p.historyBends == nil {
			p.historyBends = make(map[historyCurve]box)
		}
		b = p.cacheMask(c.mask(pen))
		p.historyBends[c] = b
	}
	left := min(from, to) - pen/2
	if extra := abs(to-from) - limit; extra > 0 {
		half := b.w / 2
		p.emit(left, top, half, b.h, b.x, b.y, tint)
		p.emit(left+half, top+(b.h-pen)/2, extra, pen, -1, 0, tint)
		p.emit(left+half+extra, top, b.w-half, b.h, b.x+half, b.y, tint)
		return
	}
	p.emit(left, top, b.w, b.h, b.x, b.y, tint)
}

func (a *app) drawHistoryGraph(i, mid, stride int) {
	h := a.commits()
	c := &h.rows[i]
	left := a.graphLeft()
	step := a.graphPx(historyStride)
	x := func(lane int) int { return left + lane*step - a.shiftX.logical }
	first := max(0, a.shiftX.logical/step-1)
	last := first + a.historyColumns() + 3
	top, bottom := a.drawY(mid), a.drawY(mid+stride)
	var next *historyCommit
	if i+1 < len(h.rows) {
		next = &h.rows[i+1]
	}
	edge := func(from, lane int) {
		to := lane
		if next != nil && next.paths(lane/32).joins&(1<<(lane%32)) != 0 {
			to = next.lane
		}
		if max(from, to) < first || min(from, to) > last {
			return
		}
		a.historyEdge(a.drawX(x(from)), a.drawX(x(to)), top, bottom, a.laneColor(lane))
	}
	// Include joins from outside the viewport. Ordinary vertical lines
	// can only contribute inside the visible range.
	for word := 0; word <= len(c.extra); word++ {
		through := c.paths(word).through
		if word < first/32 || word > last/32 {
			if next == nil {
				continue
			}
			through &= next.paths(word).joins
		}
		for ; through != 0; through &= through - 1 {
			lane := word*32 + bits.TrailingZeros32(through)
			edge(lane, lane)
		}
	}
	for _, lane := range c.parents {
		edge(c.lane, lane)
	}
	if c.lane < first || c.lane > last {
		return
	}
	cx, color := x(c.lane), a.laneColor(c.lane)
	px := a.drawX(cx)
	if c.id == h.head {
		a.historyDot(px, top, a.graphPx(12), color)
		a.historyDot(px, top, a.graphPx(8), a.active)
	}
	a.historyDot(px, top, a.graphPx(6), color)
}

// Center a disk on the lane in physical pixels. Rounding the edges of each
// ring on their own would push them apart at fractional scales. An odd pen is
// centered half a pixel further, so match its parity.
func (p *painter) historyDot(x, y, width int, tint ink) {
	size := p.px(width)
	size += (size ^ p.historyPen()) & 1
	b := p.sizedDisk(size)
	p.emit(x-size/2, y-size/2, size, size, b.x, b.y, tint)
}

func (a *app) drawHistory(s scrollList) {
	if v := a.inspection(); v != nil {
		a.drawInspector(v, s)
		return
	}
	a.drawCommits(s)
}

func (a *app) drawCommits(s scrollList) {
	h, inspected := a.commits(), ""
	s.bound()
	text, graphX := a.graphFont(), a.graphLeft()
	gear := a.syncGear()
	right := a.Width - 10
	heading := a.beginPanelHeader(box{0, s.header, a.Width, gitHeaderHeight})
	if a.listInPanel() {
		a.gitHeaderIcon(a.graphSearchButton(), iconGraphSearch, false)
		right = a.graphSearchButton().x - 4
		if v := a.inspection(); v != nil {
			inspected = v.id
		}
	} else if gear.w > 0 {
		right = gear.x - 4
	}
	title := "HEAD → " + h.branch
	if h.workspaceGraph != nil {
		title = h.branch
	}
	if strings.HasPrefix(h.branch, "HEAD ") {
		title = h.branch
	}
	if h.file != "" {
		title = h.file
	}
	if h.base != nil {
		title = "Base · " + h.base.label()
	}
	label := "Commits"
	if h.total == 1 {
		label = "1 commit"
	} else if h.total >= 0 {
		label = strconv.Itoa(h.total) + " commits"
	} else if h.count != nil && !h.countAt.IsZero() {
		label = "" // the number is usually about to arrive
	}
	if h.graph != nil {
		if h.loading && h.labelAt.IsZero() {
			label = "Searching…"
		} else if h.loading && len(h.rows) == 0 {
			label = "Matches"
		} else if len(h.rows) == 1 && h.next == nil {
			label = "1 match"
		} else {
			label = strconv.Itoa(len(h.rows)) + " matches"
			if h.next != nil {
				label = strconv.Itoa(len(h.rows)) + "+ matches"
			}
		}
	}
	labelX := 10
	if h.file != "" {
		a.icon(iconTimeline, 16, heading.mid, a.dim)
		labelX = 31
		label = "Timeline"
		a.gitHeaderIcon(a.timelineCloseButton(), iconClose, false)
		b := a.timelineFilterButton()
		right = b.x - 5
		a.gitHeaderIcon(b, iconFilter, h.hideGit || h.hideLocal)
	}
	// The shared panel header has fixed height, even at large sizes.
	header := text
	if a.graphHeader.Face != nil {
		header = &a.graphHeader
	}
	baseline := heading.mid + min(6, a.graphPx(5))
	end := a.label(header, labelX, baseline, label, a.dim)
	if gear.w > 0 {
		a.drawSyncGear(gear)
		if h.base == nil && h.graph == nil && label != "" {
			// The branch can lose its "HEAD →", but keeps some room.
			dot := a.width(header, " · ")
			branch := min(90, a.width(header, strings.TrimPrefix(h.branch, "HEAD ")))
			if status, tint, fetched := a.syncStatus(right - end - dot - branch - 10); status != "" {
				end = a.label(header, end, baseline, " · ", a.dim)
				end = a.drawSyncStatus(end, baseline, status, tint, fetched)
			}
		}
	}
	if space := right - end - 10; a.width(header, title) > space {
		if h.file == "" && h.base == nil {
			title = strings.TrimPrefix(h.branch, "HEAD ")
		}
		title = a.fitName(header, title, space)
	}
	a.label(header, right-a.width(header, title), baseline, title, a.fg)
	heading.finish()
	// The rows start at the moving header but end at the fixed bottom.
	anchor := a.shiftY
	top, bottom := a.drawY(s.top()), a.px(s.top()+s.height)
	body := box{0, s.top(), a.Width, s.height}
	track := a.sidebarTrack(s)
	if track.w > 0 {
		body.w = track.x
	}
	a.clipBand(body, top, bottom)
	hover := -1
	if a.commitHint != nil {
		hover = a.commitHint.index
	} else if a.sidebarHover() {
		hover = a.historyAt(a.mx, a.my)
	}
	if len(h.rows) == 0 && h.loading {
		if h.labelAt.IsZero() {
			a.drawLoading(box{0, s.top(), a.Width, s.height})
		}
	} else if len(h.rows) == 0 {
		label := "No commits yet"
		if h.file != "" {
			label = "No history yet"
		}
		if h.graph != nil {
			label = "No matching commits"
		}
		if h.err != nil {
			label = "History unavailable"
		}
		a.graphNote(10, s.top()+a.graphPx(20), label, a.dim)
	}
	now, offset := time.Now().Unix(), a.historyTextOffset()
	scroll := s.shift(a.scale)
	a.shiftY.logical += scroll.logical
	a.shiftY.physical += scroll.physical
	first := s.index(s.top() - 1)
	last := min(s.count, s.index(s.top()+s.height)+1)
	for row := first; row < last; row++ {
		y := s.origin() + row*s.stride
		i := row
		if h.file != "" {
			item := h.display[row]
			if item.entry < 0 {
				end := a.note(10, y+s.stride/2+4, item.heading, a.dim) + 8
				if end < body.w-8 {
					a.fill(end, y+s.stride/2, body.w-8-end, 1, a.dim.opacity(60))
				}
				continue
			}
			i = item.entry
		}
		if y >= s.top()+s.height {
			break
		}
		c := &h.rows[i]
		current := c.id == h.head
		if h.file != "" {
			current = a.revision != nil && c.id == a.revision.commit.id
		}
		bg := a.pane
		if current {
			bg = a.active
		} else if hover == i || (a.focus == a.commitFocus() || a.focus == "historyQuery") && h.selected == i || c.id == inspected {
			bg = a.hover
		}
		if bg != a.pane {
			a.fill(0, y, a.Width, s.stride, bg)
		}
		if current {
			a.fill(0, y, 2, s.stride, a.blue)
		}
		mid := y + s.stride/2
		if h.file != "" && c.file != nil {
			a.drawTimelineRow(c, mid, body.w)
			continue
		}
		l := a.historyLayoutAt(c, offset)
		if l.avatar == 0 || l.avatar >= graphX {
			age := historyAge(now - c.when)
			if left := graphX - a.graphPx(10) - a.width(text, age); left >= 2 {
				a.graphNote(left, mid+a.graphPx(5), age, a.dim)
			}
		}
		if l.avatar != 0 {
			a.drawAvatar(l.avatar, mid, s.stride, c.author, c.email, c.id)
		}
		tint := a.laneColor(c.lane)
		x := l.hash
		if l.hideHash {
			// The hover card has it.
		} else if n := h.matchedHash(c.id); n > 0 {
			x = a.graphNote(x, mid+a.graphPx(5), c.id[:n], a.searchHit)
			a.graphNote(x, mid+a.graphPx(5), c.id[n:7], tint)
		} else {
			a.graphNote(x, mid+a.graphPx(5), c.id[:7], tint)
		}
		for j, b := range l.labels {
			if b.w == 0 {
				break
			}
			over := i == hover && a.mx >= b.x && a.mx < b.x+b.w
			fg := a.refColor(c.refs[j], tint)
			a.historyBadge(b.x, mid, b.w, min(a.graphPx(20), s.stride-2), bg, fg, h.currentBranch(c.refs[j]) || over)
			a.graphNote(b.x+a.graphPx(historyBadgePad), mid+a.graphPx(5), b.text, fg)
		}
		if l.more.w > 0 {
			a.graphNote(l.more.x, mid+a.graphPx(5), l.more.text, a.dim)
		}
		font := &a.files
		if current {
			font = &a.graphStrong
		}
		a.historySubject(font, l.subject, mid+a.fileBaseline, c.subject, h.match)
	}
	// Edges span two row backgrounds. Include the preceding center even
	// when it is offscreen so the curve enters cleanly at the clip edge.
	columns := a.historyScroll()
	if h.graph == nil && h.file == "" {
		columns.bound()
		a.shiftX = columns.shift(a.scale)
		body.x, body.w = graphX-a.graphPx(7), min(columns.height, offset)+a.graphPx(3)
		a.clipBand(body, top, bottom)
		for i := max(0, first-1); i < last; i++ {
			a.drawHistoryGraph(i, s.origin()+i*s.stride+s.stride/2, s.stride)
		}
		a.shiftX = scrollShift{}
	}
	a.shiftY = scrollShift{}
	if track.w > 0 {
		body.x, body.w = 0, a.Width
		a.clipBand(body, top, bottom)
		active := a.drag == a.commitPane().scrollMode() || a.overSidebar(track)
		inset := a.px(s.arrowHeight() / 2)
		a.drawScrollbarAt(s, a.Width, active, top+inset, bottom-inset)
	}
	a.full()
	if a.historyLanes(s) {
		a.drawHistoryTrack(s, columns)
	}
	a.shiftY = anchor
}

// Return how much of the short hash a commit ID search matched.
func (h *gitHistory) matchedHash(id string) int {
	q := strings.ToLower(h.match.query)
	if q == "" || !strings.HasPrefix(id, q) {
		return 0
	}
	return min(len(q), 7)
}

func (a *app) historySubject(font *face, x, y int, subject string, match matcher) {
	// Color the visible part of each match, even if it runs into the dots.
	draw := func(end int) int {
		at := 0
		for at < end {
			lo, hi := match.next([]byte(subject), at)
			if lo < 0 || lo >= end {
				break
			}
			x = a.label(font, x, y, subject[at:lo], a.fg)
			at = min(hi, end)
			x = a.label(font, x, y, subject[lo:at], a.searchHit)
		}
		return a.label(font, x, y, subject[at:end], a.fg)
	}
	available := (a.clip.w - x - 6) * 64
	dots := a.exactWidth(font, "…")
	if available < dots {
		return
	}
	cut := 0
	for i := 0; i < len(subject); {
		n, w := a.labelUnit(font, subject[i:])
		available -= w
		if available < 0 {
			a.label(font, draw(cut), y, "…", a.dim)
			return
		}
		i += n
		if available >= dots {
			cut = i
		}
	}
	draw(len(subject))
}
