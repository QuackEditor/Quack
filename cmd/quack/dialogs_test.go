package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func clickPart(a *app, id dialogPart) {
	b := a.dialogLayout().parts[id]
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
	}
}

func TestDialogGeometry(t *testing.T) {
	a := scrollApp()
	for _, w := range []int{540, 680, 1190, 1920} {
		a.w, a.h, a.Width = w, 300, min(260, w-300)
		for _, mode := range []string{"find", "replace", "goto", "saveAs", "close", "trash", "download", "switch", "keepBranch"} {
			a.dialog = mode
			l := a.dialogLayout()
			if l.panel.x < 0 || l.panel.y < bar || l.panel.x+l.panel.w > w || l.panel.y+l.panel.h > a.h {
				t.Fatal(mode, l.panel)
			}
			if mode == "find" || mode == "replace" {
				if l.parts[toggleReplace].x != a.Width+8 || l.parts[dismissPanel].x != w-37 {
					t.Fatal(mode, "unexpected find bar margins", l.parts)
				}
			}
			for id, b := range l.parts {
				if b.w == 0 {
					continue
				}
				for _, x := range []int{b.x, b.x + b.w - 1} {
					for _, y := range []int{b.y, b.y + b.h - 1} {
						if !l.panel.has(x, y) || l.hit(x, y) != dialogPart(id) {
							t.Fatal(mode, id, b)
						}
					}
				}
			}
		}
	}
}

func TestConfirmCloseActions(t *testing.T) {
	for _, id := range []dialogPart{closeSave, closeCancel, closeDiscard} {
		a := previewApp(t)
		a.h = 500
		a.open("a.go")
		a.typed("draft ")
		a.key(event{ctrl: true, key: "W"})
		if a.dialog != "close" || a.closeFocus != closeSave {
			t.Fatal("missing confirmation")
		}
		b := a.dialogLayout().parts[closeDiscard]
		a.mouse(event{kind: evDown, button: 1, x: b.x + 2, y: b.y + 2})
		a.mouse(event{kind: evUp, button: 1, x: 10, y: 100})
		a.mouse(event{kind: evDown, button: 1, x: 10, y: 100})
		a.mouse(event{kind: evWheel, x: 10, y: 100, dy: -1})
		if a.dialog != "close" || a.doc() == nil || a.scrolling() {
			t.Fatal("click or wheel escaped the confirmation")
		}
		clickPart(a, id)
		if a.dialog != "" {
			t.Fatal("dialog still visible")
		}
		if id == closeSave {
			if a.saving == nil || !a.finishSave(true) {
				t.Fatal("failed to save")
			}
		}
		if id == closeCancel {
			if a.doc() == nil || !a.doc().dirty() || contents(a.doc().root) != "draft hello world\n" {
				t.Fatal("cancel lost draft")
			}
		} else if a.doc() != nil {
			t.Fatal("file still open")
		}
		data, err := os.ReadFile(filepath.Join(a.root, "a.go"))
		must(t, err)
		want := "hello world\n"
		if id == closeSave {
			want = "draft " + want
		}
		if string(data) != want {
			t.Fatalf("action %d wrote %q", id, data)
		}
	}
}

func TestTabCloseHoverAndKeyboard(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("edit")
	tab := tabArea{box{a.Width, 0, 124, bar}, 0}
	a.tabs = []tabArea{tab}
	b := tab.closeBox()
	e := event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y - 1}
	a.mouse(e)
	if a.dialog != "" {
		t.Fatal("close outside highlighted area")
	}
	e.y = bar / 2
	a.mouse(e)
	if a.dialog != "" {
		t.Fatal("prompted on press")
	}
	e.kind = evUp
	a.mouse(e)
	if a.dialog != "close" {
		t.Fatal("close target did not prompt")
	}
	a.key(event{key: "Left"})
	a.key(event{key: "Return"})
	if a.dialog != "" || a.doc() == nil || !a.doc().dirty() {
		t.Fatal("keyboard cancel lost edit")
	}
	a.removeTab(0, false)
	a.key(event{key: "Return"})
	if a.saving == nil || !a.finishSave(true) || a.doc() != nil {
		t.Fatal("Enter should save and close")
	}
}

