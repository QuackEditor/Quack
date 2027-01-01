package main

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestOutputSGR(t *testing.T) {
	lines := parseOutput("\033[1;3;4;32m✓🦆\033[0m plain\r\n\033]52;c;secret\007\033[2J\033[2;38;2;89;12;13;48;5;142mtext", nil)
	if len(lines) != 2 || lines[0].text != "✓🦆 plain" || lines[1].text != "text" {
		t.Fatal(lines)
	}
	r := lines[0].runs
	if len(r) != 2 || r[0].style != (outputStyle{bold: true, italic: true, underline: true, fg: 3}) || r[1].start != len("✓🦆") || r[1].style != (outputStyle{}) {
		t.Fatal(r)
	}
	if s := lines[1].runs[0].style; !s.dim || s.bg != 143 || s.fg != 0x1590c0d {
		t.Fatal(s)
	}
	var ch outputChannel
	ch.add(parseOutput("\033[31mred", nil))
	ch.layout(5)
	ch.add(parseOutput(" next\nline", nil))
	if ch.layout(5) != 3 || ch.text(outputPoint{}, outputPoint{2, 0}) != "red next\nline" || ch.lines[0].runs[1].style.fg != 0 {
		t.Fatal(ch)
	}
	ch.add(parseOutput(strings.Repeat("x\n", outputLines+1)+"end", nil))
	if len(ch.lines) != outputLines || ch.lines[outputLines-1].text != "end" || ch.bytes != outputLines+2 {
		t.Fatal(len(ch.lines), ch.bytes)
	}
}

func TestExtensionOutputPanel(t *testing.T) {
	a := extensionApp(t)
	prepareStatusPainter(a)
	c := connectExtension(a)
	a.code = a.small
	a.extensions.installed[0].API = 11
	q := outputRequest{Run: 1, Name: "Log", Action: "append", Text: "\033[32mhello\n"}
	write := func() {
		t.Helper()
		if m := askQuack(t, a, c, "ui.output", q); m.Error != nil {
			t.Fatal(m.Error)
		}
	}
	write()
	if a.problemsHeight() != 0 {
		t.Fatal("append opened panel")
	}
	q.Action, q.Text = "show", ""
	write()
	if a.problemsHeight() == 0 || !a.logs.visible {
		t.Fatal("no panel")
	}
	a.drawProblems()
	press := func(b box) { a.problemsPress(event{button: 1, x: b.x + 5, y: b.y + 5}, false) }
	press(a.panelTools().problems)
	if a.logs.visible || a.problemsHeight() == 0 {
		t.Fatal("empty problems tab")
	}
	press(a.panelTools().output)
	q.Name, q.Action, q.Text = "Build", "replace", "other"
	write()
	if a.logs.current.name != "Log" || len(a.logs.channels) != 2 {
		t.Fatal("write switched channels")
	}
	tools := a.panelTools()
	for _, y := range []int{tools.clear.y, tools.clear.y + tools.clear.h - 1} {
		a.treeMenu = nil
		a.problemsPress(event{button: 1, x: tools.pick.x + 5, y: y}, false)
		if a.treeMenu == nil || len(a.treeMenu.actions) != 2 || a.drag != "" {
			t.Fatalf("channel picker missed header edge at y=%d", y)
		}
	}
	a.treeMenu.actions[1].run()
	a.treeMenu = nil
	press(a.panelTools().clear)
	if len(a.logs.current.lines) != 0 || len(a.logs.channels[0].lines) != 1 {
		t.Fatal("incorrect clear")
	}
	press(a.panelTools().close)
	if a.problemsHeight() != 0 {
		t.Fatal("close")
	}
	a.doc().typeText("x", true)
	q.Action = "show"
	if m := askQuack(t, a, c, "ui.output", q); m.Error == nil || m.Error.Code != extbridge.UserMoved {
		t.Fatal(m)
	}
	q.Action = "append"
	write()
}

