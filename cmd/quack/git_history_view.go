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
	if a.history == nil || a.inspection() != nil || x < 0 || x >= a.Width-splitGrab || a.wantsResults() {
		return -1
	}
	s := a.sidebarList()
	if y < max(s.top(), s.origin()) || y >= s.top()+s.height || a.sidebarTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i >= 0 && i < s.count {
		return i
	}
	return -1
}

func (a *app) historyKey(e event) {
	if v := a.inspection(); v != nil {
		a.inspectorKey(v, e)
		return
	}
	h := a.history
	if len(h.rows) == 0 {
		return
	}
	s := a.sidebarList()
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
		h.selected += e.pageDirection() * s.pageStep()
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
	}
	a.revealRow(s, h.selected, 0)
	if x := a.historyScroll(); x.limit() > 0 {
		a.revealRow(x, h.rows[h.selected].lane, 0)
	}
}

type historyLabel struct {
	x, w int
	text string
}

type historyLayout struct {
	hash, subject int
	labels        [2]historyLabel
	more          historyLabel
}

// Share label geometry between painting and hit testing. Overflow goes
// through the same branch picker as the rest of a shared commit row.
func (a *app) historyLayout(c *historyCommit) historyLayout {
	l := historyLayout{hash: historyGraphX + a.historyColumns()*historyStride}
	x := l.hash + 61
	end := a.Width - scrollW - 3
	n := len(c.refs)
	more := func(count int) historyLabel {
		text := "+" + strconv.Itoa(count)
		return historyLabel{x, a.width(&a.small, text) + 6, text}
	}
	for i, ref := range c.refs {
		space := end - x
		if i >= len(l.labels) || space < 26 {
			break
		}
		if i+1 < len(c.refs) {
			space -= more(n - 1).w
		}
		if space < 24 {
			break
		}
		name := a.fitName(&a.small, ref.name, min(124, max(24, space-38))-8)
		w := a.width(&a.small, name) + 8
		l.labels[i] = historyLabel{x, w, name}
		x += w + 4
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

// Only the metadata line contains branch and hash targets.
func (a *app) historyHitAt(i, x, y int) historyHit {
	s := a.sidebarList()
	if abs(y-(s.origin()+i*s.stride+s.stride/2+18)) > 9 {
		return historyHit{commit: &a.history.rows[i], ref: -1}
	}
	return a.historyTarget(i, x)
}

func (a *app) historyTarget(i, x int) historyHit {
	c := &a.history.rows[i]
	l := a.historyLayout(c)
	ref := -1
	for j, label := range l.labels {
		if x >= label.x && x < label.x+label.w {
			ref = j
		}
	}
	return historyHit{c, ref, x >= l.hash-2 && x < l.hash+58, l.more.w > 0 && x >= l.more.x && x < l.subject}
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
	h := a.history
	c := &h.rows[i]
	x := func(lane int) int { return historyGraphX + lane*historyStride - a.shiftX.logical }
	first := max(0, a.shiftX.logical/historyStride-1)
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
	if c.id == h.head {
		a.rounded(box{cx - 6, mid - 6, 12, 12}, 6, color)
		a.rounded(box{cx - 4, mid - 4, 8, 8}, 4, a.active)
	}
	a.rounded(box{cx - 3, mid - 3, 6, 6}, 3, color)
}

func (a *app) drawHistory(s scrollList) {
	if v := a.inspection(); v != nil {
		a.drawInspector(v, s)
		return
	}
	h := a.history
	s.bound()
	a.fill(0, s.header, a.Width-1, s.inset, a.pane.mix(a.fg, 13))
	right := a.Width - 10
	title := "HEAD → " + h.branch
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
	}
	if h.graph != nil {
		if h.loading {
			label = "Searching…"
		} else if len(h.rows) == 1 && h.next == nil {
			label = "1 match"
		} else {
			label = strconv.Itoa(len(h.rows)) + " matches"
			if h.next != nil {
				label = strconv.Itoa(len(h.rows)) + "+ matches"
			}
		}
	}
	end := a.text(12, s.header+19, label, a.fg)
	if space := right - end - 10; a.width(&a.small, title) > space {
		if h.file == "" && h.base == nil {
			title = strings.TrimPrefix(h.branch, "HEAD ")
		}
		title = a.fitName(&a.small, title, space)
	}
	a.note(right-a.width(&a.small, title), s.header+18, title, a.dim)
	a.clip = box{0, s.top(), a.Width - 1, s.height}
	track := a.sidebarTrack(s)
	if track.w > 0 {
		a.clip.w = track.x
	}
	hover := -1
	if a.sidebarHover() {
		hover = a.historyAt(a.mx, a.my)
	}
	if len(h.rows) == 0 {
		label := "No commits yet"
		if h.graph != nil {
			label = "No matching commits"
		}
		if h.loading {
			label = "Loading history…"
		} else if h.err != nil {
			label = "History unavailable"
		}
		a.note(10, s.top()+20, label, a.dim)
	}
	now := time.Now().Unix()
	a.shiftY = s.shift(a.scale)
	first := s.index(s.top() - 1)
	last := min(len(h.rows), s.index(s.top()+s.height)+1)
	for i := first; i < last; i++ {
		y := s.origin() + i*s.stride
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
		} else if hover == i || (a.focus == "tree" || a.focus == "historyQuery") && h.selected == i {
			bg = a.hover
		}
		if bg != a.pane {
			a.fill(0, y, a.Width-1, s.stride, bg)
		}
		if current {
			a.fill(0, y, 2, s.stride, a.blue)
		}
		mid := y + s.stride/2
		age := historyAge(now - c.when)
		a.note(max(5, historyGraphX-10-a.width(&a.small, age)), mid+4, age, a.dim)
		l := a.historyLayout(c)
		tint := a.laneColor(c.lane)
		a.historySubject(l.hash, mid, c.subject)
		mid += 18
		a.note(l.hash, mid+4, c.id[:7], tint)
		for j, b := range l.labels {
			if b.w == 0 {
				break
			}
			fill := bg.mix(tint, 35)
			if c.refs[j].name == h.branch && !c.refs[j].remote || i == hover && a.mx >= b.x && a.mx < b.x+b.w && abs(a.my-mid) <= 9 {
				fill = bg.mix(tint, 65)
			}
			a.rounded(box{b.x, mid - 9, b.w, 18}, 4, fill)
			a.note(b.x+4, mid+4, b.text, tint)
		}
		if l.more.w > 0 {
			a.note(l.more.x, mid+4, l.more.text, a.dim)
		}
		if l.subject < a.clip.w-18 {
			a.note(l.subject, mid+4, a.fitLabel(&a.small, c.author, a.clip.w-l.subject-6, ellipsisEnd), a.dim)
		}
	}
	// Edges span two row backgrounds. Include the preceding center even
	// when it is offscreen so the curve enters cleanly at the clip edge.
	columns := a.historyScroll()
	if h.graph == nil {
		columns.bound()
		a.shiftX = columns.shift(a.scale)
		a.clip.x, a.clip.w = historyGraphX-7, columns.height+3
		for i := max(0, first-1); i < last; i++ {
			a.drawHistoryGraph(i, s.origin()+i*s.stride+s.stride/2, s.stride)
		}
		a.shiftX = scrollShift{}
	}
	a.shiftY = scrollShift{}
	a.clip.x, a.clip.w = 0, a.Width-1
	a.drawScrollbar(s, a.Width, a.drag == "sideScroll" || a.sidebarHover() && track.has(a.mx, a.my))
	a.full()
	if columns.limit() > 0 {
		a.drawHistoryTrack(s, columns)
	}
}