func TestFindPanelActions(t *testing.T) {
	a := previewApp(t)
	a.w, a.h = 540, 330
	a.open("a.go")
	a.doc().root = tiny("one two one")
	a.key(event{ctrl: true, key: "F"})
	clickPart(a, nextMatch)
	if !a.doc().main().empty() {
		t.Fatal("empty search moved cursor")
	}
	a.typed("one")
	if a.doc().main() != (cursor{0, 3}) || a.findBarHeight() == 0 {
		t.Fatal("typing did not select the first match")
	}
	clickPart(a, prevMatch)
	if a.doc().main() != (cursor{8, 11}) {
		t.Fatal("previous didn't wrap")
	}
	a.key(event{key: "Return", shift: true})
	if a.doc().main() != (cursor{0, 3}) {
		t.Fatal("Shift+Enter didn't find previous")
	}
	clickPart(a, toggleReplace)
	if a.dialog != "replace" || a.focus != "replacement" {
		t.Fatal("didn't expand")
	}
	a.typed("new")
	clickPart(a, replaceOne)
	if contents(a.doc().root) != "new two one" || a.doc().main() != (cursor{8, 11}) {
		t.Fatal("replace or advance failed")
	}
	clickPart(a, replaceEvery)
	if contents(a.doc().root) != "new two new" {
		t.Fatal("replace all failed")
	}
	clickPart(a, dismissPanel)
	if a.dialog != "" || a.focus != "code" {
		t.Fatal("failed to dismiss find")
	}
}

func TestReplacePreviewAndSelection(t *testing.T) {
	a := previewApp(t)
	a.w, a.h = 1100, 720
	a.open("a.go")
	d := a.doc()
	d.root = tiny("one two one")
	d.set(point(4))
	a.prompt("replace")
	a.typed("one")
	d.set(point(4)) // Manually move away from the live match to preview the next one.
	a.key(event{key: "Tab"})
	a.typed("new")
	if d.main() != point(4) || a.replaceOneLabel() != "Find next" || a.matchSummary().label != "2 of 2" {
		t.Fatal("preview must describe the next hit without selecting it")
	}
	clickPart(a, replaceOne)
	if contents(d.root) != "one two one" || d.main() != (cursor{8, 11}) || a.matchSummary().label != "2 of 2" {
		t.Fatal("first press should only select the preview")
	}
	d.set(cursor{11, 8})
	if a.replaceOneLabel() != "Replace" || a.matchSummary().preview() {
		t.Fatal("reversed selection should still be replaceable")
	}
	clickPart(a, replaceOne)
	if contents(d.root) != "one two new" || d.main() != (cursor{0, 3}) {
		t.Fatal("second press should replace and advance")
	}
}

func TestReplacePreviewRevealsClippedHit(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.Width = 880, 580, 280
	d := a.doc()
	d.root = tiny(strings.Repeat("x", 90) + "flag")
	a.prompt("replace")
	if a.findBarHeight() == 0 {
		t.Fatal("the editor is wide enough to dock the panel")
	}
	a.typed("flag")
	a.key(event{key: "Tab"})
	columns := a.editorColumns()
	if d.main() != (cursor{90, 94}) || int(columns.destination())+columns.height < 94*a.cw {
		t.Fatal("live search did not reveal the hit")
	}
}

func TestFindWithNoHits(t *testing.T) {
	a := scrollApp()
	a.prompt("replace")
	a.typed("absent")
	for _, id := range []dialogPart{prevMatch, nextMatch, replaceOne, replaceEvery} {
		if !a.disabledPart(id) {
			t.Fatal("enabled action with zero matches", id)
		}
	}
	a.field.set("xx")
	if a.disabledPart(nextMatch) {
		t.Fatal("matching query did not restore navigation")
	}
	// A large file with no synchronous count is not a zero-match result.
	a.doc().root = tiny(strings.Repeat(" ", 1<<20) + "xx")
	if a.disabledPart(replaceOne) {
		t.Fatal("uncounted search must remain available")
	}
}

