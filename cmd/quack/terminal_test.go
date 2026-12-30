package main

import (
	"slices"
	"testing"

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
		tab := &termTab{panes: []*termPane{p}, active: p}
		a.term = &terminalPanel{visible: true, current: tab, tabs: []*termTab{tab}, send: make(chan tb.Request, 16)}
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
	q := &termPane{id: 2, running: true}
	r := &termPane{id: 3, running: true, shown: true}
	first := &termTab{panes: []*termPane{p, q}, active: q}
	active := &termTab{panes: []*termPane{r}, active: r}
	panel := &terminalPanel{tabs: []*termTab{first, active}, current: active, visible: true, send: make(chan tb.Request, 4), stop: make(chan struct{})}
	a.term = panel
	a.closeTerminalTab(first)
	if len(panel.tabs) != 1 || panel.current != active || !r.shown || len(panel.send) != 2 {
		t.Fatal("closing a background split disturbed active session")
	}
	for _, id := range []int{1, 2} {
		if q := <-panel.send; q.Op != "close" || q.ID != id {
			t.Fatal(q)
		}
	}
	a.closeTerminalTab(active)
	if a.term != nil {
		t.Fatal("last tab did not stop helper")
	}
}

func TestTerminalScrollbarRelease(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{area: box{300, 450, 600, 200}, cols: 70, rows: 10, history: 1000}
	tab := &termTab{panes: []*termPane{p}, active: p}
	a.term = &terminalPanel{tabs: []*termTab{tab}, current: tab, visible: true}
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
	tab := &termTab{panes: []*termPane{p}, active: p}
	a.term = &terminalPanel{visible: true, current: tab, tabs: []*termTab{tab}}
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
	first, second := &termTab{active: local}, &termTab{active: remote}
	a.term = &terminalPanel{visible: true, tabs: []*termTab{first, second}, current: second}
	bar := a.terminalBar()
	need := func(s string) int { return max(minToolLabelWidth, toolIconSpace+a.width(&a.small, s)+8) + bar.h }
	bar.w = need("Local") + need(title) + 3*bar.h
	a.layoutTerminalTabs(bar, 15)
	if second.header.w < need(title) || second.header.x != first.close.x+bar.h || second.close.x+bar.h > bar.x+bar.w-3*bar.h {
		t.Fatal("title clipped despite available space", first.header, second.header)
	}
	bar.w -= 75
	a.layoutTerminalTabs(bar, 15)
	if first.header.w < need("Local") || second.close.x+bar.h > bar.x+bar.w-3*bar.h {
		t.Fatal("unbalanced tabs", first.header, second.header)
	}
}

func TestTerminalTabPointer(t *testing.T) {
	a := problemsApp(t)
	a.win = &window{}
	p := &termPane{cols: 70, rows: 6}
	tab := &termTab{active: p, panes: []*termPane{p}}
	a.term = &terminalPanel{visible: true, current: tab, tabs: []*termTab{tab}}
	bar := a.terminalBar()
	p.area = box{bar.x, bar.y + bar.h + 1, bar.w, 120}
	a.layoutTerminalTabs(bar, 15)
	move := func(x, y, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != want {
			t.Fatalf("pointer at %d,%d = %d, want %d", x, y, a.win.cursor, want)
		}
	}
	move(bar.x+40, p.area.y+10, cursorText)
	move(tab.header.x+20, bar.y+5, cursorHand)
	move(tab.header.x+tab.header.w+5, bar.y+5, cursorArrow)
	move(tab.close.x+5, bar.y+5, cursorHand)
	move(bar.x+45, p.area.y+15, cursorText)
	move(a.termTool(2).x+3, bar.y+3, cursorHand)
}

func TestTerminalClickOutside(t *testing.T) {
	a := problemsApp(t)
	p := &termPane{cols: 70, rows: 6}
	tab := &termTab{active: p, panes: []*termPane{p}}
	a.term = &terminalPanel{visible: true, current: tab, tabs: []*termTab{tab}, send: make(chan tb.Request, 16)}
	bar := a.terminalBar()
	p.area = box{bar.x, bar.y + bar.h + 1, bar.w, 120}
	a.layoutTerminalTabs(bar, 15)
	a.focus = "terminal"
	click := func(x, y int) {
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	}
	click(tab.header.x+tab.header.w+5, bar.y+5)
	if a.focus != "code" || !a.termVisible() || a.term.current.active != p {
		t.Fatal("clicking empty tab space should leave the terminal visible and unfocused")
	}
	click(tab.header.x+10, bar.y+5)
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
	tab := &termTab{panes: []*termPane{p}, active: p}
	a.term = &terminalPanel{visible: true, current: tab, tabs: []*termTab{tab}, send: make(chan tb.Request, 128)}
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
