package main

import (
	"math"
	"slices"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTerminalViewport(t *testing.T) {
	p := &termPane{row: 12.375, history: 100, requested: 88, serial: 3}
	p.update(tb.Frame{History: 100, Offset: 65, Rows: 10, Serial: 3})
	if p.row != 35.375 {
		t.Fatal("fraction lost", p.row)
	}
	p.update(tb.Frame{History: 101, Offset: 66, Rows: 10, Serial: 3})
	if p.row != 35.375 {
		t.Fatal("output moved anchor", p.row)
	}
	p.update(tb.Frame{History: 101, Offset: 0, Rows: 10, Serial: 2})
	if p.row != 35.375 {
		t.Fatal("stale frame moved anchor")
	}
	p.update(tb.Frame{History: 101, Offset: 0, Rows: 10, Serial: 3})
	if p.row != 101 {
		t.Fatal("not following")
	}
}
func TestTerminalFocus(t *testing.T) {
	for _, mode := range keyboardModes {
		a := problemsApp(t)
		a.prefs.KeyboardMode = mode
		p := &termPane{id: 1}
		tab := &termSection{tabs: []*termPane{p}, active: p}
		a.term = &terminalPanel{visible: true, current: tab, sections: []*termSection{tab}, send: make(chan tb.Request, 16)}
		a.focus = "terminal"
		a.key(event{kind: evKey, key: "P", ctrl: true, shift: true})
		if a.picker == nil || len(a.term.send) != 0 {
			t.Fatalf("%s did not reserve the command palette shortcut", mode)
		}
		a.key(event{kind: evKey, key: "Escape"})
		if mode == vimMode && a.picker != nil {
			// The first Escape leaves insert mode in the palette field.
			a.key(event{kind: evKey, key: "Escape"})
		}
		if a.terminalInput() != p {
			t.Fatalf("%s lost terminal focus after dismissing the palette", mode)
		}
		for _, key := range []string{"C", "W", "P", "Escape"} {
			a.key(event{kind: evKey, key: key, ctrl: key != "Escape"})
			select {
			case q := <-a.term.send:
				if q.Op != "key" || q.Text != key {
					t.Fatal(q)
				}
			default:
				t.Fatalf("%s captured %s", mode, key)
			}
		}
		a.key(event{kind: evKey, key: "A"})
		a.typed("a")
		select {
		case q := <-a.term.send:
			if q.Op != "text" || q.Text != "a" {
				t.Fatal(q)
			}
		default:
			t.Fatal("missing text")
		}
		a.key(event{kind: evKey, key: "`", ctrl: true})
		if a.termVisible() || a.focus == "terminal" {
			t.Fatal("terminal still focused")
		}
		a.toggleTerminalPanel()
		if a.terminalInput() != p {
			t.Fatal("lost hidden session")
		}
	}
}

func TestTerminalSplitArrowAndDragCleanup(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{send: make(chan tb.Request, 16)}
	a.newTerminal("", false, false)
	a.newTerminal("", false, true)
	a.drawProblems()
	left := a.term.sections[0].active
	left.history = 500
	left.rows = 10
	b := left.area
	s := a.termScroll(left)
	ax, ay := b.x+b.w-scrollW/2, s.top()+4
	a.mouse(event{kind: evDown, button: 1, x: ax, y: ay})
	a.mouse(event{kind: evMouse, x: ax + 1, y: ay})
	if a.arrow.button != 1 {
		t.Fatalf("split terminal arrow hold lost on motion: button=%d hit=%v", a.arrow.button, a.arrow.hit)
	}
	a.mouse(event{kind: evUp, button: 1, x: ax + 1, y: ay})

	// Right-clicking mid-selection clears a.drag before opening the menu.
	cx, cy := b.x+20, b.y+20
	a.mouse(event{kind: evDown, button: 1, x: cx, y: cy})
	if a.drag != "termSelect" {
		t.Fatalf("expected termSelect drag, got %q", a.drag)
	}
	a.mouse(event{kind: evDown, button: 3, x: cx, y: cy})
	if a.drag != "" {
		t.Fatalf("right-click menu left drag active: %q", a.drag)
	}
	a.treeMenu = nil

	// Hiding the terminal mid-drag clears a.drag.
	a.mouse(event{kind: evDown, button: 1, x: cx, y: cy})
	if a.drag != "termSelect" {
		t.Fatalf("expected termSelect drag, got %q", a.drag)
	}
	a.hideTerminal()
	if a.drag != "" {
		t.Fatalf("hideTerminal left drag active: %q", a.drag)
	}
}

func TestTerminalPalette(t *testing.T) {
	a := problemsApp(t)
	for i := range themes {
		a.palette = &themes[i]
		for j, want := range []ink{a.bg, a.red, a.green, a.gold, a.blue, a.purple, a.teal, a.fg, a.dim} {
			if got := a.termColor(tb.Palette + uint32(j)); got != want {
				t.Fatalf("%s ANSI %d = %x, want %x", a.name, j, got, want)
			}
		}
		if a.termColor(0x123457) != 0x123456 || a.termColor(tb.Palette+196) != 0xff0000 {
			t.Fatal("explicit colors changed")
		}
	}
}

func TestTerminalScrollDuringResize(t *testing.T) {
	p := termPane{row: 47.75, history: 100, requested: 50, serial: 4}
	p.update(tb.Frame{History: 200, Offset: 100, Rows: 10, Serial: 4})
	if p.row != 97.75 {
		t.Fatal("lost scroll while waiting for resize", p.row)
	}
}

func TestTerminalPhysicalAnchor(t *testing.T) {
	p := termPane{row: 49235.99999999999}
	if p.firstVisible(15, 1) != 49236 {
		t.Fatal("anchored an invisible row")
	}
	p.row = 49235.975
	if p.firstVisible(15, 1) != 49236 || p.firstVisible(15, 2) != 49235 {
		t.Fatal("anchor does not match pixel snapping")
	}
}

func TestTerminalTabClose(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{id: 1, running: true}
	q := &termPane{id: 2, running: true, shown: true}
	r := &termPane{id: 3, running: true, shown: true}
	first := &termSection{tabs: []*termPane{p, q}, active: q}
	active := &termSection{tabs: []*termPane{r}, active: r}
	panel := &terminalPanel{sections: []*termSection{first, active}, current: active, visible: true, send: make(chan tb.Request, 4), stop: make(chan struct{})}
	a.term = panel
	a.closeTerminal(first, p)
	if len(panel.sections) != 2 || first.active != q || !q.shown {
		t.Fatal("closing a background tab disturbed visible shells")
	}
	a.closeTerminal(first, q)
	if len(panel.sections) != 1 || panel.current != active || !r.shown || len(panel.send) != 2 {
		t.Fatal("closing a background split disturbed active session")
	}
	for _, id := range []int{1, 2} {
		if q := <-panel.send; q.Op != "close" || q.ID != id {
			t.Fatal(q)
		}
	}
	a.closeTerminal(active, r)
	select {
	case <-panel.stop:
	default:
		t.Fatal("last tab did not stop helper")
	}
	if !a.termVisible() || a.term.current != nil || a.term.send != nil || a.terminalInput() != nil || a.problemsList().pos != nil {
		t.Fatal("last tab should leave only the dock")
	}
	a.drawProblems()
	bar := a.terminalBar()
	click := func(x int) { a.mouse(event{kind: evDown, x: x, y: bar.y + 5, button: 1}) }
	click(bar.x + bar.w - 2*bar.h + 5)
	if a.term.current != nil || a.offers(command{id: splitTerm}) {
		t.Fatal("split available in empty dock")
	}
	click(bar.x + bar.w - 5)
	if a.terminalInput() == nil || len(a.term.sections) != 1 || !a.offers(command{id: splitTerm}) {
		t.Fatal("plus did not reopen a terminal")
	}
}

func TestTerminalScrollbarRelease(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{area: box{300, 450, 600, 200}, cols: 70, rows: 10, history: 1000}
	tab := &termSection{tabs: []*termPane{p}, active: p}
	a.term = &terminalPanel{sections: []*termSection{tab}, current: tab, visible: true}
	s := a.termScroll(p)
	top, h := s.thumbAt(0)
	e := event{kind: evDown, x: 898, y: top + h/2, button: 1}
	if !a.terminalMouse(e) || a.drag != "problemScroll" || a.dragButton != 1 {
		t.Fatal("scrollbar did not capture the initiating button", a.drag, a.dragButton)
	}
	e.kind = evUp
	a.mouse(e)
	if a.drag != "" {
		t.Fatal("scrollbar kept capturing tab clicks", a.drag)
	}
}

func TestTerminalLeaveTabHover(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{cols: 70, rows: 6}
	tab := &termSection{tabs: []*termPane{p}, active: p}
	a.term = &terminalPanel{visible: true, current: tab, sections: []*termSection{tab}}
	bar := a.terminalBar()
	p.area = box{bar.x, bar.y + bar.h + 1, bar.w, 100}
	a.mx, a.my = bar.x+90, bar.y+10
	a.paint = false
	a.mouse(event{kind: evMouse, x: a.mx, y: p.area.y + 10})
	if !a.paint {
		t.Fatal("hover remained after moving into terminal text")
	}
}

func TestTerminalTabTitles(t *testing.T) {
	a := problemsApp(t)
	local := &termPane{}
	remote := &termPane{start: tb.Request{SSH: []string{"host"}}}
	if icon, label := local.tabLabel(); icon != iconMonitor || label != "Local" {
		t.Fatal(icon, label)
	}
	if icon, label := remote.tabLabel(); icon != iconRemote || label != "Remote" {
		t.Fatal(icon, label)
	}
	title := "/work/quackeditor/quack/cmd/quack-term"
	remote.frame.Title = title
	if icon, label := remote.tabLabel(); icon != iconRemote || label != title {
		t.Fatal(icon, label)
	}
	first, second := local, remote
	section := &termSection{tabs: []*termPane{first, second}, active: second}
	a.term = &terminalPanel{visible: true, sections: []*termSection{section}, current: section}
	bar := a.terminalBar()
	need := func(s string) int { return max(minToolLabelWidth, toolIconSpace+a.width(&a.small, s)+30) + bar.h }
	bar.w = need("Local") + need(title) + 2*bar.h + termToolMargin
	a.layoutTerminalTabs(a.term.current, bar, 15)
	if second.header.w < need(title) || second.header.x != first.close.x+bar.h || second.close.x+bar.h > bar.x+termTabSpace(bar) {
		t.Fatal("title clipped despite available space", first.header, second.header)
	}
	bar.w -= 75
	a.layoutTerminalTabs(a.term.current, bar, 15)
	if first.header.w < need("Local") || second.close.x+bar.h > bar.x+termTabSpace(bar) {
		t.Fatal("unbalanced tabs", first.header, second.header)
	}
}

func TestTerminalTabPointer(t *testing.T) {
	a := problemsApp(t)
	a.win = &window{}
	p := &termPane{cols: 70, rows: 6}
	tab := &termSection{active: p, tabs: []*termPane{p}}
	a.term = &terminalPanel{visible: true, current: tab, sections: []*termSection{tab}}
	bar := a.terminalBar()
	p.area = box{bar.x, bar.y + bar.h + 1, bar.w, 120}
	a.layoutTerminalTabs(a.term.current, bar, 15)
	move := func(x, y, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != want {
			t.Fatalf("pointer at %d,%d = %d, want %d", x, y, a.win.cursor, want)
		}
	}
	edge := p.area.x + p.area.w - scrollW
	move(edge, p.area.y+10, cursorText)
	p.history = 100
	move(edge-1, p.area.y+10, cursorText)
	a.paint = false
	move(edge, p.area.y+10, cursorArrow)
	if !a.paint {
		t.Fatal("entering terminal scrollbar did not repaint")
	}
	a.paint = false
	move(edge-1, p.area.y+10, cursorText)
	if !a.paint {
		t.Fatal("leaving terminal scrollbar did not repaint")
	}
	move(bar.x+40, p.area.y+10, cursorText)
	move(p.header.x+20, bar.y+5, cursorHand)
	move(bar.x+bar.w-1, bar.y+5, cursorArrow)
	move(p.close.x+5, bar.y+5, cursorHand)
	move(bar.x+45, p.area.y+15, cursorText)
	move(termTool(bar, 1).x+3, bar.y+3, cursorHand)
}

func TestTerminalClickOutside(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{cols: 70, rows: 6}
	tab := &termSection{active: p, tabs: []*termPane{p}}
	a.term = &terminalPanel{visible: true, current: tab, sections: []*termSection{tab}, send: make(chan tb.Request, 16)}
	bar := a.terminalBar()
	p.area = box{bar.x, bar.y + bar.h + 1, bar.w, 120}
	a.layoutTerminalTabs(a.term.current, bar, 15)
	a.focus = "terminal"
	click := func(x, y int) {
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	}
	click(bar.x+bar.w-1, bar.y+5)
	if a.focus != "code" || !a.termVisible() || a.term.current.active != p {
		t.Fatal("clicking empty tab space should leave the terminal visible and unfocused")
	}
	click(p.header.x+10, bar.y+5)
	if a.terminalInput() != p {
		t.Fatal("clicking a tab should restore terminal focus")
	}
	click(bar.x+bar.w/2, bar.y-10)
	if a.focus == "terminal" || !a.termVisible() {
		t.Fatal("clicking empty panel header should release terminal focus")
	}
	a.win = &window{}
	a.win.dragAreas[0] = box{400, 0, 100, 24}
	a.focus = "terminal"
	click(450, 10)
	if a.focus == "terminal" {
		t.Fatal("clicking empty title bar should release terminal focus")
	}
}

func TestTerminalResizeAnchor(t *testing.T) {
	a := problemsApp(t)
	overviewGlyphs(a)
	a.icons[iconMonitor] = box{x: 990, w: 12, h: 12}
	p := &termPane{running: true, lines: make([][]tb.Run, tb.Overscan+3)}
	p.lines[tb.Overscan] = []tb.Run{{Text: "prompt", Width: 6}}
	p.lines[tb.Overscan+1] = []tb.Run{{Text: "second", Width: 6}}
	p.frame.Rows, p.frame.Y = 5, 2
	tab := &termSection{tabs: []*termPane{p}, active: p}
	a.term = &terminalPanel{visible: true, current: tab, sections: []*termSection{tab}, send: make(chan tb.Request, 128)}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 1.75, 2} {
		a.scale = dpi
		var want []quad
		for i := range 101 {
			height := 220 - abs(50-i)
			a.resizeProblems(height)
			a.list = a.list[:0]
			a.drawProblems()
			top := uint16(a.px(a.problemsPanel().y))
			var got []quad
			for _, q := range a.list {
				// Skip stretching backgrounds. Compare both tab strips, glyphs and cursor.
				if int(q.h) > a.px(panelHeaderHeight) {
					continue
				}
				q.y -= top
				got = append(got, q)
			}
			if want == nil {
				want = got
			} else if !slices.Equal(got, want) {
				t.Fatalf("scale %v height %d: terminal moved relative to panel", dpi, height)
			}
			if a.shiftY != (scrollShift{}) {
				t.Fatal("panel anchor leaked")
			}
		}
	}
}

