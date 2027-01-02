package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDetectIndent(t *testing.T) {
	for _, test := range []struct {
		path, text string
		want       indentation
	}{
		{"main.go", "package main\n", indentation{4, true}},
		{"file.go", "a\n  b\n    c\n    d\n    e\n  f", indentation{2, false}},
		{"code.py", "if x:\n    if y:\n        f()\n        g()", indentation{4, false}},
		{"page.js", "x\n  \n   a\n      b\n   c\n", indentation{3, false}},
		{"data.txt", "x\n  a\n\tb\n\t\tc\n\td\n", indentation{4, true}},
		{"data.txt", "a\n b\n  c\n d\n", indentation{1, false}},
		{"data.txt", "a\r\n        b\r\n                c\r\n", indentation{8, false}},
		{"empty.txt", "", indentation{2, false}},
	} {
		d := document{path: test.path, root: tiny(test.text)}
		if got := d.detectIndent(); got != test.want {
			t.Errorf("%s %q: got %+v, want %+v", test.path, test.text, got, test.want)
		}
	}
}

// Seed the status bar's cached masks and glyphs for drawing without GL.
func prepareStatusPainter(a *app) {
	a.scale, a.palette = 1, &themes[0]
	a.full()
	for _, id := range []symbol{iconBranch, iconGitDiff, iconFile, iconDown, iconRegular, iconVim, iconEmacs, iconWrap, iconDot, iconPalette} {
		a.icons[id] = box{x: int(id), w: 20, h: 20}
	}
	a.disks[4], a.disks[5] = box{w: 8, h: 8}, box{w: 10, h: 10}
	a.small.glyphs = make(map[rune]glyph)
	for r := ' '; r <= '~'; r++ {
		a.small.glyphs[r] = glyph{at: box{w: 7, h: 12}, advance: 7}
	}
	a.small.glyphs['·'], a.small.glyphs['…'] = a.small.glyphs['.'], a.small.glyphs['.']
	a.caption.glyphs = a.small.glyphs
	a.files.glyphs, a.graphStrong.glyphs = a.small.glyphs, a.small.glyphs
}

func TestStatusIconColors(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1000, 400
	a.git.branch, a.git.count = "main", 5
	a.current().Name = "plain" // a type without an extension has the page icon
	prepareStatusPainter(a)
	a.drawStatus()
	for _, id := range []symbol{iconBranch, iconGitDiff, iconFile} {
		if !slices.ContainsFunc(a.list, func(q quad) bool {
			return int(q.u) == a.icons[id].x && q.color == a.dim
		}) {
			t.Errorf("expected status icon %d in the theme's dim color", id)
		}
	}
}

func TestStatusKeyboardMode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 540, 400
	prepareStatusPainter(a)
	for i, mode := range keyboardModes {
		a.list = nil
		a.drawStatus()
		b := a.status.keyboard
		x, y := b.x+b.w/2, b.y+b.h/2
		if b.x < a.status.indent.x+a.status.indent.w || !b.has(x, a.contentBottom()) || b.x+b.w > a.w {
			t.Fatal("keyboard button overlaps other controls or leaves the status bar", b)
		}
		found := false
		for _, q := range a.list {
			if int(q.u) == int(keyboardModeIcons[mode]) && int(q.x)+int(q.w)/2 == x && int(q.y)+int(q.h)/2 == y {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s icon in the keyboard button", mode)
		}
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		if a.picker == nil {
			t.Fatal("press did not open the picker")
		}
		a.drawStatus()
		a.mouse(event{kind: evUp, x: x, y: y, button: 1})
		if p := a.picker; p == nil || len(p.matches) != len(keyboardModes) || p.selected != i || p.matches[i].name != mode {
			t.Fatalf("expected the keyboard picker with %s selected", mode)
		}
		press(a, "Down", 0)
		press(a, "Return", 0)
	}
	checkText(t, a, "hello")
}

