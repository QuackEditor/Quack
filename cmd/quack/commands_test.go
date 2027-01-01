package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func press(a *app, key string, mod modifiers) { a.key(command{key: key, mod: mod}.event()) }

func TestCtrlDeleteWhitespace(t *testing.T) {
	const gap = " \t\r\n  "
	for _, tc := range []struct {
		key, before, after, first string
	}{
		{"Backspace", "left  β_2" + gap, "right", "left  β_2right"},
		{"Delete", "left", gap + "β_2  right", "leftβ_2  right"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			a := scrollApp()
			a.focus = "code"
			d := a.doc()
			d.root = tiny(tc.before + tc.after)
			d.set(point(len(tc.before)))
			press(a, tc.key, ctrl)
			if got := contents(d.root); got != tc.first {
				t.Fatalf("first press got %q, want %q", got, tc.first)
			}
			press(a, tc.key, ctrl)
			if got := contents(d.root); got != "left  right" {
				t.Fatalf("second press got %q", got)
			}
			press(a, "Z", ctrl)
			checkText(t, a, tc.before+tc.after)
			press(a, tc.key, ctrl)
			d.lastType = time.Now().Add(-undoDebounce)
			press(a, tc.key, ctrl)
			press(a, "Z", ctrl)
			checkText(t, a, tc.first)
		})
	}
}

func TestPaletteCenteredWithRightSidebar(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 800, 560
	prepareStatusPainter(a)
	a.ui, a.files = a.small, a.small
	a.scrollCap = box{w: 5, h: 5}
	a.icons[iconScrollUp], a.icons[iconScrollDown] = a.icons[iconDown], a.icons[iconDown]
	a.openCommands()
	draw := func() []quad {
		a.list = a.list[:0]
		a.drawCommands()
		return a.list
	}
	want := a.commandLayout().panel
	closed := slices.Clone(draw())
	a.EmptyRightSidebar = true
	a.reserveWebSide()
	if a.w >= want.x+want.w {
		t.Fatal("expected palette to overlap the right sidebar")
	}
	if got := a.commandLayout().panel; got != want {
		t.Fatalf("palette moved from %+v to %+v", want, got)
	}
	if !slices.Equal(closed, draw()) {
		t.Fatal("right sidebar changed palette rendering")
	}
}

func TestPaletteCapturesSidebarHover(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 800, 560
	prepareStatusPainter(a)
	a.files = a.small
	a.scrollCap = box{w: 5, h: 5}
	a.icons[iconScrollUp], a.icons[iconScrollDown] = a.icons[iconDown], a.icons[iconDown]
	p, _ := a.sidebarPanes()
	draw := func() []quad {
		a.list = a.list[:0]
		a.drawSidebarPane(p)
		return a.list
	}
	a.mx, a.my = -1, -1
	idle := slices.Clone(draw())
	for _, x := range []int{a.Width - 40, a.Width - scrollCenterInset} {
		a.openCommands()
		l := a.commandLayout()
		y := l.list.y + commandHeight + 1
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.picker.selected != 1 || !slices.Equal(idle, draw()) {
			t.Fatalf("palette did not capture hover at (%d, %d)", x, y)
		}
		a.finishCommands(false)
		if slices.Equal(idle, draw()) {
			t.Fatalf("sidebar hover missing after dismissal at (%d, %d)", x, y)
		}
	}
}

func TestPaletteIsolation(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.set(cursor{7, 18})
	d.row, d.col = 12.25, 4.5
	a.search.set("kept")
	a.focus = "search"
	a.results = []result{{path: "file", pos: 42}}
	a.resultRow = 1.5
	press(a, "P", ctrl|shift)
	p := a.picker
	if p == nil || a.quick {
		t.Fatal("palette shortcut")
	}
	a.typed("no command has this name")
	press(a, "Return", 0)
	if a.picker == nil || len(p.matches) > 0 {
		t.Fatal("empty results")
	}
	press(a, "A", ctrl)
	a.typed("dpln")
	if len(p.matches) == 0 {
		t.Fatal("fuzzy match")
	}
	press(a, "Escape", 0)
	if a.picker != nil || a.focus != "search" || a.search.text != "kept" || a.resultRow != 1.5 || len(a.results) != 1 ||
		d.main() != (cursor{7, 18}) || d.row != 12.25 || d.col != 4.5 || d.dirty() {
		t.Fatal("palette disturbed editor or sidebar")
	}
	press(a, "P", ctrl)
	if !a.quick || a.focus != "search" {
		t.Fatal("Quick Open")
	}
}

