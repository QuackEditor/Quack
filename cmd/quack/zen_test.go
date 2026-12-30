package main

import "testing"

func TestZenMode(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.focus = 1600, 900, "code"
	a.prefs.Minimap = true
	a.logs.visible = true
	a.layoutSidebars()
	d, width, bottom := a.doc(), a.Width, a.editorBottom()
	d.row = 25
	key := event{key: "F11", shift: true}
	a.key(key)
	if d.row != 25 {
		t.Fatal("jumped to offscreen caret")
	}
	if !a.zen || a.Width != 0 || a.mapWidth() != 0 || a.barHeight() != 0 || a.editorBottom() != a.h || a.codeX() != 300 || a.codeRight() != 1300 {
		t.Fatalf("zen %v, viewport %d..%d bottom %d", a.zen, a.codeX(), a.codeRight(), a.editorBottom())
	}
	a.w = 600
	if a.codeX() != 16 || a.codeRight() != 584 {
		t.Fatal("narrow viewport")
	}
	a.w = 1600
	a.key(key)
	if a.zen || a.doc() != d || a.Width != width || a.editorBottom() != bottom || !a.logs.visible || !a.prefs.Minimap {
		t.Fatal("lost editor state")
	}
}
