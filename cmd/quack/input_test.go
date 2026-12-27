package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestFieldWordEditing(t *testing.T) {
	var f input
	const emoji = "👩🏽‍💻"
	f.set("αβ  " + emoji + " file")
	key := func(k string, m modifiers) { f.key(command{key: k, mod: m}.event()) }
	key("Home", 0)
	key("Right", ctrl|shift)
	if f.at != len("αβ  ") || f.anchor != 0 {
		t.Fatal("extend word", f)
	}
	key("Right", 0)
	key("Right", 0)
	if f.at != len("αβ  "+emoji) {
		t.Fatal("split emoji", f)
	}
	key("Backspace", 0)
	if f.text != "αβ   file" {
		t.Fatal("backspace", f)
	}
	key("Z", ctrl)
	key("End", 0)
	key("Left", ctrl)
	key("Backspace", ctrl)
	if f.text != "αβ  "+emoji+"file" || f.at != len("αβ  "+emoji) {
		t.Fatal("delete preceding space", f)
	}
	key("Backspace", ctrl)
	if f.text != "αβ  file" || f.at != len("αβ  ") {
		t.Fatal("delete previous word", f)
	}
	key("Home", 0)
	key("Delete", ctrl)
	if f.text != "  file" {
		t.Fatal("delete next word", f)
	}
	key("Delete", ctrl)
	if f.text != "file" {
		t.Fatal("delete following spaces", f)
	}
	key("Z", ctrl)
	key("A", ctrl)
	f.insert("next\r\nline")
	key("Y", ctrl)
	if f.text != "nextline" {
		t.Fatal("stale redo or multiline paste", f)
	}
}

func TestFieldEditingAcrossHosts(t *testing.T) {
	const name = "my.component.ts"
	for _, mode := range []string{"rename", "duplicate", "newFile", "newFolder", "search", "quick", "find", "replace", "goto", "offset", "commands"} {
		t.Run(mode, func(t *testing.T) {
			a := previewApp(t)
			a.h = 480
			a.win = &window{}
			a.open("a.go")
			a.typed("draft")
			if mode == "offset" {
				a = binaryApp(t, "\x00hello")
			}
			d := a.doc()
			before, selection := d.root, d.main()
			a.files.glyphs = make(map[rune]glyph)
			for _, r := range name + "view" {
				a.files.glyphs[r] = glyph{advance: 8}
			}
			var b box
			switch mode {
			case "rename", "duplicate", "newFile", "newFolder":
				a.entries = []entry{{name: name}}
				a.beginNaming(mode, a.entries[0])
				if mode == "rename" && (a.field.anchor != 0 || a.field.at != len("my.component")) {
					t.Fatal("extension selected")
				}
				if mode == "duplicate" && a.field.at != len("my.component copy") {
					t.Fatal("duplicate stem")
				}
				b = namingTextBox(a.namingBox())
			case "search", "quick":
				if mode == "quick" {
					press(a, "P", ctrl)
				} else {
					press(a, "F", ctrl|shift)
				}
				b = a.searchBox()
			case "commands":
				press(a, "P", ctrl|shift)
				b = a.commandLayout().field
			default:
				id := queryField
				switch mode {
				case "replace":
					press(a, "H", ctrl)
					a.typed("keep")
					press(a, "Tab", 0)
					id = replaceField
				case "find":
					press(a, "F", ctrl)
				default:
					press(a, "G", ctrl)
				}
				l := a.dialogLayout()
				b = l.textBox(id)
			}
			f := a.form()
			if f == nil {
				t.Fatal("no focused input")
			}
			if mode != "rename" {
				press(a, "A", ctrl)
				a.typed(name)
			}
			click := func(n, pos int) {
				e := event{kind: evDown, button: 1, clicks: n, x: b.x + 1 + 8*pos, y: b.y + b.h/2}
				a.mouse(e)
				e.kind = evUp
				a.mouse(e)
			}
			click(2, 5)
			if f.anchor != 3 || f.at != 12 {
				t.Fatal("double click", f)
			}
			for _, c := range "view" {
				press(a, strings.ToUpper(string(c)), 0)
				a.typed(string(c))
			}
			if f.text != "my.view.ts" {
				t.Fatal("typing", f.text)
			}
			press(a, "Z", ctrl)
			if f.text != name || f.anchor != 3 || f.at != 12 {
				t.Fatal("restore selection", f)
			}
			press(a, "Z", ctrl|shift)
			if f.text != "my.view.ts" {
				t.Fatal("redo", f)
			}
			press(a, "Z", ctrl)
			press(a, "Y", ctrl)
			click(3, 5)
			if f.anchor != 0 || f.at != len("my.view.ts") {
				t.Fatal("triple click", f)
			}
			a.mouse(event{kind: evDown, button: 1, clicks: 2, x: b.x + 1 + 8*4, y: b.y + 4})
			a.mouse(event{kind: evMouse, x: b.x + 1 + 8*8, y: b.y + 4})
			if f.anchor != 3 || f.at != 10 {
				t.Fatal("extend word drag", f)
			}
			a.mouse(event{kind: evMouse, x: b.x + 1 + 8, y: b.y + 4})
			a.mouse(event{kind: evUp, button: 1, x: b.x + 1 + 8, y: b.y + 4})
			if f.anchor != 7 || f.at != 0 || a.drag != "" {
				t.Fatal("reverse word drag", f)
			}
			a.mouse(event{kind: evDown, button: 1, clicks: 1, x: b.x + 1 + 8, y: b.y + 4})
			a.mouse(event{kind: evMouse, x: b.x + 1 + 8*5, y: b.y + b.h + 35})
			a.mouse(event{kind: evUp, button: 1, x: b.x + 1 + 8*5, y: b.y + b.h + 35})
			if a.form() != f || f.anchor != 1 || f.at != 5 || a.drag != "" {
				t.Fatal("drag lost capture", f)
			}
			if mode == "replace" {
				press(a, "Tab", 0)
				press(a, "Z", ctrl)
				if a.field.text != "" || f.text != "my.view.ts" {
					t.Fatal("shared undo stack")
				}
			}
			press(a, "Escape", 0)
			if d.root != before || d.main() != selection {
				t.Fatal("document changed")
			}
		})
	}
}