func TestPaletteProjectActions(t *testing.T) {
	exe, err := os.Executable()
	must(t, err)
	for _, tc := range []struct {
		name    string
		restart restartRequest
	}{
		{"Switch Project", restartRequest{}},
		{"New Window", restartRequest{}},
		{"Reopen Window", restartRequest{exe: exe}},
		{"Restart Quack", restartRequest{exe: exe, all: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := previewApp(t)
			run := func() {
				t.Helper()
				a.focus = "search"
				press(a, "P", ctrl|shift)
				a.typed(tc.name)
				if len(a.picker.matches) == 0 || a.picker.matches[0].name != tc.name {
					t.Fatal("command missing from palette")
				}
				press(a, "Return", 0)
				if a.picker != nil || a.closeProject != (tc.name == "Switch Project") || a.newWindow != (tc.name == "New Window") {
					t.Fatal("wrong window action")
				}
				if a.quit != (tc.restart.exe != "") || a.restart != tc.restart {
					t.Fatalf("quit=%v restart=%+v", a.quit, a.restart)
				}
				if a.quit && a.focus != "search" {
					t.Fatal("lost focus before restart")
				}
				a.closeProject, a.newWindow = false, false
				a.quit, a.restart = false, restartRequest{}
			}
			run()
			a.open("a.go")
			a.typed("draft")
			d := a.doc()
			run()
			if a.doc() != d || !a.current().dirty() {
				t.Fatal("command disturbed the draft")
			}
			d.readOnly = true
			run()
		})
	}
}

func TestPaletteScrollHit(t *testing.T) {
	a := scrollApp()
	a.h = 560
	picked := -1
	a.choices("Pick", make([]string, 40), func(i int) { picked = i })
	l := a.commandLayout()
	s := l.scroll
	x, y := l.list.x+10, l.list.y+commandHeight-1
	if l.track.x-l.list.x-l.list.w != 5 || l.hit(l.track.x-1, y) != -1 {
		t.Fatal("expected a gap between the rows and scrollbar")
	}
	bar := l.scrollbar()
	if bar.top() != l.list.y-3 || bar.height != l.list.h+6 || bar.origin() != s.origin() || bar.limit() != s.limit() {
		t.Fatal("scrollbar should extend past both edges without shifting the results")
	}
	a.mouse(event{kind: evWheel, x: x, y: y, dy: -0.25, continuous: true})
	if s.offset() != 0 || s.destination() != 16 || !a.scrolling() {
		t.Fatal("fractional wheel input should start a smooth scroll")
	}
	a.animateScroll(s.motion.input)
	if s.offset() <= 0 || s.offset() >= 16 || l.hit(x, y) != 1 || l.hit(x, y-s.offset()) != 0 {
		t.Fatal("hit testing missed a partial row", s.offset())
	}
	if l.hit(l.track.x, y) != -1 || l.hit(x, l.list.y-1) != -1 {
		t.Fatal("scrollbar or header hit a command")
	}
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	a.animateScroll(time.Now().Add(time.Second))
	a.mouse(event{kind: evUp, x: x, y: y, button: 1})
	if picked != 1 || a.scrolling() || a.doc().row != 0 || a.TreeRow != 0 {
		t.Fatal("click did not pick the displayed row in isolation", picked)
	}
}