func TestTerminalSections(t *testing.T) {
	a := problemsApp(t)
	a.w++
	a.term = &terminalPanel{send: make(chan tb.Request, 64)}
	a.newTerminal("", false, false)
	a.drawProblems()
	bar := a.terminalBar()
	click := func(b box) {
		t.Helper()
		if b.w == 0 || !a.terminalMouse(event{kind: evDown, button: 1, x: b.x + 4, y: b.y + 4}) {
			t.Fatal("missing terminal control", b)
		}
		a.drawProblems()
	}
	first := a.term.current.active
	click(termTool(bar, 0))
	if len(a.term.sections) != 2 {
		t.Fatal("missing split")
	}
	left, right := a.term.sections[0], a.term.sections[1]
	second := right.active
	mid := bar.x + bar.w/2
	if first.area.x+first.area.w != mid || second.header.x != mid || second.area.x != mid || !first.shown || !second.shown {
		t.Fatal("tabs and panes must share the same split", first.area, second.header, second.area)
	}
	click(termTool(left.strip, 1))
	third := left.active
	if len(left.tabs) != 2 || third == first || first.shown || !second.shown || !third.shown {
		t.Fatal("new tab affected other section")
	}
	click(first.header)
	if !first.shown || third.shown || !second.shown {
		t.Fatal("tab switch affected other section")
	}
	click(second.close)
	if len(a.term.sections) != 1 || first.area.w != bar.w || a.terminalInput() != first {
		t.Fatal("remaining section did not expand")
	}
	click(first.close)
	if a.terminalInput() != third || !third.shown {
		t.Fatal("closing selected tab should reveal its neighbor")
	}
}