func TestStatusBranchExpandsWithWindow(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.git.branch = "codex/expand-the-branch-name-in-the-bottom-status-bar"
	a.git.count, a.h = 1, 400
	a.git.paths = map[string]gitMark{"a.go": {kind: gitModified}}
	prepareStatusPainter(a)
	full := 36 + a.width(&a.small, a.git.branch)
	previous := 0
	for width := 540; width <= 1200; width++ {
		a.w, a.list = width, a.list[:0]
		a.full()
		a.drawStatus()
		s := a.status
		if s.branch.w < previous || s.branch.x+s.branch.w != s.branches.x || s.branches.x+s.branches.w != s.git.x || s.git.x+s.git.w > s.path.x || s.path.x+s.path.w > s.cursor.x {
			t.Fatalf("window %d, previous branch width %d, status %+v", width, previous, s)
		}
		previous = s.branch.w
	}
	if previous != full {
		t.Fatalf("wide branch button has width %d, want %d", previous, full)
	}
}

func TestStatusGroupLayout(t *testing.T) {
	a := keyApp(t, emacsMode, strings.Repeat("x", 123456))
	prepareStatusPainter(a)
	a.git.branch, a.git.count = "feature/long-branch-name", 1234
	a.focus, a.keys.emacs.mark = "code", true
	a.current().Name = "long/file/name.ts"
	a.doc().set(point(a.doc().root.len()))
	a.h = 300
	for _, width := range []int{540, 600, 720, 990, 1240} {
		a.w, a.list = width, nil
		a.full()
		a.drawStatus()
		s := a.status
		right := 0
		for i, b := range []box{s.branch, s.git, s.path, s.cursor, s.indent, s.wrap, s.language, s.color, s.keyboard} {
			if i == 2 && b.w == 0 {
				continue
			}
			if b.w <= 0 || b.x < right || b.x+b.w > width {
				t.Fatal("overlapping or missing controls", width, b, s)
			}
			right = b.x + b.w
		}
		if s.wrap.w != s.keyboard.w || !slices.ContainsFunc(a.list, func(q quad) bool {
			return int(q.u) == a.icons[iconWrap].x && int(q.x)+int(q.w)/2 == s.wrap.x+s.wrap.w/2
		}) {
			t.Fatal("expected the wrap icon beside text formatting", s)
		}
	}
}