func TestPaletteScrollNavigation(t *testing.T) {
	a := scrollApp()
	a.h = 560
	a.openCommands()
	s := a.commandLayout().scroll
	press(a, "PageDown", 0)
	press(a, "PageDown", 0)
	if s.offset() != 0 || s.destination() != float64(2*s.height) || a.picker.selected != 2*s.pageRows() {
		t.Fatal("page repeats must accumulate before the next animation frame")
	}
	a.animateScroll(s.motion.input)
	if s.offset() <= 0 || s.offset() >= 2*s.height {
		t.Fatal("page did not animate")
	}
	a.typed("Save File")
	a.animateScroll(time.Now().Add(time.Second))
	l := a.commandLayout()
	if a.scrolling() || l.scroll.offset() != 0 || a.picker.selected != 0 || l.track.w != 0 {
		t.Fatal("filter kept the prior scroll or an unnecessary scrollbar")
	}
	a.mouse(event{kind: evWheel, x: l.list.x, y: l.list.y, dy: -1})
	if a.scrolling() || a.TreeRow != 0 {
		t.Fatal("short result list scrolled or passed the wheel to the sidebar")
	}
}

func TestPaletteExecution(t *testing.T) {
	for _, cmd := range commands {
		if cmd.id < selectLines || cmd.id > lowercase {
			continue
		}
		a, b := previewApp(t), previewApp(t)
		for _, app := range []*app{a, b} {
			app.open("a.go")
			app.typed("C\nb\nA\n")
			app.doc().carets = []cursor{{2, 6}, point(3)}
		}
		if cmd.key != "" {
			a.key(cmd.event())
		} else {
			a.runCommand(cmd)
		}
		press(b, "P", ctrl|shift)
		b.typed(cmd.name)
		if len(b.picker.matches) == 0 || b.picker.matches[0].id != cmd.id {
			t.Fatal(cmd.name)
		}
		press(b, "Return", 0)
		if b.picker != nil || b.focus != "code" || contents(a.doc().root) != contents(b.doc().root) || !reflect.DeepEqual(a.doc().carets, b.doc().carets) {
			t.Fatal(cmd.name, "direct and palette differ")
		}
	}
	a := previewApp(t)
	a.open("a.go")
	press(a, "P", ctrl|shift)
	a.typed("dup")
	press(a, "Down", 0)
	press(a, "Return", 0)
	if contents(a.doc().root) != "hello world\nhello world\n" || a.doc().main().Head != 0 {
		t.Fatal("duplicate up")
	}
	press(a, "P", ctrl|shift)
	l := a.commandLayout()
	a.mouse(event{kind: evWheel, x: l.list.x, y: l.list.y, dy: -2})
	if l.scroll.destination() == 0 {
		t.Fatal("wheel")
	}
	a.typed("dup")
	if a.picker.matches[0].id != duplicateUp {
		t.Fatal("last duplicate choice should be first")
	}
	a.typed("licate Line Down")
	a.mouse(event{kind: evDown, x: l.list.x, y: l.list.y, button: 1})
	if a.picker == nil {
		t.Fatal("command ran before release")
	}
	a.mouse(event{kind: evUp, x: l.list.x, y: l.list.y, button: 1})
	if a.picker != nil || a.doc().main().Head != 12 {
		t.Fatal("click duplicate down")
	}
	a.doc().carets = []cursor{point(3), point(1), point(4)}
	press(a, "U", ctrl)
	if len(a.doc().carets) != 2 || a.doc().main() != point(1) {
		t.Fatal("remove last cursor")
	}
}

