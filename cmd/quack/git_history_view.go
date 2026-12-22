package main

import (
	"image"
	"math"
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
}

type historyLabel struct {
	x, w int
	text string
}

type historyLayout struct {
	hash, subject int
	labels        [2]historyLabel
	more          int
}

const historyGraphX = 43

func (a *app) historyColumns() int {
	return clamp(a.history.columns, 1, min(23, max(1, (a.Width-138)/11)))
}

// Share label geometry between painting and hit testing. Overflow goes
// through the same branch picker as the rest of a shared commit row.
func (a *app) historyLayout(c *historyCommit) historyLayout {
	l := historyLayout{hash: historyGraphX + a.historyColumns()*11}
	x := l.hash + 61
	end := a.Width - scrollW - 3
	for i, ref := range c.refs {
		space := end - x
		if i >= len(l.labels) || space < 26 {
			break
		}
		if i+1 < len(c.refs) {
			space -= 25
		}
		if space < 24 {
			break
		}
		name := a.fitName(&a.small, ref.name, min(124, max(24, space-38))-8)
		w := a.width(&a.small, name) + 8
		l.labels[i] = historyLabel{x, w, name}
		x += w + 4
	}
	n := len(c.refs)
	for _, label := range l.labels {
		if label.w > 0 {
			n--
		}
	}
	if n > 0 {
		l.more = n
		x += 24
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
	c := &a.history.rows[i]
	l := a.historyLayout(c)
	ref := -1
	for j, label := range l.labels {
		if x >= label.x && x < label.x+label.w {
			ref = j
		}
	}
	return historyHit{c, ref, x >= l.hash-2 && x < l.hash+58, l.more > 0 && x >= l.subject-24 && x < l.subject}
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
	c := historyCurve{to - from, bottom - top}
	b, ok := p.historyBends[c]
	if !ok {
		if p.historyBends == nil {
			p.historyBends = make(map[historyCurve]box)
		}
		b = p.cacheMask(c.mask(pen))
		p.historyBends[c] = b
	}
	p.emit(min(from, to)-pen/2, top, b.w, b.h, b.x, b.y, tint)
}

func (a *app) drawHistoryGraph(i, mid, stride int) {
	h := a.history
	c := &h.rows[i]
	columns := a.historyColumns()
	x := func(lane int) int { return historyGraphX + min(lane, columns-1)*11 }
	top, bottom := a.drawY(mid), a.drawY(mid+stride)
	edge := func(from, lane int) {
		to := lane
		if i+1 < len(h.rows) && h.rows[i+1].joins&(1<<lane) != 0 {
			to = h.rows[i+1].lane
		}
		a.historyEdge(a.drawX(x(from)), a.drawX(x(to)), top, bottom, a.laneColor(lane))
	}
	for j := 0; j < columns; j++ {
		if c.through&(1<<j) != 0 {
			edge(j, j)
		}
	}
	for _, lane := range c.parents {
		edge(c.lane, lane)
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
	a.fill(0, s.header, a.Width-1, s.inset, a.top)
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
	label := "COMMITS"
	if h.total == 1 {
		label = "1 COMMIT"
	} else if h.total >= 0 {
		label = strconv.Itoa(h.total) + " COMMITS"
	}
	if h.graph != nil {
		if h.loading {
			label = "SEARCHING…"
		} else if len(h.rows) == 1 && h.next == nil {
			label = "1 MATCH"
		} else {
			label = strconv.Itoa(len(h.rows)) + " MATCHES"
			if h.next != nil {
				label = strconv.Itoa(len(h.rows)) + "+ MATCHES"
			}
		}
	}
	end := a.note(10, s.header+15, label, a.dim)
	if space := right - end - 10; a.width(&a.small, title) > space {
		if h.file == "" && h.base == nil {
			title = strings.TrimPrefix(h.branch, "HEAD ")
		}
		title = a.fitName(&a.small, title, space)
	}
	a.note(right-a.width(&a.small, title), s.header+15, title, a.fg)
	a.clip = box{0, s.top(), a.Width - 1, s.height}
	track := a.sidebarTrack(s)
	if track.w > 0 {
		a.clip.w = track.x
	}
	hover := -1
	if a.drag == "" && !a.popupOpen() && !a.confirming() {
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
		a.note(l.hash, mid+4, c.id[:7], tint)
		for j, b := range l.labels {
			if b.w == 0 {
				break
			}
			fill := bg.mix(tint, 35)
			if c.refs[j].name == h.branch && !c.refs[j].remote || i == hover && a.mx >= b.x && a.mx < b.x+b.w {
				fill = bg.mix(tint, 65)
			}
			a.rounded(box{b.x, mid - 9, b.w, 18}, 4, fill)
			a.note(b.x+4, mid+4, b.text, tint)
		}
		if l.more > 0 {
			a.note(l.subject-24, mid+4, "+"+strconv.Itoa(l.more), a.dim)
		}
		a.historySubject(l.subject, mid+4, c.subject)
	}
	// Edges span two row backgrounds. Include the preceding center even
	// when it is offscreen so the curve enters cleanly at the clip edge.
	for i := max(0, first-1); h.graph == nil && i < last; i++ {
		a.drawHistoryGraph(i, s.origin()+i*s.stride+s.stride/2, s.stride)
	}
	a.shiftY = scrollShift{}
	a.clip.w = a.Width - 1
	a.drawScrollbar(s, a.Width, a.drag == "sideScroll" || track.has(a.mx, a.my))
	a.full()
}

func (a *app) historySubject(x, y int, subject string) {
	available := a.clip.w - x - 6
	dots := a.width(&a.small, "…")
	if available < dots {
		return
	}
	cut := 0
	for i := 0; i < len(subject); {
		n, w := a.labelUnit(&a.small, subject[i:])
		available -= w
		if available < 0 {
			x = a.note(x, y, subject[:cut], a.fg)
			a.note(x, y, "…", a.dim)
			return
		}
		i += n
		if available >= dots {
			cut = i
		}
	}
	a.note(x, y, subject, a.fg)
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