func TestStatusIndentationAndSession(t *testing.T) {
	a := previewApp(t)
	a.h = 400
	root := a.root
	must(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("x\r\n\tf()\r\n"), 0600))
	a.open("a.go")
	d := a.doc()
	if d.eol != "\r\n" || d.indent != (indentation{4, true}) {
		t.Fatal("document defaults")
	}
	a.status.indent = box{600, a.contentBottom(), 95, statusHeight}
	a.status.cursor = box{490, a.contentBottom(), 110, statusHeight}
	click := func(b box) {
		for _, k := range []int{evDown, evUp} {
			a.mouse(event{kind: k, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		}
	}
	click(a.status.indent)
	l := a.indentLayout()
	click(l.buttons[indentSpaces])
	click(l.buttons[indentFirst+2])
	if a.status.menu != statusIndent || d.indent != (indentation{3, false}) || d.dirty() || !a.current().Preview {
		t.Fatal("size/type must change independently without editing the buffer")
	}
	a.key(event{key: "Escape"})
	click(a.status.cursor)
	if a.dialog != "goto" {
		t.Fatal("missing jump to line dialog")
	}
	a.key(event{key: "Escape"})
	// Replacing a preview, renaming the file and reopening the project
	// should preserve a manual override only for its intended file.
	a.open("b.go")
	if a.doc().indent != (indentation{4, true}) {
		t.Fatal("override leaked to another file")
	}
	must(t, a.session.rename("a.go", "moved.go", a.prefs))
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	a.session = s
	a.open("moved.go")
	d = a.doc()
	if d.indent != (indentation{3, false}) || contents(d.root) != "x\r\n\tf()\r\n" {
		t.Fatal("lost override or rewrote the original indentation")
	}
	d.set(point(d.root.end(1)))
	a.key(event{key: "Return"})
	a.key(event{key: "Tab"})
	if contents(d.root) != "x\r\n\tf()\r\n      \r\n" {
		t.Fatalf("new indent %q", contents(d.root))
	}
	a.key(event{key: "Tab", shift: true})
	if contents(d.root) != "x\r\n\tf()\r\n   \r\n" {
		t.Fatal("unindent ignored size")
	}
	d.history(false)
	d.history(false)
	d.history(false)
	a.chooseIndent(indentAuto)
	if d.indent != (indentation{4, true}) || len(a.Indents) != 0 {
		t.Fatal("reset should detect the original again")
	}
}

func TestTabSizeIndex(t *testing.T) {
	// At small sizes the plain line wins. The tabbed line spans pages
	// and takes over for larger settings.
	plain := strings.Repeat("x", 2*pageSize+50)
	tabbed := strings.Repeat("π", pageSize) + "\t" + strings.Repeat("x", pageSize) + strings.Repeat("\t", 10)
	root := tiny(plain + "\r\n" + tabbed + "\r\ntail")
	for _, tree := range []*tree{root, root.replace(11, 14, "\t"), root.replace(0, len(plain)+2, "")} {
		lines := strings.Split(contents(tree), "\n")
		for size := 1; size <= maxTabSize; size++ {
			widest := 0
			for i, s := range lines {
				s = strings.TrimSuffix(s, "\r")
				width := utf8.RuneCountInString(s) + (size-1)*strings.Count(s, "\t")
				widest = max(widest, width)
				col, line := tree.xy(tree.end(i), size)
				if col != width || line != i || tree.offset(i, width, size) != tree.end(i) {
					t.Fatalf("size %d: line %d ends at %d, want %d", size, i, col, width)
				}
			}
			if got := tree.widestLine(size); got != widest {
				t.Fatalf("size %d: widest %d, want %d", size, got, widest)
			}
		}
	}
}

func TestStatusCursorAndViewport(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	d.root = tiny("line\n\tπX\n" + strings.Repeat("\t", 40))
	d.indent = indentation{6, true}
	d.carets = []cursor{point(0), {5, 8}}
	if pos, detail := d.cursorStatus(); pos != "Ln 2, Col 8" || detail != "2 cursors  ·  2 selected" {
		t.Fatalf("cursor summary %q, %q", pos, detail)
	}
	if a.at(a.codeX()+7*a.cw, bar+codePad+a.lh) != 8 {
		t.Fatal("tab width disagrees with hit testing")
	}
	if a.editorColumns().limit() != (40*6+3)*a.cw-(a.codeRight()-a.codeX()) {
		t.Fatal("horizontal scrolling ignored the new width")
	}
	for _, s := range []scrollList{a.editorList(), a.sidebarList()} {
		if bar+s.height != a.h-statusHeight {
			t.Fatal("pane extends beneath the status bar")
		}
	}
}

func TestStatusTracksWorkingBuffer(t *testing.T) {
	d := &document{root: tiny("\ufeffx\n")}
	var s statusBar
	s.fileInfo(d)
	if s.encoding != "UTF-8 BOM" || !strings.HasPrefix(s.info, "5 B") || !strings.HasSuffix(s.info, "2 lines") {
		t.Fatal(s)
	}
	d.root = d.root.replace(0, d.root.len(), "π")
	s.fileInfo(d)
	if s.encoding != "UTF-8" || !strings.HasPrefix(s.info, "2 B") || !strings.HasSuffix(s.info, "1 line") {
		t.Fatal(s)
	}
}

func TestStatusButtonEdges(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	prepareStatusPainter(a)
	a.w, a.h = 1000, 401
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		a.full()
		b := box{21, a.h - statusHeight, 100, statusHeight}
		for _, y := range []int{b.y + 1, a.h - 1} {
			a.mx, a.my = b.x+10, y
			a.list = nil
			a.drawStatusButton(b, true)
			top, bottom := a.px(b.y)+1, a.px(a.h)
			if len(a.list) != 2 || int(a.list[0].y) != top {
				t.Fatal("hover must meet the top divider", dpi, a.list)
			}
			for _, q := range a.list {
				if int(q.y)+int(q.h) != bottom {
					t.Fatal("hover and underline must reach the bottom", dpi, q, bottom)
				}
			}
		}
	}
}

func TestStatusButtonFill(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1000, 400
	a.git.branch = "main"
	a.gitView = &gitView{}
	prepareStatusPainter(a)
	a.mx, a.my = -1, -1
	a.drawStatus()
	b := a.status.git
	face := box{b.x + 2, b.y + 1, b.w - 4, b.h - 1}
	filled := func() bool {
		a.list = nil
		a.drawStatus()
		return slices.Contains(a.list, quad{uint16(face.x), uint16(face.y), uint16(face.w), uint16(face.h), -1, 0, a.toolHover()})
	}
	if filled() || !statusUnderlined(a, a.status.git) || slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.active }) {
		t.Fatal("an open view should only underline its button")
	}
	a.mx, a.my = face.x+1, face.y+1
	if !filled() || !statusUnderlined(a, a.status.git) {
		t.Fatal("expected a square fill under the pointer")
	}
	a.mx, a.my = -1, -1
	a.gitView = nil
	a.runCommand(command{id: pickKeyboardMode})
	a.list = nil
	a.drawStatus()
	if !statusUnderlined(a, a.status.keyboard) || statusUnderlined(a, a.status.branches) {
		t.Fatal("expected an underline for the open picker only")
	}
}

