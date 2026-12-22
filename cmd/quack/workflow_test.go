package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflow(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	must(t, os.Mkdir(filepath.Join(base, "src"), 0755))
	const old = "export function drawFrame() {}\ndrawFrame(); drawFrame()"
	newText := strings.ReplaceAll(old, "drawFrame", "render")
	must(t, os.WriteFile(filepath.Join(base, "src/scene.ts"), []byte(old), 0640))
	must(t, os.WriteFile(filepath.Join(base, "other.ts"), []byte("drawFrame"), 0600))
	s, e := openSession(base)
	must(t, e)
	if second, e := openSession(base); e == nil {
		second.close()
		t.Fatal("session lock")
	}
	s.Tabs = []*tab{{Name: "src/scene.ts"}, {Name: "other.ts"}}
	s.Expanded["src"] = true
	for _, tab := range s.Tabs {
		must(t, tab.load(base))
	}
	d := s.doc()
	d.set(point(19))
	for i := 0; i < 3; i++ {
		must(t, d.nextOccurrence())
	}
	d.typeText("render", false)
	if contents(d.root) != newText {
		t.Fatal(contents(d.root))
	}
	d.history(false)
	if contents(d.root) != old || d.dirty() {
		t.Fatal("grouped undo")
	}
	d.history(true)
	s.Tabs[1].doc.typeText("// ", false)
	must(t, s.rename("src", "view"))
	if !s.Expanded["view"] || s.Tabs[0].Name != "view/scene.ts" {
		t.Fatal("rename")
	}
	if e := s.rename("view", "other.ts"); e == nil {
		t.Fatal("overwrote a file")
	}
	check := func(q string, want int) {
		out := make(chan result)
		go projectSearch(context.Background(), base, q, map[string]*tree{s.Tabs[0].Name: s.doc().root}, out)
		n := 0
		for hit := range out {
			if hit.problem != "" {
				t.Error(hit.problem)
			}
			if hit.path == "view/scene.ts" {
				n++
			}
			if strings.HasPrefix(hit.path, "src/") {
				t.Fatal("stale name")
			}
		}
		if n != want {
			t.Fatalf("%s: %d want %d", q, n, want)
		}
	}
	check("render", 3)
	check("drawFrame", 0)
	must(t, s.persist())
	s.close()
	s, e = openSession(base)
	must(t, e)
	defer s.close()
	for _, tab := range s.Tabs {
		must(t, tab.load(base))
	}
	if got := contents(s.doc().root); got != newText || len(s.doc().carets) != 3 {
		t.Fatal(got)
	}
	a := app{session: s}
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	text := func(path string) string { b, e := os.ReadFile(filepath.Join(base, path)); must(t, e); return string(b) }
	if text("view/scene.ts") != newText || text("other.ts") != "drawFrame" || !s.Tabs[1].dirty() {
		t.Fatal("save one")
	}
	if !a.saveFiles(true) || !a.finishSave(true) || text("other.ts") != "// drawFrame" || s.Tabs[1].dirty() {
		t.Fatal("save all")
	}
	check("drawFrame", 0)
}
func TestAutomaticRecovery(t *testing.T) {
	orig := strings.Repeat("heading.", 7) + "const oldName = 1" + strings.Repeat(".trailing", 7)
	target := strings.Index(orig, "oldName")
	base := tiny(orig)
	log := diff(base, base.replace(target, target+7, "newName"))
	for _, tc := range []struct {
		input   string
		recover bool
	}{{"// added\n" + orig, true}, {orig + orig, false}, {"unrelated", false}, {"", false}} {
		d := document{root: tiny(tc.input)}
		d.recover(log, false)
		if tc.recover {
			if contents(d.root) != strings.Replace(tc.input, "oldName", "newName", 1) || len(d.conflict) != 0 {
				t.Fatal("failed to relocate")
			}
		} else if contents(d.root) != tc.input || len(d.conflict) != 1 {
			t.Fatal("unsafe recovery")
		}
	}
}
func TestExternalChangeBlocksSave(t *testing.T) {
	path := fixture(t, "main.go", "package main\n")
	d, e := loadDoc(path)
	must(t, e)
	defer d.close()
	d.typeText("// draft\n", false)
	must(t, os.WriteFile(path, []byte("external\n"), 0640))
	if d.save() == nil || !d.dirty() {
		t.Fatal("stale save")
	}
	v, e := os.ReadFile(path)
	must(t, e)
	if string(v) != "external\n" {
		t.Fatal("overwritten")
	}
}
func TestDraftAndSearchOnGiantLine(t *testing.T) {
	path := fixture(t, "long.js", strings.Repeat("a", 9<<20)+"oneHit")
	root := filepath.Dir(path)
	out := make(chan result)
	go projectSearch(context.Background(), root, "oneHit", nil, out)
	v, ok := <-out
	if !ok || v.pos != 9<<20 || len(v.preview) > 180 {
		t.Fatal(v, ok)
	}
	if _, ok = <-out; ok {
		t.Fatal("duplicate result")
	}
}

func TestWriteUsesSnapshot(t *testing.T) {
	path := fixture(t, "demo", "hello")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := openSession(filepath.Dir(path))
	must(t, err)
	defer s.close()
	tab := &tab{Name: filepath.Base(path)}
	s.Tabs = append(s.Tabs, tab)
	must(t, tab.load(s.root))
	a := app{session: s}
	d := a.doc()
	d.typeText("one ", true)
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	d.typeText("two ", true)
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	b, err := os.ReadFile(path)
	must(t, err)
	if !d.dirty() || string(b) != "one hello" || contents(d.root) != "one two hello" {
		t.Fatal("save lost a newer revision")
	}
	d.close()
	tab.doc = nil
	must(t, tab.load(s.root))
	if contents(tab.doc.root) != "one two hello" {
		t.Fatal("log not rebased on saved revision")
	}
}

