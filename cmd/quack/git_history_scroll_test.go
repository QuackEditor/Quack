package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHistoryWideGraph(t *testing.T) {
	root, _ := gitFixture(t)
	const count = 300
	var src strings.Builder
	src.WriteString("commit refs/heads/test/main\nmark :1\ncommitter Quack <test@example.org> 1700000000 +0000\ndata 4\nbase\n\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&src, "commit refs/heads/topic-%03d\ncommitter Quack <test@example.org> %d +0000\ndata 3\ntip\nfrom :1\n\n", i, 1700000001+i)
	}
	_, err := gitRun(context.Background(), root, src.String(), "fast-import", "--quiet")
	must(t, err)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	h := a.history
	if h.columns != historyPage {
		t.Fatal("first page", h.columns)
	}
	h.row = historyPage - 4
	a.pollHistory()
	waitHistory(t, a)
	if h.columns != count || len(h.rows) != count+1 {
		t.Fatal("lost branch tips", h.columns, len(h.rows))
	}
	base := h.rows[count]
	for i := 0; i < count; i++ {
		row := h.rows[i]
		if row.lane != i || len(row.parents) != 1 || row.parents[0] != i {
			t.Fatalf("tip %d in lane %d, parents %v", i, row.lane, row.parents)
		}
		bit := uint32(1) << (i % 32)
		if i > 0 && base.paths(i/32).joins&bit == 0 {
			t.Fatalf("lane %d did not join the common base", i)
		}
		if i+1 < count && h.rows[i+1].paths(i/32).through&bit == 0 {
			t.Fatalf("missing continuation in lane %d", i)
		}
	}
}

func TestHistoryGraphScroll(t *testing.T) {
	a := scrollApp()
	a.Width, a.h, a.focus = 444, 560, "tree"
	prepareStatusPainter(a)
	h := &gitHistory{columns: 300, rows: make([]historyCommit, 300), query: &input{}}
	a.history = h
	for i := range h.rows {
		h.rows[i].lane = i
	}
	h.rows[0].refs = []historyRef{{name: "topic"}}
	before := a.historyLayout(&h.rows[0])
	s := a.historyScroll()
	rows := a.sidebarList()
	track, thumb := a.historyTrack(rows, s)
	y := thumb.y + thumb.h/2
	if a.historyAt(thumb.x, y) != -1 || rows.top()+rows.height != track.y {
		t.Fatal("track overlaps a commit")
	}
	a.mouse(event{kind: evDown, x: thumb.x + 1, y: y, button: 1})
	a.mouse(event{kind: evMouse, x: track.x + track.w, y: y})
	a.mouse(event{kind: evUp, x: track.x + track.w, y: y, button: 1})
	if s.offset() != s.limit() || h.row != 0 || a.drag != "" || h.inspect != nil {
		t.Fatal("drag did not reach the last lane", h.col, h.row, a.drag)
	}
	if a.historyLayout(&h.rows[0]) != before || a.historyTarget(0, before.labels[0].x).ref != 0 || !a.historyTarget(0, before.hash).hash {
		t.Fatal("commit text or hit regions moved with the graph")
	}
	press(a, "Home", 0)
	if s.destination() != 0 {
		t.Fatal("Home did not reveal first lane")
	}
	press(a, "End", 0)
	if s.destination() != float64(s.limit()) || h.selected != 299 {
		t.Fatal("End did not reveal last lane")
	}
	press(a, "Left", 0)
	if s.destination() != float64(s.limit()-historyStride) {
		t.Fatal("Left should move by one lane")
	}
	a.stopScroll()
	h.col, h.row = 0, 0
	a.prefs.ScrollSpeed = 0
	now := time.Now()
	a.scrollAt(event{x: 45, y: rows.top() + 10, dx: 1, continuous: true}, now)
	if s.offset() != wheelPixels || h.row != 0 || a.doc().col != 0 {
		t.Fatal("trackpad moved another view", h.col, h.row)
	}
	a.scrollAt(event{x: 45, y: rows.top() + 10, dy: -1, shift: true, continuous: true}, now.Add(time.Second))
	if s.offset() != 2*wheelPixels || h.row != 0 {
		t.Fatal("Shift+wheel missed graph", h.col, h.row)
	}
	a.scrollAt(event{x: 45, y: rows.top() + 10, dy: -1, continuous: true}, now.Add(2*time.Second))
	if rows.offset() != wheelPixels || s.offset() != 2*wheelPixels {
		t.Fatal("vertical gesture moved the graph")
	}
	a.Width = 9000
	resized := a.historyScroll()
	resized.bound()
	if h.col != 0 || resized.limit() != 0 || a.sidebarList().height != rows.height+historyTrackHeight {
		t.Fatal("resizing to fit kept the scroll offset or track")
	}
}

