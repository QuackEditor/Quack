package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWrapProfilesAndSourceCommands(t *testing.T) {
	line := strings.Repeat("word ", 40)
	for _, profile := range []string{regularMode, vimMode, emacsMode} {
		t.Run(profile, func(t *testing.T) {
			a := keyApp(t, profile, line+"\n"+line+"\nend")
			press(a, "Z", alt)
			d := a.doc()
			if d.wrap == nil {
				t.Fatal("not wrapped")
			}
			first := d.wrap.segment(0, 0)
			switch profile {
			case vimMode:
				typeKeys(a, "j")
			case emacsMode:
				press(a, "N", ctrl)
			default:
				press(a, "Down", 0)
			}
			if d.main().Head != first.to {
				t.Fatalf("expected byte %d, got %v", first.to, d.main())
			}
			switch profile {
			case vimMode:
				typeKeys(a, "dj")
				checkText(t, a, "end")
			case emacsMode:
				press(a, "E", ctrl)
				if d.main().Head != len(line) {
					t.Fatal("Ctrl+E must reach source end")
				}
				press(a, "A", ctrl)
				if d.main().Head != 0 {
					t.Fatal("Ctrl+A must reach source start")
				}
			default:
				a.runCommand(command{id: addBelow})
				if len(d.carets) != 2 || d.carets[1].Head != first.to+len(line)+1 {
					t.Fatal(d.carets)
				}
			}
		})
	}
}

func TestWrapSaveUndoAndMultipleCursors(t *testing.T) {
	input := strings.Repeat("hello\tworld 🌍 ", 20) + "\r\n"
	var baseline string
	for _, wrapped := range []bool{false, true} {
		a := keyApp(t, regularMode, input+input)
		d := a.doc()
		if wrapped {
			press(a, "Z", alt)
		}
		d.carets = []cursor{{5, 10}, {len(input) + 5, len(input) + 10}}
		before := slices.Clone(d.carets)
		a.typed("alpha")
		a.w -= 120
		a.editorList()
		must(t, d.paste("more long lines\nagain", true))
		a.editDone()
		if !a.saveFiles(false) || !a.finishSave(true) {
			t.Fatal(a.notice)
		}
		data, err := os.ReadFile(d.path)
		must(t, err)
		if !wrapped {
			baseline = string(data)
		} else if string(data) != baseline {
			t.Fatal("wrap changed saved bytes")
		}
		press(a, "Z", ctrl)
		press(a, "Z", ctrl)
		checkText(t, a, input+input)
		if !slices.Equal(d.carets, before) {
			t.Fatal(d.carets)
		}
		if !wrapped && (d.wrap != nil || a.wrapWork != nil) {
			t.Fatal("plain mode retained layout")
		}
	}
}

func TestWrapOverrideRenameAndRestart(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	s, err := openSession(root)
	must(t, err)
	a := scrollApp()
	a.session = s
	a.setWrap(filepath.Join("src", "a.go"), false)
	a.prefs.WordWrap = wrapOn
	a.setWrap("b.txt", false)
	must(t, s.renamed("src", "lib"))
	s.close()
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	a.session = s
	if v, ok := s.Wraps["b.txt"]; !ok || v {
		t.Fatal("lost explicit off", s.Wraps)
	}
	if !s.Wraps[filepath.Join("lib", "a.go")] || len(s.Wraps) != 2 {
		t.Fatal(s.Wraps)
	}
	a.setWrap("b.txt", true)
	if !a.wrapEnabled("b.txt") {
		t.Fatal("global default")
	}
}

func TestWrapCacheAndReadingAnchor(t *testing.T) {
	a := keyApp(t, regularMode, strings.Repeat("abcd ", 180)+"\nend")
	a.keepPreview()
	press(a, "Z", alt)
	d := a.doc()
	first := d.wrap
	a.stopScroll()
	*a.editorList().pos = 5.25
	a.editorList()
	offset := first.segment(5, 0).from
	a.openMode("b.go", false)
	if a.editor() != &plainEditor || a.doc().wrap != nil || d.wrap != first {
		t.Fatal("inactive layout")
	}
	a.switchTab(0)
	if a.editor() != &wrappedEditor || d.wrap != first {
		t.Fatal("reuse")
	}
	a.w -= 100
	s := a.editorList()
	top := d.wrap.segment(int(*s.pos), 0)
	if top.from > offset || top.to <= offset || *s.pos-position(int(*s.pos)) != .25 {
		t.Fatal(top, *s.pos, offset)
	}
	a.switchTab(1)
	d.root = tiny("changed")
	a.switchTab(0)
	if a.editorList().count != 1 || d.wrap == first {
		t.Fatal("stale tree after inactive edit")
	}
}