// Prefer two complete lines over an ellipsis in the middle of the subject.
func (a *app) historySubject(x, mid int, subject string) {
	room := a.clip.w - x - 6
	if room <= 0 {
		return
	}
	first, rest := a.commitLine(subject, room, &a.ui)
	if rest == "" {
		a.text(x, mid-4, first, a.fg)
		return
	}
	a.text(x, mid-13, first, a.fg)
	second, tail := a.commitLine(rest, room, &a.ui)
	if tail != "" {
		second = a.fitLabel(&a.ui, second+"…", room, ellipsisEnd)
	}
	a.text(x, mid+4, second, a.fg)
}

func (a *app) historyHint(c *historyCommit) {
	info := c.id + "  ·  " + c.author
	if c.file != nil {
		info = c.file.path + "  ·  " + info
	}
	if len(c.refs) > 0 {
		var names []string
		for _, ref := range c.refs {
			names = append(names, ref.name)
		}
		info = strings.Join(names, ", ") + "  ·  " + info
	}
	w := min(a.w-16, max(a.width(&a.ui, c.subject), a.width(&a.small, info))+24)
	x, y := min(a.Width+5, a.w-w-8), clamp(a.my-27, 8, a.h-65)
	a.panel(box{x, y, w, 56}, 7)
	a.text(x+12, y+22, a.fitName(&a.ui, c.subject, w-24), a.fg)
	a.note(x+12, y+42, a.fitName(&a.small, info, w-24), a.dim)
}