func TestHistoryLaneMinimap(t *testing.T) {
	a := scrollApp()
	a.Width, a.h, a.focus = 300, 560, "tree"
	prepareStatusPainter(a)
	a.disks[3] = box{w: 6, h: 6}
	const count = 18
	h := &gitHistory{columns: count, rows: make([]historyCommit, 200), query: &input{}, next: make(chan struct{})}
	a.history = h
	for i := range h.rows {
		h.rows[i].lane = 1
	}
	h.rows[0].parents = []int{1, 12}
	h.rows[199].lane = 5 // off screen
	s, rows := a.historyScroll(), a.sidebarList()
	track, thumb := a.historyTrack(rows, s)
	bars := func() (colors []ink) {
		a.list = nil
		a.drawHistoryTrack(rows, s)
		for _, q := range a.list {
			if int(q.y) == track.y+5 && int(q.w) <= 2 {
				colors = append(colors, q.color)
				if int(q.x) < track.x || int(q.x+q.w) > track.x+track.w {
					t.Fatal("a bar is outside the track", q)
				}
			}
		}
		return colors
	}
	got := bars()
	bright := 0
	for _, c := range got {
		if c == a.laneColor(1) || c == a.laneColor(12) {
			bright++
		}
	}
	if len(got) != count || bright != 2 {
		t.Fatal("expected a bar for each lane, bright for those on screen", len(got), bright)
	}
	if shown := s.height / historyStride; abs(thumb.w*count-track.w*shown) > count {
		t.Fatal("the thumb does not cover the lanes in view", thumb.w, track.w, shown)
	}
	for _, columns := range []int{60, 300, 2000} {
		h.columns = columns
		s = a.historyScroll()
		h.col = position(s.limit())
		track, thumb = a.historyTrack(rows, s)
		if n := len(bars()); n == 0 || n > track.w+2 || thumb.w < minHistoryThumb || thumb.x+thumb.w != track.x+track.w {
			t.Fatal("wrong minimap", columns, n, track, thumb)
		}
		h.col = 0
	}
}

func TestHistoryBranchExpandsWithSidebar(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	for _, name := range []string{"codex/mac-live-resize", "codex/mac-window-redraw"} {
		c := historyCommit{refs: []historyRef{{name: name}}}
		a.history = &gitHistory{columns: 7, rows: []historyCommit{c}}
		previous := 0
		for width := 240; width <= 440; width++ {
			a.Width = width
			l := a.historyLayout(&c)
			b := l.labels[0]
			if b.w < previous || b.x+b.w >= l.subject || l.subject > a.Width-scrollW {
				t.Fatalf("sidebar %d: badge %v after width %d, subject at %d", a.Width, b, previous, l.subject)
			}
			previous = b.w
		}
		l := a.historyLayout(&c)
		b := l.labels[0]
		if b.text != name || a.historyTarget(0, b.x+b.w-1).ref != 0 || a.historyTarget(0, l.subject).ref != -1 {
			t.Fatal("expected the full branch name and matching hit area", l)
		}
	}
}

func TestHistoryBranchSharesRowWithSubject(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	name := "refactor/shared-editor-behavior"
	c := historyCommit{subject: "style: match the terminal tab row to the file tree background", refs: []historyRef{{name: name}}}
	a.history = &gitHistory{columns: 1, rows: []historyCommit{c}}
	for _, mode := range []string{avatarOff, avatarLocal} {
		a.prefs.GitAvatars = mode
		for width := 150; width <= 700; width++ {
			a.Width = width
			l := a.historyLayout(&c)
			b := l.labels[0]
			half := (width - scrollW - 6 - b.x) / 2
			if b.text == "" || l.subject-b.x > half || l.subject-b.x < half-10 && b.text != name {
				t.Fatalf("width %d, avatars %s: expected branch and subject to share %d pixels each, got %+v", width, mode, half, l)
			}
			if a.historyTarget(0, b.x+b.w-1).ref != 0 || a.historyTarget(0, l.subject).ref != -1 {
				t.Fatal("badge hit area", l)
			}
		}
	}
	a.Width = 400
	c.refs = append(c.refs, historyRef{name: "second"}, historyRef{name: "third"})
	l := a.historyLayout(&c)
	if l.more.text != "+2" || l.subject-l.labels[0].x > a.Width-scrollW-6-l.subject {
		t.Fatal("overflow displaced subject", l)
	}
	c.refs = []historyRef{{name: "main"}}
	l = a.historyLayout(&c)
	if l.labels[0].text != "main" || l.subject != l.labels[0].x+l.labels[0].w+4 {
		t.Fatal("short branch wasted space", l)
	}
}