func TestExtensionViewButtons(t *testing.T) {
	a, c := openTestView(t)
	v := a.extensions.view
	v.ext.API = 11
	a.allowExtension(v.ext)
	answerQuack(t, a, c, extbridge.ListItems, map[string]any{"items": testItems, "buttons": []extbridge.ViewButton{{Command: "go", Icon: "play"}, {Command: "missing", Icon: "play"}}})
	if len(v.buttons) != 1 || v.buttons[0].Tooltip != "Go" {
		t.Fatal(v.buttons)
	}
	l := a.viewLayout()
	a.win = &window{}
	x, y := l.tools.x+panelHeaderHeight/2, l.tools.y+panelHeaderHeight/2
	hover := func(x, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != want {
			t.Fatalf("toolbar cursor %d, want %d", a.win.cursor, want)
		}
	}
	hover(x, cursorHand)
	v.buttons[0].Disabled = true
	hover(x, cursorArrow)
	clickAt(a, x, y)
	if len(c.out) != 0 {
		t.Fatal("disabled button ran a command")
	}
	hover(x+panelHeaderHeight, cursorHand) // More actions
	v.buttons[0].Disabled = false
	hover(x, cursorHand)
	a.pressView(event{x: x, y: y, button: 1})
	if q := answerQuack(t, a, c, extbridge.RunCommand, nil); q.Command != "go" {
		t.Fatal(q)
	}
}

func TestExtensionViewSuggestedExpansion(t *testing.T) {
	a, c := openTestView(t)
	v := a.extensions.view
	v.ext.API = 11
	branches := []extbridge.Item{
		{ID: "a", Label: "A", Expandable: true, Expanded: true},
		{ID: "b", Label: "B", Expandable: true, Expanded: true},
	}
	answerQuack(t, a, c, extbridge.ListItems, branches)
	if q := answerQuack(t, a, c, extbridge.ListItems, []extbridge.Item{{ID: "leaf", Label: "Test"}}); q.Item != "a" || len(v.expanded) != 1 || len(c.out) > 0 {
		t.Fatal(v.expanded)
	}
	a.expandView(v, 0, false)
	a.refreshView(v)
	answerQuack(t, a, c, extbridge.ListItems, branches)
	if q := answerQuack(t, a, c, extbridge.ListItems, []extbridge.Item{}); q.Item != "b" || v.expanded["a"] {
		t.Fatal("lost manual fold", v.expanded)
	}
}

func TestOutputFollow(t *testing.T) {
	a := extensionApp(t)
	ch := a.logs.channel(a.extensions.installed[0], "Report")
	b := box{w: 600, h: 160}
	full := strings.Repeat("x\n", outputLines)
	ch.add(parseOutput(full, nil))
	s := a.outputList(b)
	if s.offset() != s.limit() || s.limit() == 0 {
		t.Fatal("did not follow")
	}
	ch.add(parseOutput("next\n", nil))
	s = a.outputList(b)
	if s.offset() != s.limit() {
		t.Fatal("did not follow at capacity")
	}
	s.moveTo(10 * s.stride)
	ch.add(parseOutput("more\n", nil))
	s = a.outputList(b)
	if s.offset() != 9*s.stride {
		t.Fatal("lost scroll position", s.offset())
	}
	if i, col := ch.lineAt(9); i != 9 || col != 0 {
		t.Fatal(i, col)
	}
	ch.clear()
	ch.add(parseOutput(full, nil))
	ch.report = true
	if a.outputList(b).offset() != 0 {
		t.Fatal("report missing heading")
	}
}

func TestOutputResizeRestoresTop(t *testing.T) {
	a := extensionApp(t)
	ch := a.logs.channel(a.extensions.installed[0], "Log")
	small := box{w: 600, h: 160}
	ch.add(parseOutput(strings.Repeat("x\n", 20), nil))
	s := a.outputList(small)
	s.moveTo(0)
	large := small
	large.h += s.limit() + s.stride
	for range 3 {
		if s = a.outputList(large); s.limit() != 0 || s.offset() != 0 {
			t.Fatal("expected all output to fit", s.limit(), s.offset())
		}
		if s = a.outputList(small); s.limit() == 0 || s.offset() != 0 {
			t.Fatal("scrollbar returned away from the top", s.limit(), s.offset())
		}
	}

	// New output can still start following when it first overflows.
	a.outputList(large)
	ch.add(parseOutput("next\nmore\n", nil))
	if s = a.outputList(large); s.limit() == 0 || s.offset() != s.limit() {
		t.Fatal("lost live output", s.limit(), s.offset())
	}
}