func TestFieldCaretScroll(t *testing.T) {
	a := scrollApp()
	a.focus = "search"
	a.palette, a.scale = &themes[0], 1
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	a.search.set(strings.Repeat("x", 60))
	a.search.anchor = a.search.at
	r := a.searchBox()
	draw := func() { a.inputBox(&a.search, r, "", true) }
	draw()
	if a.search.scroll != 0 || !a.scrolling() {
		t.Fatal("field should animate to the caret")
	}
	now := a.fieldMotion.input
	a.animateScroll(now)
	mid := a.search.scroll
	draw()
	a.animateScroll(now.Add(time.Second))
	if mid <= 0 || mid >= a.search.scroll || a.search.scroll != position(60*8+6-r.w) || a.scrolling() {
		t.Fatal("field missed destination", mid, a.search.scroll)
	}
	a.key(event{key: "Home"})
	draw()
	a.animateScroll(a.fieldMotion.input.Add(time.Second))
	if a.search.scroll != 0 {
		t.Fatal("field did not return to beginning")
	}
}

func TestFieldCaretAndSelection(t *testing.T) {
	for _, dpi := range []scale{1, 1.25, 1.5, 1.7, 2} {
		a := scrollApp()
		a.focus, a.focused = "search", true
		a.palette, a.scale = &themes[0], dpi
		a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
		a.search.set("xxx")
		rpx := dpi.px(a.fieldLine() / 6)
		a.disks[a.fieldLine()/6] = box{w: 2 * rpx, h: 2 * rpx}
		r := a.searchBox()
		a.inputBox(&a.search, r, "", true)
		if !a.hasCaret || len(a.list) < 2 {
			t.Fatal("field did not submit a caret")
		}
		selection := a.list[0]
		if selection.u != -1 || int(selection.h) != dpi.px(r.h/2+a.fieldLine()/2)-dpi.px(r.h/2-a.fieldLine()/2) {
			t.Fatal("line height", selection)
		}
		width := 0.0
		for _, q := range a.list[1:] {
			if q.u != -3 {
				continue
			}
			if q.h != selection.h || q.y != selection.y || q.x < selection.x+selection.w {
				t.Fatal("caret coverage", q)
			}
			width += float64(q.w) * float64(255-(q.color>>24)) / 255
		}
		if math.Abs(width-1.5*float64(dpi)) > 0.002 {
			t.Fatal("wrong caret width", dpi, width)
		}
		now := time.Unix(100, 0)
		a.paintFrame(now)
		if a.blink.next.IsZero() {
			t.Fatal("field missing blink deadline")
		}
		a.paintFrame(now.Add(blinkIdle))
		if !a.blink.next.IsZero() {
			t.Fatal("field still animating after idle")
		}
		a.hasCaret = false
		a.inputBox(&a.search, r, "", false)
		a.focused = false
		a.inputBox(&a.search, r, "", true)
		a.focused = true
		a.treeMenu = &treeMenu{}
		a.inputBox(&a.search, r, "", true)
		if a.hasCaret {
			t.Fatal("inactive field drew a caret")
		}
	}
}