func TestHistorySharedRefWidth(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.Width = 444
	c := historyCommit{refs: make([]historyRef, 300)}
	for i := range c.refs {
		c.refs[i].name = fmt.Sprintf("topic-%03d", i)
	}
	a.history = &gitHistory{columns: 1, rows: []historyCommit{c}}
	l := a.historyLayout(&c)
	end := l.more.x + a.width(&a.small, l.more.text)
	if l.more.text != "+298" || end >= l.subject || !a.historyTarget(0, end-1).more || a.historyTarget(0, l.subject).more || a.historyScroll().limit() != 0 {
		t.Fatal("branch count overlaps subject or is not clickable", l)
	}
}

func TestHistoryGraphClipsLanes(t *testing.T) {
	a := scrollApp()
	a.Width, a.h = 444, 560
	prepareStatusPainter(a)
	var graph historyGraph
	h := &gitHistory{columns: 300, rows: make([]historyCommit, 301)}
	a.history = h
	for i := range h.rows {
		h.rows[i].id = fmt.Sprint(i)
		if i < 300 {
			graph.connect(&h.rows[i], "300")
		} else {
			graph.connect(&h.rows[i], "")
		}
	}
	if len(graph) != 0 {
		t.Fatal("empty columns retained past common ancestor")
	}
	s := a.historyScroll()
	a.clip = box{historyGraphX - 7, 0, s.height + 3, a.h}
	// Pan beyond the first two 32-bit words. Each continuing branch
	// still occupies one column and no offscreen dot stacks at the edge.
	h.col = 70
	a.shiftX = s.shift(a.scale)
	a.drawHistoryGraph(250, 40, 22)
	if len(a.list) != a.historyColumns() {
		t.Fatalf("got %d lines for %d columns", len(a.list), a.historyColumns())
	}
	for i, q := range a.list {
		if int(q.x) != historyGraphX+i*historyStride-1 || q.color != a.laneColor(70+i) {
			t.Fatalf("lane %d drawn at wrong position or color: %+v", 70+i, q)
		}
	}
}

func TestHistoryTextFollowsGraph(t *testing.T) {
	a := scrollApp()
	a.Width, a.h, a.focus = 444, 560, "tree"
	prepareStatusPainter(a)
	h := &gitHistory{columns: 8, rows: make([]historyCommit, 200), query: &input{}}
	a.history = h
	h.rows[100].lane = 6
	left, full := a.graphPx(historyGraphX), 7*historyStride
	if full > a.historyGraphWidth() {
		t.Fatal("the sidebar is too narrow for this test")
	}
	s := a.sidebarList()
	previous, widest := historyStride, 0
	for px := 0; px <= s.limit(); px++ {
		s.moveTo(px)
		offset := a.historyTextOffset()
		if abs(offset-previous) > full/s.stride+1 {
			t.Fatal("the text jumped", px, previous, offset)
		}
		previous, widest = offset, max(widest, offset)
		y := s.origin() + 100*s.stride
		if y+s.stride > s.top() && y < s.top()+s.height && offset != full {
			t.Fatal("the text covers a visible path", px, offset)
		}
		if a.historyLayout(&h.rows[0]).avatar != a.historyLayout(&h.rows[100]).avatar ||
			a.historyLayout(&h.rows[0]).hash != a.historyLayout(&h.rows[100]).hash {
			t.Fatal("rows are not aligned", px)
		}
	}
	if previous != historyStride || widest != full || a.historyLayout(&h.rows[0]).hash < left+historyStride {
		t.Fatal("the text did not return to the graph", previous, widest)
	}
}