func TestTerminalLegacySections(t *testing.T) {
	a := problemsApp(t)
	a.restoreTerminals(&savedTerminals{Visible: true, Current: 1, Tabs: []savedTermTab{
		{Panes: []savedTermPane{{ID: 1, Local: true}}},
		{Active: 1, Panes: []savedTermPane{{ID: 2, Local: true}, {ID: 3, Local: true}}},
	}})
	if len(a.term.sections) != 2 || a.term.current.active.id != 3 || a.term.sections[0].active.id != 2 || a.term.sections[0].tabs[0].id != 1 {
		t.Fatal("previous split layout lost a shell or its selection")
	}
}

func TestTerminalRestoreBackground(t *testing.T) {
	for _, visible := range []bool{false, true} {
		a := problemsApp(t)
		a.restoreTerminals(&savedTerminals{Visible: visible, Sections: []savedTermSection{
			{Active: 1, Tabs: []savedTermPane{{ID: 1, Local: true}, {ID: 2, Local: true}}},
			{Tabs: []savedTermPane{{ID: 3, Local: true}}},
		}})
		panel := a.term
		panel.send = make(chan tb.Request, 8)
		panel.frames = make(chan tb.Frame, 4)
		a.drawProblems()
		a.pollTerminals()
		if len(panel.send) != 3 {
			t.Fatalf("expected all three shells, got %d", len(panel.send))
		}
		for range 3 {
			q := <-panel.send
			if q.Op != "open" || q.Background != (!visible || q.ID == 1) || q.Cols <= 0 || q.Rows <= 0 {
				t.Fatalf("unexpected restore request %+v", q)
			}
		}
		a.paint = false
		panel.frames <- tb.Frame{ID: 1, MetadataOnly: true, Title: "shell title", Directory: "file:///work"}
		a.pollTerminals()
		p := panel.current.tabs[0]
		if p.frame.Title != "shell title" || p.frame.Directory != "file:///work" || len(p.lines) != 0 || a.paint != visible || p.shown || panel.current.active.id != 2 || len(panel.send) != 0 {
			t.Fatal("background title did not update independently of selection")
		}
	}
}

