package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const foldExample = "func main() {\n\tif ok {\n\t\twork()\n\t}\n}\nnext()"

func foldApp() *app {
	a := scrollApp()
	a.focus = "code"
	a.prefs.EnableLSP = false
	a.prefs.LineNumbers = true
	d := a.doc()
	d.root = tiny(foldExample)
	d.saved = d.root
	return a
}

func TestFoldProjection(t *testing.T) {
	f := makeFoldSet([]foldRange{{StartLine: 2, EndLine: 3}, {StartLine: 1, EndLine: 4}, {StartLine: 6, EndLine: 8}, {StartLine: 0, EndLine: 99}, {StartLine: 2, EndLine: 5}}, 10)
	if len(f.Ranges) != 3 {
		t.Fatal(f)
	}
	for row, line := range []int{0, 1, 5, 6, 9, 10} {
		if f.view(line) != row || f.source(row) != line {
			t.Fatal(row, line, f)
		}
	}
	if f.visible(3) != 1 || f.visible(7) != 6 {
		t.Fatal(f)
	}
}

func TestFoldGutterNavigation(t *testing.T) {
	a := foldApp()
	d := a.doc()
	x, y := a.codeX()-foldInset, a.editorList().origin()+4
	clickAt(a, x, y)
	if a.editorList().count != 2 || a.sourceLine(1) != 5 || a.at(a.codeX(), y+a.lh) != d.root.start(5) {
		t.Fatal("click", d.folds, a.editorList().count)
	}
	press(a, "Down", 0)
	if d.main().Head != d.root.start(5) {
		t.Fatal("down", d.main())
	}
	press(a, "Up", 0)
	if d.main().Head != 0 {
		t.Fatal("up", d.main())
	}
	clickAt(a, x, y)
	if d.folds != nil {
		t.Fatal("single fold should leave children open")
	}
	press(a, "[", ctrl|shift)
	if d.folds == nil {
		t.Fatal("shortcut")
	}
	press(a, "]", ctrl|shift)
	if d.folds != nil {
		t.Fatal("unfold shortcut")
	}
	a.foldCommand(foldAll, 0)
	if len(d.folds.Ranges) != 2 {
		t.Fatal("nested", d.folds)
	}
	a.foldCommand(unfoldBlock, 0)
	if a.editorList().count != 4 {
		t.Fatal("child", d.folds)
	}
	d.set(point(d.root.start(2)))
	a.reveal()
	if d.folds != nil || d.main().Head != d.root.start(2) {
		t.Fatal("hidden jump")
	}
}

func TestFoldGutterHover(t *testing.T) {
	a := foldApp()
	code, y := a.codeX(), a.editorList().origin()+4
	a.mx, a.my = code+20, y
	move := func(x, y int, want bool) {
		t.Helper()
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.paint != want {
			t.Fatalf("at (%d,%d) repaint=%v, want %v", x, y, a.paint, want)
		}
	}
	move(a.markerX(), y, false)
	move(code-25, y, true)
	move(code-26, y, false)
	move(code-foldInset, y, true)
	move(code-foldInset, y+1, false)
	move(code-foldInset, y+a.lh, true)
	move(code-25, y, true)
	move(a.markerX(), y, true)
	move(code+20, y, false)
}

func TestFoldGutterMenu(t *testing.T) {
	a := foldApp()
	a.h = 600
	d := a.doc()
	d.set(point(0))
	open := func(row int, toggle string) {
		t.Helper()
		e := event{kind: evDown, button: 3, x: a.codeX() - foldInset, y: a.editorList().origin() + row*a.lh + 4}
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
		want := []string{toggle, "Fold All", "Unfold All", "Fold 1", "Fold 2", "Fold 3", "Fold 4", "Fold 5", "Fold 6", "Fold by Level"}
		if a.treeMenu == nil || len(a.treeMenu.actions) != len(want) || d.main().Head != 0 {
			t.Fatal("expected fold menu without moving the caret")
		}
		for i, label := range want {
			if got := a.treeMenu.actions[i].label; got != label {
				t.Fatalf("row %d: got %q, want %q", i, got, label)
			}
		}
	}
	open(1, "Fold")
	r := a.treeMenuLayout().rows[0]
	clickAt(a, r.x+10, r.y+r.h/2)
	if a.treeMenu != nil || a.sourceLine(2) != 4 {
		t.Fatal("expected the clicked block to close", d.folds)
	}
	open(1, "Unfold")
	press(a, "]", ctrl|shift)
	if a.treeMenu != nil || d.folds != nil {
		t.Fatal("menu shortcut should expand the clicked block")
	}
	open(1, "Fold")
	a.chooseTreeAction(1) // Fold All
	if d.folds == nil || len(d.folds.Ranges) != 2 {
		t.Fatal("fold all", d.folds)
	}
	open(0, "Unfold")
	a.chooseTreeAction(4) // Fold 2
	if a.sourceLine(1) != 1 || a.sourceLine(2) != 4 {
		t.Fatal("expected only the nested fold", d.folds)
	}
	open(0, "Fold")
	a.chooseTreeAction(2) // Unfold All
	if d.folds != nil {
		t.Fatal("unfold all", d.folds)
	}
}