func BenchmarkOutputVisibleRows(b *testing.B) {
	a := manifestApp(b, testExtension)
	prepareStatusPainter(a)
	a.code = a.small
	a.code.glyphs['✓'] = a.code.glyphs['x']
	ch := a.logs.channel(a.extensions.installed[0], "Log")
	a.logs.visible = true
	ch.add(parseOutput(strings.Repeat("\033[32m✓\033[0m TestOpenFolder  100 ms\n", outputLines), nil))
	a.drawProblems()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		a.list = a.list[:0]
		a.drawProblems()
	}
}

func TestBottomPanelRestart(t *testing.T) {
	a := previewApp(t)
	a.h = 700
	a.resizeProblems(183)
	restart := func(height int, output bool) {
		t.Helper()
		root := a.root
		must(t, a.persist())
		a.session.close()
		s, err := openSession(root)
		must(t, err)
		a.session = s
		a.closeEmptyProblems()
		if a.problemsHeight() != height || a.logs.visible != output {
			t.Fatalf("after restart: height %d, output %v", a.problemsHeight(), a.logs.visible)
		}
	}
	a.showProblemsPanel()
	restart(183, false)
	a.showOutputPanel(true)
	restart(183, true)
	ext := &installedExtension{Manifest: &extbridge.Manifest{ID: "test", Name: "Tests"}}
	ch := a.logs.channel(ext, "Build")
	ch.add(parseOutput("private log text", nil))
	restart(183, true)
	if a.logs.current != nil || len(a.logs.channels) != 0 {
		t.Fatal("restored a stale channel")
	}
	a.logs.channel(ext, "Other")
	restart(183, true)
	a.logs.channel(ext, "Other")
	if build := a.logs.channel(ext, "Build"); a.logs.current != build || len(build.lines) != 0 {
		t.Fatal("did not restore the selected channel when it returned")
	}
	restart(183, true)
	other := a.logs.channel(ext, "Other")
	a.logs.selectChannel(other)
	a.logs.channel(ext, "Build")
	if a.logs.current != other {
		t.Fatal("late restore overrode an explicit selection")
	}
	a.showOutputPanel(false)
	restart(0, false)
}

func TestOutputScrollbarCursor(t *testing.T) {
	a := problemsApp(t)
	a.win = &window{}
	move := func(x, y, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != want {
			t.Fatalf("cursor at %d,%d = %d, want %d", x, y, a.win.cursor, want)
		}
	}
	a.showProblemsPanel()
	s := a.problemsList()
	y := s.origin() + s.stride/2
	move(a.w-scrollW-1, y, cursorHand)
	move(a.w-scrollW, y, cursorArrow)

	ch := &outputChannel{label: "Tests"}
	a.logs.current = ch
	a.showOutputPanel(true)
	ch.add(parseOutput(strings.Repeat("line\n", 50), nil))
	s = a.problemsList()
	s.moveTo(0)
	y = s.origin() + s.stride/2
	move(a.w-scrollW-1, y, cursorText)
	move(a.w-scrollW, y, cursorArrow)
	ch.lines[0].location = &outputLocation{Path: "demo.ts"}
	move(a.w-scrollW-1, y, cursorHand)
	move(a.w-scrollW, y, cursorArrow)
	thumb, _ := s.thumb()
	x := a.w - scrollCenterInset
	move(x, s.top()+1, cursorArrow)
	move(x, s.top()+s.height-1, cursorArrow)
	move(x, thumb+3, cursorArrow)
	a.mouse(event{kind: evDown, button: 1, x: x, y: thumb + 3})
	move(a.Width+60, thumb+3, cursorArrow)
	a.mouse(event{kind: evUp, button: 1, x: x, y: thumb + 3})
	ch.clear()
	ch.add(parseOutput("short", nil))
	move(x, y, cursorText)
}