func TestTerminalDividerDrag(t *testing.T) {
	a := problemsApp(t)
	a.win = &window{}
	a.term = &terminalPanel{send: make(chan tb.Request, 64)}
	for range 3 {
		a.newTerminal("", false, true)
	}
	a.drawProblems()
	bar := a.terminalBar()
	left, middle, right := a.term.sections[0], a.term.sections[1], a.term.sections[2]
	fixed := right.strip
	x := middle.strip.x
	mouse := func(kind, x, y int) { a.mouse(event{kind: kind, x: x, y: y, button: 1}) }
	mouse(evMouse, x+2, bar.y+7)
	if a.win.cursor != cursorWE {
		t.Fatal("divider did not advertise resize")
	}
	mouse(evDown, x+2, bar.y+7)
	for _, delta := range []int{1, 40, 1500, -1200, 61} {
		mouse(evMouse, x+2+delta, bar.y+70)
		a.drawProblems()
		want := clamp(x+delta, bar.x+minTerminalWidth, fixed.x-minTerminalWidth)
		if a.drag != "termSplit" || middle.strip.x != want || middle.active.area.x != want || left.active.area.w != want-bar.x || right.strip != fixed || a.terminalInput() != right.active {
			t.Fatalf("delta %d: want %d, got %v %v %v drag %q", delta, want, left.strip, middle.strip, right.strip, a.drag)
		}
	}
	mouse(evUp, x+63, bar.y+70)
	if a.drag != "" {
		t.Fatal("divider still captured")
	}
	mouse(evDown, right.strip.x, bar.y+70)
	mouse(evMouse, fixed.x+36, bar.y-30)
	mouse(evUp, fixed.x+36, bar.y-30)
	a.drawProblems()
	if middle.strip.x != x+61 || right.strip.x != fixed.x+36 {
		t.Fatal("body drag moved the wrong edge")
	}
	saved := a.term.save()
	a.restoreTerminals(saved)
	a.term.send = make(chan tb.Request, 64)
	a.drawProblems()
	if a.term.sections[0].strip != left.strip || a.term.sections[1].strip != middle.strip || a.term.sections[2].strip != right.strip {
		t.Fatal("lost split widths")
	}
	a.w = a.Width + 270
	a.drawProblems()
	for _, s := range a.term.sections {
		if s.strip.w != 90 {
			t.Fatal("narrow window", s.strip)
		}
	}
	a.w = a.Width + bar.w*2
	a.drawProblems()
	if a.term.sections[0].strip.w != 2*left.strip.w || a.term.sections[2].strip.w != 2*right.strip.w {
		t.Fatal("lost ratios on resize")
	}
}

func TestTerminalDividerHighlight(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{send: make(chan tb.Request, 16)}
	a.newTerminal("", false, false)
	a.newTerminal("", false, true)
	a.scale = 1.5
	a.drawProblems()
	strip := a.term.current.strip
	mouse := func(kind, x, y int) { a.mouse(event{kind: kind, x: x, y: y, button: 1}) }
	check := func(want bool) {
		t.Helper()
		a.list = a.list[:0]
		a.drawHandles()
		b := a.term.current.strip
		q := quad{uint16(a.px(b.x) - handlePixels/2), uint16(a.px(b.y)), handlePixels, uint16(a.px(a.contentBottom()) - a.px(b.y)), -1, 0, a.blue}
		if slices.Contains(a.list, q) != want {
			t.Fatalf("divider highlight %v, want %v", a.list, want)
		}
	}
	mouse(evMouse, strip.x+2, strip.y+60)
	check(true)
	a.paint = false
	mouse(evMouse, strip.x+25, strip.y+60)
	if !a.paint {
		t.Fatal("divider hover remained over terminal text")
	}
	check(false)
	mouse(evDown, strip.x, strip.y+4)
	mouse(evMouse, strip.x+50, strip.y-40)
	check(true)
	mouse(evUp, strip.x+50, strip.y-40)
	check(false)
}