func TestFoldWrapAndMinimap(t *testing.T) {
	a := wrapApp("a.go", foldExample, 8)
	d := a.doc()
	a.foldCommand(foldBlock, 0)
	s := a.editorList()
	last := s.count - 1
	if a.viewRow(5) != last || a.sourceLine(last) != 5 || a.at(a.codeX(), s.origin()+a.lh*last+1) != d.root.start(5) {
		t.Fatal(last, a.viewRow(5))
	}
	k := a.mapKey(d)
	w := k.wrap.mapLayout()
	if k.count != 2 || !w.mapRows(context.Background(), k.count) || w.index.view(k.count) != s.count || w.source(1, 0).line != 5 {
		t.Fatal("overview", k.count, s.count)
	}
	a.foldCommand(unfoldAll, 0)
	if a.viewRow(5) <= last {
		t.Fatal("wrap layout stayed folded")
	}
}

func TestFoldViewRestoreAndEdit(t *testing.T) {
	a := foldApp()
	d := a.doc()
	a.foldCommand(foldBlock, 1)
	v := d.view()
	data, err := json.Marshal(v)
	must(t, err)
	var saved editorView
	must(t, json.Unmarshal(data, &saved))
	if saved.Folds.restore(d, true).source(2) != 4 || saved.Folds.restore(d, false) != nil {
		t.Fatal("restore")
	}
	a.foldCommand(unfoldAll, 0)
	d.swapView(&v)
	if d.folds == nil || v.Folds != nil {
		t.Fatal("shared collapsed state")
	}
	d.set(point(0))
	d.typeText("line\n", false)
	if d.folds.source(3) != 5 {
		t.Fatal("edit above", d.folds)
	}
}

func TestFoldLocalAndLSP(t *testing.T) {
	for _, tc := range []struct {
		kind syntaxKind
		text string
		end  int
	}{
		{markdown, "# title\n\nbody\n## part\ntext\n# next", 4},
		{goCode, "// a\n// b\ncode", 1},
		{goCode, "/*\n block\n */\nnext", 2},
		{pythonCode, "def f():\n    pass\nnext()", 1},
		{goCode, "func f() {\n\t" + strings.Repeat("x", 70000) + "\n}\n", 2},
	} {
		r := scanFolds(context.Background(), tiny(tc.text), 0, 0, tc.kind, 4, false)
		if len(r) != 1 || r[0].EndLine != tc.end {
			t.Fatal(tc.kind, r)
		}
	}
	a := foldApp()
	d := a.doc()
	d.foldHints = makeFoldSet([]foldRange{{StartLine: 0, EndLine: 3}}, 6)
	d.foldVersion = d.version
	a.foldCommand(foldBlock, 0)
	if a.sourceLine(1) != 4 {
		t.Fatal("server range ignored")
	}
	a.foldCommand(unfoldAll, 0)
	d.version++
	a.foldCommand(foldBlock, 0)
	if a.sourceLine(1) != 5 {
		t.Fatal("stale server range")
	}
}

func TestFoldLevel(t *testing.T) {
	a := foldApp()
	a.foldCommand(foldLevel, 2)
	if a.editorList().count != 4 || a.sourceLine(2) != 4 {
		t.Fatal(a.doc().folds)
	}
}

func TestFoldCommandsSwitchLevelInCurrentFile(t *testing.T) {
	a := foldApp()
	d := a.doc()
	d.root = tiny("a {\n b {\n  c {\n   d {\n    e {\n     f {\n      body\n     }\n    }\n   }\n  }\n }\n}\nother {\n nested {\n  end\n }\n}")
	d.saved = d.root
	other := foldApp().doc()
	other.folds = makeFoldSet([]foldRange{{StartLine: 0, EndLine: 4}}, 6)
	a.Tabs = append(a.Tabs, &tab{Name: "other.go", doc: other})
	prior := other.folds
	run := func(name string) {
		t.Helper()
		c := shortcutCommands[commandNamed(t, name)]
		if !a.commandAvailable(c) || !a.offers(c) {
			t.Fatal("missing palette command", name)
		}
		a.runCommand(c)
		if a.picker != nil || a.doc() != d || other.folds != prior {
			t.Fatal(name, "changed focus or another file")
		}
	}
	for _, server := range []bool{false, true} {
		run("Fold All")
		if d.folds == nil || len(d.folds.Ranges) != 8 {
			t.Fatal("Fold All", d.folds)
		}
		all := d.folds
		for _, level := range []int{2, 5, 1, 6, 3, 4, 2} {
			run("Fold " + string(rune('0'+level)))
			want := 1
			if level <= 2 {
				want = 2
			}
			if d.folds == nil || len(d.folds.Ranges) != want || d.folds.Ranges[0].StartLine != level-1 || want == 2 && d.folds.Ranges[1].StartLine != 12+level {
				t.Fatal(server, level, d.folds)
			}
		}
		run("Unfold All")
		if d.folds != nil {
			t.Fatal("still folded")
		}
		// Repeat with the same ranges supplied by the language server.
		d.foldHints, d.foldVersion = all, d.version
	}
	a.Active = 1
	a.runCommand(shortcutCommands[commandNamed(t, "Fold 6")])
	if other.folds != nil {
		t.Fatal("missing level must clear earlier folds")
	}
}