func TestNamingOutline(t *testing.T) {
	a := scrollApp()
	a.h, a.prefs.InterfaceSize = 400, 13.5
	prepareStatusPainter(a)
	a.files, a.icons[iconRight] = a.small, a.icons[iconDown]
	a.naming = &treeNaming{dir: true, depth: 1}
	a.dialog, a.focused = "rename", true
	a.field.set("quack")
	for _, dpi := range []scale{0.75, 1, 1.25, 1.5, 1.65, 1.75, 2} {
		a.scale = dpi
		a.disks[3] = box{w: 2 * dpi.px(3), h: 2 * dpi.px(3)}
		pen, radius := max(1, dpi.px(1)), dpi.px(4)
		a.sizedDisks = map[int]box{}
		for _, r := range []int{radius, radius - pen} {
			a.sizedDisks[2*r] = box{w: 2 * r, h: 2 * r}
		}
		for row := range 8 {
			a.naming.row = row
			a.list = a.list[:0]
			a.drawNaming()
			inside := a.drawRect(a.namingBox()).inset(pen)
			selection, caret := false, false
			for _, q := range a.list {
				if q.color != a.selection && q.u != -3 {
					continue
				}
				selection = selection || q.color == a.selection
				caret = caret || q.u == -3
				if int(q.y) < inside.y || int(q.y+q.h) > inside.y+inside.h {
					t.Fatalf("scale %v row %d: %+v overlaps the outline around %+v", dpi, row, q, inside)
				}
			}
			if !selection || !caret {
				t.Fatal("missing selection or caret")
			}
		}
	}
}

func TestTabFocusesSearch(t *testing.T) {
	for _, mode := range keyboardModes {
		t.Run(mode, func(t *testing.T) {
			empty := func() *app {
				a := scrollApp()
				a.prefs.KeyboardMode = mode
				a.Tabs, a.entries, a.treeSelect, a.focus = nil, nil, -1, "code"
				return a
			}
			a := empty()
			a.search.set("query")
			press(a, "Tab", 0)
			if a.focus != "search" || a.search.at == a.search.anchor {
				t.Fatal("search isn't focused and selected", a.focus)
			}
			a.typed("x")
			if a.search.text != "x" {
				t.Fatal("typing went elsewhere", a.search.text)
			}
			press(a, "Tab", 0)
			if a.focus != "search" || a.search.text != "x" {
				t.Fatal("tab changed the search", a.focus, a.search.text)
			}

			for _, mod := range []modifiers{alt, shift} {
				a = empty()
				if press(a, "Tab", mod); a.focus != "code" {
					t.Fatal("focused by a modified tab", mod)
				}
			}

			a = empty()
			a.focus = "tree"
			if press(a, "Tab", 0); a.focus != "search" {
				t.Fatal("empty tree kept focus")
			}
			a = empty()
			a.focus, a.entries, a.treeSelect = "tree", []entry{{name: "a"}}, 0
			if press(a, "Tab", 0); a.focus != "tree" {
				t.Fatal("took focus from a selected file", a.focus)
			}

			a = empty()
			a.history = &gitHistory{query: &input{}, selected: -1, cancel: func() {}}
			if press(a, "Tab", 0); a.focus != "historyQuery" {
				t.Fatal("focused a hidden search", a.focus)
			}

			a = scrollApp()
			a.prefs.KeyboardMode, a.focus = mode, "code"
			if press(a, "Tab", 0); a.focus != "code" {
				t.Fatal("took tab from the editor", a.focus)
			}
		})
	}
}