func TestPreviousAcrossWindow(t *testing.T) {
	root := tiny("prefix token" + strings.Repeat("x", 128*1024+2))
	root = root.replace(10, 11, "e")
	if got := findPrevious(root, []byte("token"), root.len()); got != 7 {
		t.Fatal("missed split match", got)
	}
	if got := findPrevious(root, []byte("absent"), 0); got != -1 {
		t.Fatal("unexpected match", got)
	}
}

func TestGoToLinePanel(t *testing.T) {
	a := scrollApp()
	a.h = 400
	d := a.doc()
	d.src = &source{}
	d.set(point(d.root.start(23) + 2))
	s := &a.status
	s.cursor = box{500, a.contentBottom(), 90, statusHeight}
	s.indent = box{590, a.contentBottom(), 95, statusHeight}
	click := func(b box) {
		for _, k := range []int{evDown, evUp} {
			a.mouse(event{kind: k, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		}
	}
	a.key(event{ctrl: true, key: "G"})
	l := a.dialogLayout()
	p := l.panel
	if a.dialog != "goto" || a.focus != "dialog" || a.field.text != "24" || a.field.at != 2 || a.field.anchor != 0 {
		t.Fatal("expected current line selected on open")
	}
	if p.x+p.w/2 != s.cursor.x+s.cursor.w/2 || p.y+p.h != s.cursor.y-8 {
		t.Fatal("panel not anchored above cursor status", p)
	}
	a.typed("42")
	clickPart(a, jumpLine)
	if a.dialog != "" || a.focus != "code" || d.main() != point(d.root.start(41)) {
		t.Fatal("Go button didn't move to the requested line")
	}
	click(s.cursor)
	if a.dialog != "goto" || a.field.text != "42" {
		t.Fatal("cursor click did not reopen panel")
	}
	for _, text := range []string{"", "0", "-3", "invalid"} {
		a.field.set(text)
		a.key(event{key: "Return"})
		clickPart(a, jumpLine)
		if a.dialog != "goto" || !a.disabledPart(jumpLine) || d.main() != point(d.root.start(41)) {
			t.Fatalf("invalid input %q should leave the panel open", text)
		}
	}
	a.typed(" 7 ")
	a.key(event{key: "Keypad Enter"})
	if d.main() != point(d.root.start(6)) || a.dialog != "" || a.focus != "code" {
		t.Fatal("keyboard jump failed")
	}
	click(s.cursor)
	click(s.cursor)
	if a.dialog != "" || a.focus != "code" {
		t.Fatal("clicking the active cursor label should dismiss the panel")
	}
	click(s.cursor)
	clickPart(a, dismissPanel)
	if a.dialog != "" || d.main() != point(d.root.start(6)) {
		t.Fatal("close changed location")
	}
	click(s.cursor)
	click(s.indent)
	if a.dialog != "" || s.menu != 0 {
		t.Fatal("click passed through Go to line")
	}
	click(s.indent)
	if a.dialog != "" || s.menu != statusIndent {
		t.Fatal("overlapping status panels")
	}
	click(s.cursor)
	if a.dialog != "" || s.menu != 0 {
		t.Fatal("click passed through indentation menu")
	}
	click(s.cursor)
	if a.dialog != "goto" || s.menu != 0 {
		t.Fatal("could not switch back from indentation")
	}
	a.typed("58")
	a.key(event{key: "Escape"})
	if a.dialog != "" || d.main() != point(d.root.start(6)) || d.dirty() {
		t.Fatal("Escape should cancel without moving the caret")
	}
}

func TestFindBarReservesEditorSpace(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 1100, 720
	d := a.doc()
	full := a.editorList()
	line := full.pageRows() - 1
	at := d.root.start(line)
	d.set(cursor{at, at + 2})
	a.prefs.ScrollSpeed = 0
	for _, mode := range []string{"find", "replace"} {
		a.prompt(mode)
		s, l := a.editorList(), a.dialogLayout()
		if s.top()+s.height != l.panel.y || l.panel.y+l.panel.h != a.contentBottom() || a.editorRegion(a.w-4, l.panel.y+2) != outsideEditor {
			t.Fatal("find controls overlap document or minimap", mode, s, l.panel)
		}
		if s.pad+(line+1)*s.stride-int(s.destination()) > s.height {
			t.Fatal("bar covered the selected text", mode)
		}
	}
	clickPart(a, caseOption)
	if !a.options.IgnoreCase {
		t.Fatal("case button missed")
	}
	clickPart(a, toggleReplace)
	if a.dialog != "find" || a.editorList().height >= full.height {
		t.Fatal("collapsing Replace closed the bar")
	}
	a.w = 630
	if a.findBarHeight() == 0 || a.editorList().height >= full.height {
		t.Fatal("narrow bar did not reserve space")
	}
	a.w = 1100
	clickPart(a, dismissPanel)
	if a.editorList().height != full.height {
		t.Fatal("closing Find did not restore editor height")
	}
}

func TestFindBarCompactOptions(t *testing.T) {
	a := scrollApp()
	a.h = 300
	a.prompt("replace")
	for _, tc := range []struct{ width, caseWidth, wordWidth int }{
		{800, 106, 106}, {560, 30, 30}, {300, 30, 30},
	} {
		a.w = a.Width + tc.width
		l := a.dialogLayout()
		if l.panel.y != a.editorList().top()+a.editorList().height ||
			l.parts[caseOption].w != tc.caseWidth || l.parts[wordOption].w != tc.wordWidth {
			t.Fatal("unexpected docked layout", tc, l)
		}
		if l.textBox(queryField).w < 30 || l.textBox(replaceField).w < 30 {
			t.Fatal("field too narrow", tc, l)
		}
	}
	for width := 800; width >= 300; width-- {
		a.w = a.Width + width
		l := a.dialogLayout()
		icon := l.textBox(queryField).x-l.parts[queryField].x > 10
		if (l.parts[caseOption].w > 30) != (width >= 781) ||
			(l.parts[regexOption].w > 30) != (width >= 781) || l.parts[caseOption].w != l.parts[wordOption].w ||
			(l.count > 0) != (width >= 543) || icon != (width >= 463) {
			t.Fatal("unexpected Find controls at width", width, l)
		}
	}
}

func TestFindTypingSelectsFirstMatch(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("abc ax ax")
	d.set(point(8))
	a.prompt("find")
	a.typed("a")
	if d.main() != (cursor{0, 1}) {
		t.Fatal(d.main())
	}
	a.typed("x")
	if d.main() != (cursor{4, 6}) {
		t.Fatal(d.main())
	}
	clickPart(a, nextMatch)
	if d.main() != (cursor{7, 9}) {
		t.Fatal(d.main())
	}
	a.key(event{key: "Backspace"})
	if d.main() != (cursor{0, 1}) {
		t.Fatal(d.main())
	}
}

func confirmationApp(t *testing.T) *app {
	a := scrollApp()
	a.palette = &themes[0]
	a.dialogTitle = a.strong
	a.dialogTitle.glyphs['“'] = glyph{advance: 6}
	a.dialogTitle.glyphs['”'] = glyph{advance: 6}
	info, err := os.Stat(".")
	must(t, err)
	a.trash = &trashRequest{name: "folder", info: info}
	a.checkout = &checkoutRequest{head: "1234567", id: "7654321"}
	a.pendingStage = &stageRequest{item: entry{name: "test.go"}}
	a.download = &downloadRequest{name: "file.go", size: 2048}
	a.revision = &revisionPreview{commit: historyCommit{id: "save-123456", file: &fileVersion{local: true}}}
	return a
}

func TestRestoreDialogFilename(t *testing.T) {
	a := confirmationApp(t)
	a.dialog = "restoreRevision"
	a.current().Name = "cmd/quack/a-long-file-name-that-should-fit-in-the-available-space.go"
	prefix, name, suffix := a.restoreTitle()
	for _, w := range []int{1200, 520} {
		a.w = w
		l := a.dialogLayout()
		room := l.panel.w - confirmationTitleInset - a.width(&a.dialogTitle, prefix+suffix)
		want := min(w-32, max(440, confirmationTitleInset+a.width(&a.dialogTitle, prefix+name+suffix)))
		if l.panel.x != (w-l.panel.w)/2 || l.panel.w != want || (a.fitName(&a.dialogTitle, name, room) == name) != (w == 1200) {
			t.Fatal(w, l.panel, room)
		}
	}
}

func TestConfirmationEditorWidth(t *testing.T) {
	a := confirmationApp(t)
	a.w, a.Width = 1600, 320
	for _, mode := range []string{"trash", "close", "closeGroup", "restoreRevision", "switch", "keepBranch", "stage", "download"} {
		a.dialog = mode
		panel := a.dialogLayout().panel
		if panel.x != (a.w-panel.w)/2 || panel.w > 514 {
			t.Fatal(mode, panel)
		}
	}
	for _, base := range []string{"quack", "file_history_test.go"} {
		request := trashRequest{name: filepath.Join("cmd", "nested", base)}
		prefix, name, suffix := request.title()
		if got := prefix + name + suffix; got != "Move “"+base+"” to Trash?" {
			t.Fatal(got)
		}
	}
}

func TestTrashConfirmationFitsContent(t *testing.T) {
	a := confirmationApp(t)
	a.dialog = "trash"
	for _, base := range []string{"activation_test.go", strings.Repeat("x", 90) + ".go", strings.Repeat("x", 180) + ".go"} {
		a.trash.name = filepath.Join(strings.Repeat("dir/", 30), base)
		b := a.dialogLayout().panel
		want := min(a.w-32, max(440, confirmationTitleInset+a.width(&a.dialogTitle, "Move “"+base+"” to Trash?")))
		if b.x != (a.w-want)/2 || b.w != want {
			t.Fatal(b, want)
		}
	}
}

func TestDialogInputWidth(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.files = a.ui
	a.welcome = &welcomeScreen{}
	a.w = 1400
	for _, mode := range []string{"saveAs", "ssh"} {
		a.dialog = mode
		a.field.set("short")
		small := a.dialogLayout().panel
		a.field.set(strings.Repeat("x", 130))
		l := a.dialogLayout()
		if l.panel.w <= small.w || l.panel.w >= a.w-32 || l.textBox(queryField).w < a.width(&a.files, a.field.text) {
			t.Fatal(mode, l.panel)
		}
	}
}

func TestDialogCenterWithRightSidebar(t *testing.T) {
	a := confirmationApp(t)
	a.h, a.Width = 701, 240
	a.current().Name = strings.Repeat("long", 50) + ".go"
	for _, mode := range []string{"restoreRevision", "trash", "close", "closeGroup", "switch", "keepBranch", "stage", "download", "ssh", "saveAs"} {
		a.dialog = mode
		a.w, a.web.width = 1001, 0
		want := a.dialogLayout()
		if want.panel.x != (1001-want.panel.w)/2 || mode != "saveAs" && want.panel.y != (a.h-want.panel.h)/2 {
			t.Fatal(mode, want.panel)
		}
		for _, side := range []int{260, 440} {
			a.w, a.web.width = 1001-side, side
			got := a.dialogLayout()
			if got.panel != want.panel || got.parts != want.parts {
				t.Fatal(mode, side, got.panel, want.panel)
			}
			if mode == "restoreRevision" {
				b := got.parts[closeSave]
				x, y := b.x+b.w/2, b.y+b.h/2
				if x <= a.w || got.hit(x, y) != closeSave {
					t.Fatal("Restore button over sidebar", b)
				}
			}
		}
	}
}

func TestRestoreDialogOverRightSidebar(t *testing.T) {
	a := confirmationApp(t)
	a.dialog = "restoreRevision"
	a.h = 600
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.panelShadow = box{1, 1, 160, 160}
	a.icons[iconRestore] = box{w: 20, h: 20}
	for i := range a.disks {
		a.disks[i] = box{w: 2 * i, h: 2 * i}
	}
	draw := func(side int) []quad {
		a.w, a.web.width = 960-side, side
		a.full()
		a.list = nil
		a.overlay()
		return a.list
	}
	want := draw(0)
	got := draw(410)
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("Restore drew %d quads over sidebar, want %d", len(got), len(want))
	}
}