func TestWrapHitBoundaries(t *testing.T) {
	a := wrapApp("paragraph.txt", "one two three four five\nshort\nword word word", 8)
	w := a.doc().wrap
	s := a.editorList()
	y := s.origin() + 1
	if col := a.sourceColumnAt(a.codeX()+15*a.cw, y); col != 8 {
		t.Fatal("rectangle crossed a soft edge", col)
	}
	p := a.at(a.codeX()+8*a.cw, y)
	if row, _ := a.wrapPosition(w, p); row != 0 {
		t.Fatal(row)
	}
	if at := a.at(a.codeX(), y+a.lh); at != p {
		t.Fatal(at, p)
	}
	if row, _ := a.wrapPosition(w, p); row != 1 {
		t.Fatal(row)
	}
	a.doc().set(point(p))
	a.navigate(event{key: "PageDown"})
	if row, _ := a.wrapPosition(w, a.doc().main().Head); row != min(s.count-1, 1+s.pageStep()) {
		t.Fatal(row, s.pageStep())
	}
}

func TestWrapMergeRecovery(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := scrollApp()
	a.prefs.WordWrap = wrapOn
	root := t.TempDir()
	body := strings.Repeat("words ", 100)
	f := syncFile{Mode: "100644", Data: []byte(body)}
	c := &mergeEditor{record: &syncRecord{Root: root, Conflict: &conflictDraft{Name: "notes.md", Left: f, Right: f, Result: f}}}
	c.field.set(body)
	c.field.at, c.field.anchor = 115, 43
	a.mergeView(c)
	c.at = 3
	if !c.save() {
		t.Fatal(c.problem)
	}
	r, err := loadSyncRecord(root)
	must(t, err)
	a.resumeConflict(syncSnapshot{}, r)
	restored := a.syncUI.editor
	if restored == nil {
		t.Fatal("not open")
	}
	a.mergeView(restored)
	if restored.at != 3 || restored.field.at != 115 || restored.field.anchor != 43 || restored.field.text != body {
		t.Fatal("merge draft lost its scroll position or selection", restored.at)
	}
}

// Another program can rewrite an open file in place. The breaks measured
// before that no longer fit the bytes read back from the disk.
func TestWrapGiantLineRewrittenInPlace(t *testing.T) {
	word := func(n int) string { return strings.Repeat("x", n) + " " }
	before := strings.Repeat(word(30), 5000)
	for _, tc := range []struct{ name, after string }{
		{"truncated", ""},
		{"fewer rows", strings.Repeat("x", len(before))},
		{"more rows", strings.Repeat(word(26), 6000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := keyApp(t, regularMode, before)
			d := wrapFile(a)
			press(a, "End", ctrl)
			for a.wrapWork != nil {
				a.advanceWrap()
			}
			must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(tc.after), 0600))
			w, at := d.wrap, 0
			l := w.breaks(0, 0)
			for row := 0; row < l.rows; row++ {
				*a.editorList().pos = position(row)
				a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
			}
			for row := 0; row < l.rows; row++ {
				s := w.segment(row, 0)
				if s.from != at || s.to < s.from || s.from < s.to && l.locate(d.root, 0, s.from, false) != row {
					t.Fatalf("row %d is %d to %d, expected it to start at %d", row, s.from, s.to, at)
				}
				at = s.to
			}
			if d.wrap != w || at != len(before) {
				t.Fatal("rows end at", at)
			}
		})
	}
}

func TestWrapDrawLineShortenedOnDisk(t *testing.T) {
	// Line 32 crosses from the first page of the file into the second.
	text := strings.Repeat(strings.Repeat("x", 999)+"\n", 600)
	a := keyApp(t, regularMode, text)
	must(t, a.doc().installIndex(<-a.doc().src.indexResults()))
	d := wrapFile(a)
	show := func(line, sub int) {
		d.row = position(line)
		a.editorList()
		*a.editorList().pos += position(sub)
		a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
	}
	show(32, 0)
	must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(text[:32100]+text[32300:]), 0600))
	show(570, 0) // displaces the second page from the cache
	for sub := 0; sub < 20; sub++ {
		show(32, sub)
	}
	if s := d.wrap.segment(d.wrap.index.view(32)+19, 0); s.end-s.left != 799 || s.to-s.left <= 799 {
		t.Fatalf("the breaks still fit the line: %+v", s)
	}
}

func wrapFile(a *app) *document {
	a.prefs.Minimap, a.prefs.LineNumbers = false, false
	a.scale, a.palette = 1, themeFor("Monokai")
	a.code.glyphs = map[rune]glyph{'x': {}}
	a.w = a.codeX() + 50*a.cw + scrollW + 2
	press(a, "Z", alt)
	a.stopScroll()
	return a.doc()
}