func TestTerminalTabContinuousResize(t *testing.T) {
	a := problemsApp(t)
	s := &termSection{}
	for range 4 {
		s.tabs = append(s.tabs, &termPane{frame: tb.Frame{Title: "user@computer:/work/quackeditor/quack"}})
	}
	s.active = s.tabs[3]
	bar := box{a.Width, 200, 800, panelHeaderHeight}
	previous := make([]int, len(s.tabs))
	for ; bar.w >= minTerminalWidth; bar.w-- {
		a.layoutTerminalTabs(s, bar, 15)
		for i, p := range s.tabs {
			if previous[i] != 0 && abs(p.close.x-previous[i]) > 1 {
				t.Fatalf("close button jumped from %d to %d at width %d", previous[i], p.close.x, bar.w)
			}
			previous[i] = p.close.x
		}
		if s.active.header.x < bar.x || s.active.close.x+bar.h > termTool(bar, 1).x {
			t.Fatal("selected tab lost its margins", bar, s.active.header)
		}
	}
}

func TestTerminalForegroundContrast(t *testing.T) {
	a := problemsApp(t)
	panel := &terminalPanel{}
	for i := range themes {
		a.palette = &themes[i]
		for index := range 256 {
			fg := a.termColor(tb.Palette + uint32(index))
			for _, bg := range []ink{a.bg, a.selection, fg, 0, 0xffffff, 0x777777} {
				for _, attr := range []byte{0, tb.Faint} {
					got := panel.foreground(fg, bg, attr)
					if contrast(got, bg) < 4.5 {
						t.Fatalf("%s ANSI %d on %06x: %06x has contrast %.2f", a.name, index, bg, got, contrast(got, bg))
					}
					if attr == 0 && contrast(fg, bg) >= 4.5 && got != fg {
						t.Fatalf("%s: readable color %06x changed to %06x", a.name, fg, got)
					}
				}
			}
		}
	}
}

func TestTerminalContrastPaint(t *testing.T) {
	a := problemsApp(t)
	overviewGlyphs(a)
	a.palette = &palette{bg: 0x333333, fg: 0xffffff, selection: 0x484d53}
	a.term = &terminalPanel{}
	p := &termPane{area: box{200, 200, 500, 100}, rows: 4, cols: 40, lines: make([][]tb.Run, tb.Overscan+1)}
	p.anchor, p.head = termPoint{1, 0}, termPoint{2, 0}
	p.lines[tb.Overscan] = []tb.Run{
		{Text: "abc", Width: 3, FG: tb.Palette},
		{Text: "d", X: 3, Width: 1, FG: 0x333334, Attr: tb.Faint},
		{Text: "e", X: 4, Width: 1, FG: 0x111112, BG: 0x101011, Attr: tb.Reverse},
		{Text: "f", X: 5, Width: 1, FG: tb.Palette, Attr: tb.Conceal},
	}
	a.list = nil
	a.drawTerminalPane(p)
	var glyphs []ink
	for _, q := range a.list {
		if q.u >= 0 {
			glyphs = append(glyphs, q.color)
		}
	}
	if len(glyphs) != 5 {
		t.Fatalf("expected five visible glyphs, got %v", glyphs)
	}
	for i, bg := range []ink{a.bg, a.selection, a.bg, a.bg, 0x111111} {
		if contrast(glyphs[i], bg) < 4.5 {
			t.Fatalf("glyph %d: %06x on %06x", i, glyphs[i], bg)
		}
	}
}

func TestTerminalMaximizedRestart(t *testing.T) {
	for _, visible := range []bool{false, true} {
		a := problemsApp(t)
		a.restoreTerminals(&savedTerminals{Visible: visible, Sections: []savedTermSection{
			{Tabs: []savedTermPane{{ID: 1, Local: true}, {ID: 2, Local: true}}},
			{Start: .465, Tabs: []savedTermPane{{ID: 3, Local: true}}},
		}})
		panel := a.term
		panel.send = make(chan tb.Request, 16)
		a.w = 1050
		a.layoutSidebars()
		panel.stagedWidth = a.windowWidth()
		a.drawProblems()
		panel.placementDeadline = time.Now().Add(time.Second)
		a.pollTerminals()
		if len(panel.send) != 0 {
			t.Fatal("temporary window size reached the shells")
		}
		a.w = 2000
		a.layoutSidebars()
		a.drawProblems()
		a.pollTerminals()
		if len(panel.send) != 3 || !panel.placementDeadline.IsZero() || panel.restoring {
			t.Fatal("restoration did not finish")
		}
		for range 3 {
			q := <-panel.send
			width := int(math.Round(.465 * float64(a.w-a.Width)))
			if q.ID == 3 {
				width = a.w - a.Width - width
			}
			if q.Op != "open" || q.Cols != (width-14-scrollW)/a.cw {
				t.Fatalf("wrong initial grid %+v", q)
			}
		}
	}
}

func TestTerminalPlacementFallback(t *testing.T) {
	a := problemsApp(t)
	a.restoreTerminals(&savedTerminals{Visible: true, Sections: []savedTermSection{{Tabs: []savedTermPane{{ID: 1, Local: true}}}}})
	panel := a.term
	panel.send = make(chan tb.Request, 4)
	panel.stagedWidth = a.windowWidth()
	panel.placementDeadline = time.Now().Add(-time.Second)
	a.pollTerminals()
	if len(panel.send) != 1 || panel.restoring || !panel.placementDeadline.IsZero() {
		t.Fatal("window manager declined maximize but shell stayed pending")
	}
}