func TestPreviousSession(t *testing.T) {
	for _, legacy := range []string{"qe", "qc"} {
		t.Run(legacy, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("XDG_STATE_HOME", base)
			root := filepath.Dir(fixture(t, "example.go", "source"))
			s, err := openSession(root)
			must(t, err)
			s.Tabs = []*tab{{Name: "example.go"}}
			must(t, s.current().load(root))
			s.doc().typeText("draft ", false)
			must(t, s.persist())
			s.close()
			must(t, os.Rename(filepath.Join(base, "quack"), filepath.Join(base, legacy)))
			old, err := openSession(root)
			must(t, err)
			defer old.close()
			if old.current() == nil {
				t.Fatal("missing old tabs")
			}
			must(t, old.current().load(root))
			if contents(old.doc().root) != "draft source" {
				t.Fatal("missing draft")
			}
			if second, err := openSession(root); err == nil {
				second.close()
				t.Fatal("lost lock")
			}
		})
	}
}

func TestProjectWindowGeometry(t *testing.T) {
	for _, tc := range []struct {
		scale      scale
		area, want box
	}{
		{1, box{0, 0, 1920, 1080}, box{530, 230, 860, 620}},
		{1.5, box{-1920, 24, 1920, 1080}, box{-1605, 99, 1290, 930}},
		{1, box{0, 0, 800, 600}, box{32, 30, 736, 540}},
	} {
		if got := welcomeBounds(tc.scale, tc.area); got != tc.want {
			t.Errorf("welcome bounds at %.2fx on %+v: got %+v, want %+v", tc.scale, tc.area, got, tc.want)
		}
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	s, err := openSession(root)
	must(t, err)
	if got := s.Window.bounds(1, box{0, 0, 1920, 1080}); got != (box{365, 145, 1190, 790}) {
		t.Fatal("initial geometry", got)
	}
	s.Window = windowGeometry{X: -1490, Y: 7, Width: 1423 / 1.5, Height: 991 / 1.5}
	must(t, s.persist())
	s.close()
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	if got := s.Window.bounds(1.5, box{-1500, 0, 1500, 1000}); got != (box{-1490, 7, 1423, 991}) {
		t.Fatal("restored geometry", got)
	}
	if got := s.Window.bounds(1, box{0, 0, 1920, 1080}); got != (box{0, 7, 949, 661}) {
		t.Fatal("changed scale and disconnected monitor", got)
	}
	if got := s.Window.bounds(1.5, box{0, 24, 1200, 800}); got != (box{0, 24, 1200, 800}) {
		t.Fatal("smaller display", got)
	}
}

func TestProjectWindowStagedFrame(t *testing.T) {
	// The Win32 drawable still has the old size while the first frame is
	// laid out for the destination monitor. No SDL window is needed yet.
	w := window{layoutScale: 1.5}
	w.windowsFrame.framebuffer = 1
	w.windowsFrame.bounds.w, w.windowsFrame.bounds.h = 1423, 991
	width, height := w.size()
	if width != 949 || height != 661 || w.pixelW != 1423 || w.pixelH != 991 || w.pixelScale != 1.5 {
		t.Fatalf("staged frame %dx%d in %dx%d pixels at %.2fx", width, height, w.pixelW, w.pixelH, w.pixelScale)
	}
	if w.maximized() {
		t.Fatal("staged welcome inherited the maximized editor's controls")
	}
}

func TestProjectPreviewWindows(t *testing.T) {
	// Later excerpts cross the first 8 KiB preview window.
	text := "needle initial\n" + strings.Repeat("x", 7920) + "needle\tfirst\n" + strings.Repeat("y", 160) + "needle second\n" + strings.Repeat("z", 100) + "needle third 🦆\n"
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "windows.ts"), []byte(text), 0600))
	out := make(chan result, 8)
	go projectSearch(context.Background(), root, "needle", nil, out)
	hits := 0
	for r := range out {
		lo := max(0, r.pos-excerptBefore-maxEmojiBytes)
		hi := min(len(text), lo+excerptWindow)
		if r.problem != "" || r.path != "windows.ts" || r.preview != excerpt([]byte(text[lo:hi]), r.pos-lo) {
			t.Fatalf("bad preview: %+v", r)
		}
		hits++
	}
	if hits != 4 {
		t.Fatal(hits)
	}
}

func TestScanRareByteAcrossWindows(t *testing.T) {
	prefix := strings.Repeat("a", 2<<17)
	for _, s := range []string{"ab", "aaaaaB", "a🦆", "aa"} {
		doc := tiny(prefix + s)
		if got := findNext(doc, []byte(s), 0); got != strings.Index(prefix+s, s) {
			t.Fatal(s, got)
		}
	}
}

func TestDraftOfUnusualFileName(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	const name = "caf\xe9.txt" // Latin-1, not valid UTF-8
	if err := os.WriteFile(filepath.Join(root, name), []byte("old\n"), 0600); err != nil {
		t.Skip("filesystem needs UTF-8 names")
	}
	if _, err := os.Stat(filepath.Join(root, "caf\ufffd.txt")); err == nil {
		t.Skip("filesystem changes the name")
	}
	s, err := openSession(root)
	must(t, err)
	s.Tabs = []*tab{{Name: name}}
	must(t, s.loadTab(s.current()))
	s.doc().typeText("draft ", false)
	must(t, s.persist())
	s.close()
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	must(t, s.loadTab(s.current()))
	if s.current().Name != name || contents(s.doc().root) != "draft old\n" || !s.doc().dirty() {
		t.Fatalf("%q %q", s.current().Name, contents(s.doc().root))
	}
}