func TestCommandNavigation(t *testing.T) {
	a := previewApp(t)
	must(t, os.MkdirAll(filepath.Join(a.root, "dir/sub"), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, "dir/sub/main.go"), []byte("top\n\tabc\n"), 0600))
	a.open("dir/sub/main.go")
	press(a, "Return", ctrl)
	if !a.current().Preview {
		t.Fatal("Ctrl+Enter kept a preview without a completion")
	}
	press(a, "Return", ctrl|shift)
	if a.current().Preview {
		t.Fatal("keep preview")
	}
	press(a, "G", ctrl)
	a.typed("2:0")
	press(a, "Return", 0)
	if a.dialog != "goto" {
		t.Fatal("accepted column zero")
	}
	press(a, "A", ctrl)
	a.typed("2:6")
	press(a, "Return", 0)
	if a.fileLocation() != "dir/sub/main.go:2:6" || a.doc().main() != point(6) {
		t.Fatal(a.fileLocation(), a.doc().main())
	}
	press(a, "Right", 0)
	press(a, "Left", alt)
	if a.doc().main() != point(0) {
		t.Fatal("ordinary movement in history")
	}
	press(a, "Right", alt)
	if a.doc().main() != point(7) {
		t.Fatal("forward")
	}
	a.open("b.go")
	press(a, "1", ctrl)
	a.typed("1") // SDL_EVENT_TEXT_INPUT from Ctrl+1 on X11
	if a.Active != 0 || a.doc().dirty() {
		t.Fatal("first tab")
	}
	press(a, "2", ctrl)
	press(a, "9", ctrl)
	if a.Active != 1 {
		t.Fatal("second tab")
	}
	press(a, "Left", alt)
	if a.Active != 0 || a.doc().main() != point(7) {
		t.Fatal("back across tabs")
	}
	a.search.set("a")
	press(a, "E", ctrl|shift)
	if a.focus != "tree" || a.searchMode() || a.entries[a.treeSelect].name != "dir/sub/main.go" {
		t.Fatal("reveal")
	}
	press(a, "Escape", 0)
	press(a, "W", ctrl)
	a.rename("dir")
	a.field.set("new")
	must(t, a.finishRename())
	waitForMove(t, a)
	press(a, "Escape", 0)
	press(a, "T", ctrl|shift)
	if a.activeName() != "new/sub/main.go" || a.current().Preview || len(a.Tabs) != 2 || a.doc().main() != point(7) {
		t.Fatal("reopen after rename")
	}
	a.typed("discard this long text")
	press(a, "W", ctrl)
	press(a, "D", 0)
	press(a, "T", ctrl|shift)
	if contents(a.doc().root) != "top\n\tabc\n" || a.doc().dirty() || a.doc().main().Head > a.doc().root.len() {
		t.Fatal("resurrected discarded edits")
	}
}

func TestSearchCommands(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	press(a, "F", ctrl)
	a.typed("l")
	if a.doc().main() != (cursor{2, 3}) {
		t.Fatal("first match while typing")
	}
	press(a, "F3", 0)
	press(a, "Escape", 0)
	press(a, "G", ctrl)
	press(a, "Escape", 0)
	press(a, "F3", 0)
	if a.doc().main() != (cursor{9, 10}) {
		t.Fatal("repeat", a.doc().main())
	}
	press(a, "F3", shift)
	if a.doc().main() != (cursor{3, 4}) {
		t.Fatal("previous")
	}
	a.doc().set(cursor{5, 0})
	press(a, "F", ctrl|shift)
	if a.search.text != "hello" || a.quick || a.focus != "search" {
		t.Fatal("search selection")
	}
	press(a, "Escape", 0)
	a.search.set("world")
	a.results = []result{{path: "b.go", group: true}, {path: "b.go", pos: 6}, {path: "c.go", group: true}, {path: "c.go", pos: 6}}
	a.resultSelect = 1
	for _, tc := range []struct {
		mod  modifiers
		name string
	}{{0, "b.go"}, {0, "c.go"}, {0, "b.go"}, {shift, "c.go"}} {
		press(a, "F4", tc.mod)
		if a.activeName() != tc.name || a.doc().main() != (cursor{6, 11}) {
			t.Fatal("result", a.activeName(), a.doc().main())
		}
	}
	a.clearSearch()
	press(a, "Left", alt)
	if a.activeName() != "b.go" || a.doc().main() != (cursor{6, 11}) {
		t.Fatal("preview history")
	}
}