func TestTerminalRestartMultipleWindowSizes(t *testing.T) {
	a := problemsApp(t)
	a.win = &window{}
	a.restoreTerminals(&savedTerminals{Visible: true, Sections: []savedTermSection{
		{Tabs: []savedTermPane{{ID: 1, Local: true}, {ID: 2, Local: true}}},
		{Start: .465, Tabs: []savedTermPane{{ID: 3, Local: true}}},
	}})
	a.term.send = make(chan tb.Request, 16)
	layout := func(width int) {
		a.w = width
		a.layoutSidebars()
		a.drawProblems()
		a.pollTerminals()
	}
	layout(2000)
	a.term.sections[0].tabs[1].cols = 120
	saved := a.term.save()
	a.restoreTerminals(saved)
	panel := a.term
	panel.send = make(chan tb.Request, 16)
	panel.resumeThrough = panel.next
	panel.placementDeadline = time.Now().Add(time.Second)
	for _, width := range []int{1050, 2000, 1050, 1430, 2000} {
		layout(width)
	}
	if len(panel.send) != 3 || panel.restoring {
		t.Fatalf("expected one open per shell, got %d requests", len(panel.send))
	}
	grids := map[int]savedTermPane{}
	for _, section := range saved.Sections {
		for _, pane := range section.Tabs {
			grids[pane.ID] = pane
		}
	}
	for range 3 {
		q := <-panel.send
		want := grids[q.ID]
		delete(grids, q.ID)
		if q.Op != "open" || q.Cols != want.Cols || q.Rows != want.Rows || q.Background != (q.ID == 2) {
			t.Fatalf("changed grid during reconnect: %+v, saved %+v", q, want)
		}
	}
	panel.placementDeadline = time.Now().Add(-time.Second)
	a.win.resizeUntil = time.Now().Add(time.Second)
	layout(1430)
	layout(1430)
	if panel.resumeThrough == 0 || len(panel.send) != 0 {
		t.Fatal("resized during window placement")
	}
	a.win.resizeUntil = time.Time{}
	panel.placementDeadline = time.Now().Add(-time.Second)
	a.pollTerminals()
	layout(1430)
	if panel.resumeThrough != 0 || len(panel.send) != 2 {
		t.Fatal("final dimensions did not reach visible panes")
	}
}

func TestTerminalCloseAtSamePosition(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{send: make(chan tb.Request, 64)}
	for range 6 {
		a.newTerminal("", true, false)
	}
	s := a.term.current
	bar := a.terminalBar()
	s.tabs[2].frame.Title = "user@host:/work/longer-project-name"
	x := termTool(bar, 1).x - bar.h/2
	y := bar.y + bar.h/2
	for count := len(s.tabs); count > 0; count-- {
		a.drawProblems()
		last := s.tabs[count-1]
		if !last.close.has(x, y) || last.close.x+bar.h != termTool(bar, 1).x {
			t.Fatalf("%d tabs: close button moved to %v", count, last.close)
		}
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
		if len(s.tabs) != count-1 {
			t.Fatalf("missed close with %d tabs", count)
		}
	}
	if !a.termVisible() || len(a.term.sections) != 0 {
		t.Fatal("expected an empty terminal panel")
	}
}

func TestTerminalResizePaintsReadyGridsTogether(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{send: make(chan tb.Request, 16), frames: make(chan tb.Frame, 4)}
	for range 4 {
		a.newTerminal("", false, true)
	}
	a.drawProblems()
	// Simulate the corner moving both edges. Each helper reply is
	// available before the terminal batch, after the normal event poll.
	for _, section := range a.term.sections {
		p := section.active
		a.term.frames <- tb.Frame{ID: p.id, Serial: p.serial + 1, Cols: p.cols, Rows: p.rows,
			Lines: []tb.Line{{Y: tb.Overscan, Runs: []tb.Run{{Width: 1, BG: 0x123457}}}}}
		p.cols++
		p.rows++
	}
	a.list = nil
	a.drawProblems()
	painted := 0
	for _, q := range a.list {
		if q.color == 0x123456 {
			painted++
		}
	}
	if painted != 4 {
		t.Fatalf("painted %d of 4 new grids in the resize frame", painted)
	}
	for _, section := range a.term.sections {
		p := section.active
		if p.serial != p.frame.Serial || p.cols != p.frame.Cols || p.rows != p.frame.Rows {
			t.Fatal("stale grid", p.id)
		}
	}
}