func TestStatusFileType(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1200, 400
	prepareStatusPainter(a)
	typed := func() bool {
		a.list = nil
		a.full()
		a.drawStatus()
		return slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.teal })
	}
	if a.current().Name = "a"; typed() {
		t.Fatal("type for a plain file")
	}
	if a.current().Name = "a.go"; !typed() {
		t.Fatal("missing file type")
	}
	if s := a.status.path; s.w != statusFileLabel+a.width(&a.small, "a.go")+statusFileIcon {
		t.Fatal("uneven padding around the file", s)
	}
	a.typed("x")
	if !typed() || !slices.ContainsFunc(a.list, func(q quad) bool { return int(q.u) == a.icons[iconDot].x && q.color == a.blue }) {
		t.Fatal("an unsaved file needs both its type and the dot")
	}
	a.review = &gitReview{item: entry{name: "b.go", staged: true}}
	if !typed() {
		t.Fatal("missing file type in a review")
	}
	a.review = nil
	a.history = &gitHistory{inspect: &commitInspector{commitDetails: commitDetails{paths: []string{"c.go"}}}}
	if a.git.branch = "main"; !typed() {
		t.Fatal("missing file type in a commit")
	}
	path := a.status.path
	clickAt(a, path.x+path.w/2, path.y+path.h/2)
	// Without a clipboard, a warning takes the place of the confirmation.
	if typed(); a.status.copied == (a.noticeIcon == iconWarning) {
		t.Fatal("copying the path should confirm or warn", a.status.copied, a.notice)
	}
	a.status.copied = true
	a.mouse(event{kind: evMouse, x: a.status.git.x + 5, y: path.y + 5})
	if a.status.copied {
		t.Fatal("confirmation outlived the hover")
	}
}

func TestStatusLineChanges(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1200, 400
	a.git.branch = "main"
	prepareStatusPainter(a)
	colored := func() (green, red bool) {
		a.list = nil
		a.full()
		a.drawStatus()
		for _, q := range a.list {
			green, red = green || q.color == a.gitNew, red || q.color == a.red
		}
		return green, red
	}
	if green, red := colored(); green || red {
		t.Fatal("counts outside a comparison")
	}
	a.review = &gitReview{item: entry{name: "b.go", staged: true}, reviewData: makeReview(gitDelta{
		before: []string{"a", "b"}, after: []string{"x", "y", "z", "b"}, hunks: []gitHunk{{removed: 1, added: 3}},
	})}
	if added, removed, _ := a.lineChangeLabels(); added != "+3 " || removed != "-1" {
		t.Fatal("wrong counts in a review", added, removed)
	}
	if green, red := colored(); !green || !red {
		t.Fatal("missing colored counts", green, red)
	}
	a.review = nil
	a.revision = &revisionPreview{old: a.doc(), draft: a.doc(), hunks: []gitHunk{{added: 30}, {added: 4}}}
	if added, removed, _ := a.lineChangeLabels(); added != "+34" || removed != "" {
		t.Fatal("wrong counts in a comparison", added, removed)
	}
}

func TestStatusPopupOverWebView(t *testing.T) {
	a := scrollApp()
	a.h = 500
	a.doc().src = &source{}
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.panelShadow = box{1, 1, 160, 160}
	a.icons[iconTabClose] = box{x: 999, w: 20, h: 20}
	for i := range a.disks {
		a.disks[i] = box{w: 2 * i, h: 2 * i}
	}
	a.status.cursor = box{650, a.contentBottom(), 100, statusHeight}
	a.key(event{ctrl: true, key: "G"})
	// Reserving the right sidebar must not change any part of the popup.
	draw := func(side int) []quad {
		a.w, a.web.width = 960-side, side
		a.full()
		a.list = nil
		a.overlay()
		return a.list
	}
	want := draw(0)
	got := draw(350)
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("Go to Line drew %d quads over sidebar, want %d", len(got), len(want))
	}
}