func TestGitAndBracketJumps(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	a.changes = diffTracker{diffKey: diffKey{name: a.activeName(), snapshot: d.root}, gitDiff: gitDiff{hunks: []gitHunk{{line: 2, added: 3}, {line: 61, removed: 1}}}}
	for _, tc := range []struct {
		mod  modifiers
		line int
	}{{0, 2}, {0, 61}, {0, 2}, {shift, 61}} {
		press(a, "F7", tc.mod)
		if d.main() != point(d.root.start(tc.line)) {
			t.Fatal("Git change", d.main())
		}
	}
	d.root = tiny("(" + strings.Repeat("([])", 18000) + ") {")
	d.set(point(0))
	press(a, "F7", 0)
	if d.main() != point(0) {
		t.Fatal("stale Git changes")
	}
	press(a, "\\", ctrl|shift)
	if d.main() != point(d.root.len()-3) {
		t.Fatal("bracket", d.main())
	}
	press(a, "\\", ctrl|shift)
	if d.main() != point(0) {
		t.Fatal("reverse bracket")
	}
	d.set(point(d.root.len()))
	press(a, "\\", ctrl|shift)
	if d.main() != point(d.root.len()) {
		t.Fatal("unmatched")
	}
}

func TestCommandContexts(t *testing.T) {
	a := previewApp(t)
	press(a, "P", ctrl|shift)
	if a.picker == nil {
		t.Fatal("palette on empty window")
	}
	press(a, "Escape", 0)
	must(t, os.WriteFile(filepath.Join(a.root, "binary"), []byte{0, 1, 'X', 2, 'X'}, 0600))
	a.open("binary")
	press(a, "G", ctrl)
	a.typed("0x2")
	press(a, "Return", 0)
	if a.doc().main() != point(2) {
		t.Fatal("hex goto")
	}
	press(a, "P", ctrl|shift)
	a.typed("duplicate")
	if len(a.picker.matches) > 0 {
		t.Fatal("offered line edits in hex")
	}
	press(a, "Escape", 0)
	press(a, "F", ctrl)
	a.typed("X")
	if a.doc().main() != (cursor{2, 3}) {
		t.Fatal("first binary match while typing")
	}
	press(a, "P", ctrl|shift)
	if a.picker != nil || a.dialog != "find" {
		t.Fatal("dialog shortcut")
	}
	press(a, "Escape", 0)
	press(a, "F3", 0)
	if a.doc().main() != (cursor{4, 5}) || a.doc().dirty() {
		t.Fatal("hex find")
	}
}

func TestPaletteShowPanels(t *testing.T) {
	a := previewApp(t)
	a.w, a.h, a.scale = 960, 700, 1
	prepareStatusPainter(a)
	overviewGlyphs(a)
	show := func(name string, output bool) {
		t.Helper()
		press(a, "P", ctrl|shift)
		a.typed(name)
		if a.picker == nil || len(a.picker.matches) == 0 || a.picker.matches[0].name != name {
			t.Fatalf("missing %s", name)
		}
		press(a, "Return", 0)
		a.closeEmptyProblems()
		if a.problemsHeight() == 0 || a.logs.visible != output {
			t.Fatalf("%s did not open the empty panel", name)
		}
		a.drawProblems()
		b := a.problemsPanel()
		clickAt(a, b.x+80, b.y+problemsBar+12)
	}
	for i := 0; i < 2; i++ {
		show("Show Problems Panel", false)
	}
	a.review = &gitReview{page: &commitOverview{}}
	for i := 0; i < 2; i++ {
		show("Show Output Panel", true)
	}
	if a.logs.current != nil || len(a.logs.channels) != 0 || a.panelTools().pick.w != 0 {
		t.Fatal("empty output should have no channel picker")
	}
	ch := a.logs.channel(&installedExtension{Manifest: &extbridge.Manifest{ID: "test", Name: "Tests"}}, "Tests")
	if a.logs.current != ch || a.panelTools().pick.w == 0 {
		t.Fatal("first output channel did not become available")
	}
	show("Show Problems Panel", false)
}