func TestTerminalTwoStrokeShortcuts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := problemsApp(t)
	p := &termPane{id: 1, cols: 80, rows: 24, running: true, shown: true}
	sec := &termSection{tabs: []*termPane{p}, active: p}
	a.term = &terminalPanel{visible: true, current: sec, sections: []*termSection{sec}, send: make(chan tb.Request, 16)}
	a.focus = "terminal"

	// Non-terminal two-stroke chord must not hijack Ctrl+K in the terminal.
	saveIdx := commandNamed(t, "Save File")
	if err := a.setShortcut(saveIdx, "Ctrl+K Ctrl+W"); err != nil {
		t.Fatal(err)
	}
	a.key(event{kind: evKey, key: "K", ctrl: true})
	if a.keys.stroke != "" || len(a.term.send) != 1 {
		t.Fatalf("non-terminal chord hijacked terminal: stroke=%q send=%d", a.keys.stroke, len(a.term.send))
	}
	<-a.term.send

	// Two-stroke terminal command shortcut splits without forwarding raw keys.
	splitIdx := commandNamed(t, "Split Terminal")
	if err := a.setShortcut(splitIdx, "Ctrl+K Ctrl+S"); err != nil {
		t.Fatal(err)
	}
	a.key(event{kind: evKey, key: "K", ctrl: true})
	if a.keys.stroke != "Ctrl+K" || len(a.term.send) != 0 {
		t.Fatalf("first stroke not held: stroke=%q send=%d", a.keys.stroke, len(a.term.send))
	}
	a.key(event{kind: evKey, key: "S", ctrl: true})
	if len(a.term.sections) != 2 || a.keys.stroke != "" {
		t.Fatalf("two-stroke split failed: sections=%d stroke=%q", len(a.term.sections), a.keys.stroke)
	}
	for len(a.term.send) > 0 {
		if q := <-a.term.send; q.Op == "key" {
			t.Fatalf("chord forwarded raw key to PTY: %+v", q)
		}
	}

	// Two-stroke Command Palette shortcut opens the palette from the terminal.
	a.focus = "terminal"
	paletteIdx := commandNamed(t, "Command Palette")
	if err := a.setShortcut(paletteIdx, "Ctrl+K Ctrl+P"); err != nil {
		t.Fatal(err)
	}
	a.key(event{kind: evKey, key: "K", ctrl: true})
	a.key(event{kind: evKey, key: "P", ctrl: true})
	if a.picker == nil || a.keys.stroke != "" {
		t.Fatalf("two-stroke command palette failed: picker=%v stroke=%q", a.picker != nil, a.keys.stroke)
	}
}

func TestTerminalMinimumDockHeight(t *testing.T) {
	a := problemsApp(t)
	a.lh = 20
	_, original, _ := a.problemsLimits()
	a.term = &terminalPanel{visible: true}
	a.resizeProblems(1)
	if rows := (a.problemsHeight() - 2*panelHeaderHeight - 1) / a.lh; rows != 4 {
		t.Fatalf("short terminal has %d rows", rows)
	}
	a.term.visible = false
	if _, least, _ := a.problemsLimits(); least != original {
		t.Fatalf("other panels changed minimum from %d to %d", original, least)
	}
}

func TestTerminalFirstLayout(t *testing.T) {
	a := problemsApp(t)
	a.restoreTerminals(&savedTerminals{Visible: true, Sections: []savedTermSection{
		{Tabs: []savedTermPane{{ID: 1, Local: true}, {ID: 2, Local: true}}},
	}})
	panel := a.term
	panel.send = make(chan tb.Request, 8)
	a.layoutSidebars()
	a.openSavedTerminals(true)
	if len(panel.send) != 1 || !panel.restoring {
		t.Fatal("expected only the visible pane before paint")
	}
	first := <-panel.send
	a.drawProblems()
	if first.ID != 1 || first.Background || len(panel.send) != 0 {
		t.Fatal("initial grid changed during paint", first)
	}
	a.pollTerminals()
	if len(panel.send) != 1 || panel.restoring {
		t.Fatal("background pane was not restored")
	}
	if next := <-panel.send; next.ID != 2 || !next.Background {
		t.Fatal(next)
	}
}

func TestTerminalSelectionEdgeScroll(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{send: make(chan tb.Request, 16)}
	a.newTerminal("", false, false)
	a.drawProblems()
	p := a.term.current.active
	p.history, p.row = 500, 250
	s := a.termScroll(p)
	x := p.area.x + 20
	a.mouse(event{kind: evDown, button: 1, x: x, y: s.top() + a.lh})
	anchor := p.anchor
	now := time.Now()
	for _, dir := range []int{-1, 1} {
		edge := s.top()
		if dir > 0 {
			edge += s.height - 1
		}
		y := edge + dir*100
		a.mouse(event{kind: evMouse, x: x, y: y})
		start := s.offset()
		a.animateScroll(now)
		now = now.Add(50 * time.Millisecond)
		a.animateScroll(now)
		if !a.scrolling() || s.offset() != start+dir*selectionScrollCap/20 || p.anchor != anchor || p.head.y != (edge-p.gridOrigin(s))/a.lh {
			t.Fatalf("direction %d: offset %d -> %d, selection %v to %v, edge row %d", dir, start, s.offset(), p.anchor, p.head, (edge-p.gridOrigin(s))/a.lh)
		}
	}
	a.mouse(event{kind: evUp, button: 1, x: x, y: a.my})
	if a.scrolling() || p.head.y != (s.top()+s.height-1-p.gridOrigin(s))/a.lh {
		t.Fatal("release changed selection or kept scrolling")
	}
}

func TestTerminalSelectionAfterWidening(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	a.palette = &palette{selection: 0x484d53}
	p := &termPane{area: box{200, 200, 800, 200}, rows: 4, cols: 40, lines: make([][]tb.Run, tb.Overscan+4)}
	p.anchor, p.head = termPoint{2, 0}, termPoint{9, 3}
	p.lines[tb.Overscan] = []tb.Run{{Width: 18, BG: 0x123457}}
	p.lines[tb.Overscan+1] = []tb.Run{{Width: 23}}
	// The third row is blank and the last row ends inside a colored run.
	p.lines[tb.Overscan+3] = []tb.Run{{Width: 40, BG: 0x123457}}
	a.list = nil
	a.drawTerminalPane(p)
	for row, span := range [][2]int{{2, 40}, {0, 40}, {0, 40}, {0, 9}} {
		for col := range p.cols {
			x, y := a.px(p.area.x+7+col*a.cw+a.cw/2), a.px(p.area.y+row*a.lh+a.lh/2)
			var color ink
			for _, q := range a.list {
				if x >= int(q.x) && x < int(q.x+q.w) && y >= int(q.y) && y < int(q.y+q.h) {
					color = q.color
				}
			}
			if (color == a.selection) != (col >= span[0] && col < span[1]) {
				t.Fatalf("row %d col %d: unexpected fill %x", row, col, color)
			}
		}
	}
}

func TestTerminalPartialRowAtBottom(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	p := &termPane{area: box{200, 200, 500, 0}, rows: 4, cols: 40, history: 20, row: 5.75,
		frame: tb.Frame{History: 20, Offset: 15}, lines: make([][]tb.Run, tb.Overscan+6)}
	for i := range p.lines {
		p.lines[i] = []tb.Run{{Width: 1, BG: 0x123457}}
	}
	for spare := range a.lh {
		p.area.h = p.rows*a.lh + spare
		s := a.termScroll(p)
		if s.limit() != p.history*a.lh {
			t.Fatalf("spare %d: live grid moved", spare)
		}
		a.list = nil
		a.drawTerminalPane(p)
		bottom := 0
		for _, q := range a.list {
			if q.color == 0x123456 {
				bottom = max(bottom, int(q.y+q.h))
			}
		}
		if bottom != p.area.y+p.area.h {
			t.Fatalf("spare %d: painted to %d, want %d", spare, bottom, p.area.y+p.area.h)
		}
		if got := a.termSelectionPoint(p, s, p.area.x, bottom).y; got != (bottom-1-p.gridOrigin(s))/a.lh {
			t.Fatalf("bottom hit row %d", got)
		}
	}
}

func TestTerminalResizeRevealsHistoryPixelByPixel(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	for _, dpi := range []scale{1, 1.25, 1.5, 1.75} {
		a.scale = dpi
		for _, back := range []int{0, 10} {
			p := &termPane{cols: 40, rows: 4, history: 30, row: position(30 - back), requested: back}
			const bottom = 500
			marker := 30 - back + 3
			frame := func(rows int) {
				f := tb.Frame{Rows: rows, History: 34 - rows, Offset: max(0, back+4-rows), Hidden: true}
				for i := range rows + 2*tb.Overscan {
					color := uint32(0x123457)
					if f.History-f.Offset+i-tb.Overscan == marker {
						color = 0x456789
					}
					f.Lines = append(f.Lines, tb.Line{Y: i, Runs: []tb.Run{{Width: 1, BG: color}}})
				}
				p.update(f)
			}
			frame(4)
			// At fractional scale adjacent snapped rows can differ by one
			// pixel in height. Preserve each boundary throughout the drag.
			wantY := a.px(bottom) + a.px(back*a.lh) - a.px((back+1)*a.lh)
			check := func() {
				a.list = nil
				a.anchorPanel(box{200, p.area.y - 57, 500, 28})
				clipTop := a.drawY(p.area.y)
				a.drawTerminalPane(p)
				top, base := a.px(bottom), 0
				for _, q := range a.list {
					if q.color == 0x123456 {
						top = min(top, int(q.y))
					}
					if q.color == 0x456788 {
						base = int(q.y + q.h)
						if int(q.y) != wantY {
							t.Fatalf("scale %v height %d: row moved to %d, want %d", dpi, p.area.h, q.y, wantY)
						}
					}
				}
				if top != clipTop || base != a.px(bottom) {
					t.Fatalf("back %d height %d frame %d: painted %d..%d, want %d..%d", back, p.area.h, p.frame.Rows, top, base, clipTop, a.px(bottom))
				}
				if got := a.termSelectionPoint(p, a.termScroll(p), 207, bottom-1); got.y != marker {
					t.Fatalf("bottom hit %v want row %d", got, marker)
				}
			}
			for i := 0; i <= 2*a.lh; i++ {
				h := 4*a.lh + min(i, 2*a.lh-i)
				p.area = box{200, bottom - h, 500, h}
				p.rows = h / a.lh
				check()
				if p.rows != p.frame.Rows {
					frame(p.rows)
					check()
				}
			}
		}
	}
}

func TestTerminalResizeAtHistoryTop(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	for _, dpi := range []scale{1, 1.25, 1.5, 1.75} {
		a.scale = dpi
		p := &termPane{cols: 40, rows: 4, history: 30, requested: 30}
		frame := func() {
			f := tb.Frame{Rows: p.rows, History: 34 - p.rows, Offset: 34 - p.rows, Hidden: true}
			for row := range 4 {
				f.Lines = append(f.Lines, tb.Line{Y: tb.Overscan + row, Runs: []tb.Run{{Width: 1, BG: uint32(0x123457 + row)}}})
			}
			p.update(f)
		}
		frame()
		check := func() {
			a.list = nil
			a.anchorPanel(box{200, p.area.y - 57, 500, 28})
			header := a.drawY(p.area.y - 57)
			a.drawTerminalPane(p)
			seen := 0
			for _, q := range a.list {
				row := int(q.color) - 0x123456
				if row < 0 || row >= 4 {
					continue
				}
				if got, want := int(q.y)-header, a.px(57+row*a.lh); got != want {
					t.Fatalf("scale %v height %d row %d: offset %d want %d", dpi, p.area.h, row, got, want)
				}
				seen++
			}
			if seen != 4 || p.row != 0 {
				t.Fatalf("lost history top: %d rows at %v", seen, p.row)
			}
		}
		for i := 0; i <= 4*a.lh; i++ {
			h := 4*a.lh + min(i, 4*a.lh-i)
			p.area = box{200, 500 - h, 500, h}
			p.rows = h / a.lh
			check()
			if p.rows != p.frame.Rows {
				frame()
				check()
			}
		}
	}
}
