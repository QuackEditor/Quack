package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	must(t, s.rename("src", "view", defaults()))
	if !s.Expanded["view"] || s.Tabs[0].Name != "view/scene.ts" {
		t.Fatal("rename")
	}
	if e := s.rename("view", "other.ts", defaults()); e == nil {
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
func TestDraftAlreadyOnDisk(t *testing.T) {
	const text = "The first line of the file\nA line to repeat, longer than the context\nThe last line of the file\n"
	at := func(s string) int { return strings.Index(text, s) }
	row := strings.Repeat("-", 40)
	for _, tc := range []struct {
		name, old string
		ops       []change
		disk      string // the draft itself if empty
		want      string // the text on disk if empty
		unsure    bool   // the log alone is no proof, so the edits must stay
		partly    bool   // the file holds only a part of the draft, so the edits must stay
		inPlace   bool   // written into the open file, so the draft's own unchanged parts change too
	}{
		{name: "append", old: text, ops: []change{{len(text), len(text), "new\n"}}},
		{name: "prepend", old: text, ops: []change{{0, 0, "new\n"}}},
		{name: "short file", old: "a\n", ops: []change{{2, 2, "new\n"}}},
		{name: "empty file", ops: []change{{0, 0, "new\n"}}},
		{name: "delete everything", old: text, ops: []change{{0, len(text), ""}}},
		{name: "delete", old: text, ops: []change{{at("first "), at("line"), ""}}},
		{name: "replace", old: text, ops: []change{{at("repeat"), at("repeat") + 6, "copy"}}},
		{name: "replace long", old: text, ops: []change{{5, 85, "short"}}},
		{name: "several", old: text, ops: []change{{0, 0, "new\n"}, {at("repeat"), at("repeat") + 6, ""}, {len(text), len(text), "end\n"}}},
		{name: "BOM", old: utf8BOM + text, ops: []change{{0, 0, "new\n"}, {len(text), len(text), "end\n"}}},
		{name: "large", old: strings.Repeat("x", pageSize*initialPages+1) + text, ops: []change{{0, 0, "new\n"}, {pageSize*initialPages + 1 + len(text), pageSize*initialPages + 1 + len(text), "end\n"}}},
		{name: "binary", old: "\x00" + text, ops: []change{{40, 41, "\x01"}}},
		{name: "duplicate line", old: text, ops: []change{{at("A line"), at("A line"), "A line to repeat, longer than the context\n"}}, unsure: true},
		{name: "close together", old: text, ops: []change{{0, 3, "A"}, {at("line"), at("line") + 4, "row"}}, unsure: true},

		{name: "same line typed again", old: "a\nnew\n", ops: []change{{6, 6, "new\n"}}, disk: "a\nnew\n", want: "a\nnew\nnew\n"},
		{name: "one of two lines", old: text, ops: []change{{len(text), len(text), "new\nnew\n"}}, disk: text + "new\n", partly: true},
		{name: "one of two edits", old: text, ops: []change{{0, 0, "new\n"}, {len(text), len(text), "end\n"}}, disk: text + "end\n", partly: true},
		{name: "longer text", old: "a\n", ops: []change{{2, 2, "new"}}, disk: "a\nnew version\n", want: "a\nnewnew version\n"},
		{name: "repeated text", old: "title\n" + row + "\n9\n", ops: []change{{6, 6, "-"}}, disk: "title\n" + row + "\n10\n", want: "title\n-" + row + "\n10\n"},
		{name: "other text of the same size", old: strings.Repeat("x", 3*pageSize) + "END\n", ops: []change{{3 * pageSize, 3*pageSize + 4, ""}}, disk: "y" + strings.Repeat("x", 3*pageSize-5) + "END\n", partly: true, inPlace: true},
	} {
		for _, restart := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/restart=%v", tc.name, restart), func(t *testing.T) {
				a := previewApp(t)
				path := filepath.Join(a.root, "a.go")
				must(t, os.WriteFile(path, []byte(tc.old), 0600))
				a.open("a.go")
				d := a.doc()
				d.apply(tc.ops, false)
				if !a.store() {
					t.Fatal(a.notice)
				}
				disk, want := tc.disk, tc.want
				if disk == "" {
					disk = contents(d.root)
					want = disk
				}
				// Replace the file, with a time that is always noticed.
				next := path + ".new"
				if tc.inPlace {
					next = path
				}
				must(t, os.WriteFile(next, []byte(tc.old[:bomSize([]byte(tc.old))]+disk), 0600))
				later := time.Now().Add(time.Hour)
				must(t, os.Chtimes(next, later, later))
				if !tc.inPlace {
					must(t, os.Rename(next, path))
				}
				if restart {
					root := a.root
					a.session.close()
					s, err := openSession(root)
					must(t, err)
					a.session = s
					must(t, a.loadTab(a.current()))
				} else {
					a.checkDisk()
				}
				d = a.doc()
				if tc.partly || tc.unsure && restart {
					if !d.dirty() {
						t.Fatal("dropped edits without proof")
					}
					return
				}
				if got := contents(d.root); got != want || len(d.conflict) > 0 || d.dirty() != (want != disk) {
					t.Fatalf("got ...%q, want ...%q, conflicts %d, dirty %v", got[max(0, len(got)-60):], want[max(0, len(want)-60):], len(d.conflict), d.dirty())
				}
			})
		}
	}
}

// Another program writes into the open file, so the draft's unread parts change.
func TestDraftAfterInPlaceWrite(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30000; i++ {
		fmt.Fprintf(&b, "row %05d has its own text\n", i)
	}
	large := b.String()
	small, moved := large[:27*1000], large[27:]+large[:27] // moved up by one row
	swap := func(text, old, new string) string { return strings.Replace(text, old, new, 1) }
	type edit struct{ old, new string }
	for _, tc := range []struct {
		name, old, disk string
		before, after   edit // the write
		restart         bool // between the first edit and the write
		want            string
		conflicts       int
	}{
		{"typed after the write", large, "new\n" + large, edit{"row 10000", "EARLY"}, edit{"row 25000", "LATE"}, false,
			"new\n" + swap(large, "row 10000", "EARLY"), 1},
		{"typed on in the earlier edit", large, "new\n" + large, edit{"row 10000", "EARLY"}, edit{"EARLY", "EARLY!"}, false,
			"new\n" + swap(large, "row 10000", "EARLY!"), 0},
		{"nothing typed since the restart", large, "new\n" + large, edit{"row 10000", "EARLY"}, edit{}, true,
			"new\n" + swap(large, "row 10000", "EARLY"), 0},
		{"same bytes by chance", large, moved, edit{}, edit{"row 25000", "row 25001"}, false, moved, 1},
		{"binary", "\x00" + large, "\x00" + moved, edit{}, edit{"row 25000", "row 88888"}, false, "\x00" + moved, 1},
		{"small file", small, "new\n" + small, edit{"row 00100", "EARLY"}, edit{"row 00500", "LATE"}, false,
			"new\n" + swap(swap(small, "row 00100", "EARLY"), "row 00500", "LATE"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := previewApp(t)
			path := filepath.Join(a.root, "a.go")
			must(t, os.WriteFile(path, []byte(tc.old), 0600))
			a.open("a.go")
			draft := tc.old
			apply := func(e edit) {
				if e.old != "" {
					at := strings.Index(draft, e.old)
					a.doc().apply([]change{{at, at + len(e.old), e.new}}, false)
					draft = swap(draft, e.old, e.new)
				}
			}
			apply(tc.before)
			if !a.store() {
				t.Fatal(a.notice)
			}
			if tc.restart {
				root := a.root
				a.session.close()
				s, err := openSession(root)
				must(t, err)
				a.session = s
				must(t, a.loadTab(a.current()))
			}
			must(t, os.WriteFile(path, []byte(tc.disk), 0600))
			later := time.Now().Add(time.Hour)
			must(t, os.Chtimes(path, later, later))
			d := a.doc()
			for at := 0; at < d.root.len(); at += pageSize {
				d.root.at(at) // push the pages read before the write out of the cache
			}
			apply(tc.after)
			a.checkDisk()
			if a.doc() == d {
				t.Fatal("not reloaded", a.notice)
			}
			d = a.doc()
			if got := contents(d.root); got != tc.want || len(d.conflict) != tc.conflicts {
				at := 0
				for at < min(len(got), len(tc.want)) && got[at] == tc.want[at] {
					at++
				}
				t.Fatalf("byte %d: got %.40q, want %.40q, conflicts %d, want %d", at, got[at:], tc.want[at:], len(d.conflict), tc.conflicts)
			}
		})
	}
}

// The log taken at the end of a load must be good for the next one, also if
// the file changes all the time.
func TestDraftWhileFileIsWritten(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 200000; i++ {
		fmt.Fprintf(&b, "row %06d has its own tex\n", i)
	}
	text := b.String()
	root := t.TempDir()
	path := filepath.Join(root, "a.go")
	must(t, os.WriteFile(path, []byte(text), 0600))
	file := tab{Name: "a.go"}
	must(t, file.load(root))
	var ops []change
	for i := 0; i < 20; i++ {
		at := i * 10000 * 27
		ops = append(ops, change{at, at + 3 + i%2*100, "line"[:i%3]})
	}
	file.doc.apply(ops, false)
	file.capture()
	want := contents(file.doc.root)
	file.doc.close()
	file.doc = nil

	must(t, os.WriteFile(path, []byte("new\n"+text), 0600))
	stop, done, started := make(chan bool), make(chan bool), make(chan bool)
	go func() {
		defer close(done)
		for i := 1; ; i++ {
			now := time.Unix(int64(i), 0)
			os.Chtimes(path, now, now)
			if i == 1 {
				close(started)
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	<-started
	err := file.load(root)
	written := err == nil && file.doc.src.changed()
	close(stop)
	<-done
	must(t, err)
	if !written {
		t.Fatal("the file did not change during the load")
	}
	file.doc.close()
	file.doc = nil

	must(t, os.WriteFile(path, []byte("newer\nnew\n"+text), 0600))
	must(t, file.load(root))
	defer file.doc.close()
	if got := contents(file.doc.root); len(file.doc.conflict) > 0 || got != "newer\nnew\n"+want {
		t.Fatalf("conflicts %d, expected text %v", len(file.doc.conflict), got == "newer\nnew\n"+want)
	}
}
func TestDraftWithManyEdits(t *testing.T) {
	const rows, size = 200000, 27
	var b strings.Builder
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, "row %06d has its own tex\n", i)
	}
	text := b.String()
	for _, tc := range []struct {
		name      string
		edits     int
		disk      func(draft string) string // the file when it is loaded again
		conflicts int
	}{
		{"few", 20, func(string) string { return "new\n" + text }, 0},
		{"too many to search", 1000, func(string) string { return "new\n" + text }, 1000},
		{"too many to be sure they are saved", 1000, func(draft string) string { return draft }, 1000},
		{"unchanged file", 1000, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "a.go")
			must(t, os.WriteFile(path, []byte(text), 0600))
			file := tab{Name: "a.go"}
			must(t, file.load(root))
			var ops []change
			for i := 0; i < tc.edits; i++ {
				at := i * (rows / tc.edits) * size
				ops = append(ops, change{at, at + 3, "line"})
			}
			file.doc.apply(ops, false)
			file.capture()
			want := contents(file.doc.root)
			file.doc.close()
			file.doc = nil
			if tc.disk != nil {
				disk := tc.disk(want)
				must(t, os.WriteFile(path, []byte(disk), 0600))
				if want = "new\n" + want; tc.conflicts > 0 {
					want = disk // no edit is applied
				}
			}
			must(t, file.load(root))
			defer file.doc.close()
			if got := contents(file.doc.root); len(file.doc.conflict) != tc.conflicts || got != want {
				t.Fatalf("conflicts %d, want %d, expected text %v", len(file.doc.conflict), tc.conflicts, got == want)
			}
		})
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

func TestIgnoreLegacySession(t *testing.T) {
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
			fresh, err := openSession(root)
			must(t, err)
			defer fresh.close()
			if fresh.current() != nil || filepath.Dir(fresh.state) != filepath.Join(base, "quack", sessionID(root)) {
				t.Fatal("reused a legacy session")
			}
			must(t, os.MkdirAll(filepath.Join(base, legacy, "git-sync"), 0700))
			dir, err := syncHome(root)
			must(t, err)
			if dir != filepath.Join(base, "quack", "git-sync", sessionID(root)) {
				t.Fatal("reused a legacy Git sync directory")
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
	s.Window = windowGeometry{Maximized: true, X: -1490, Y: 7, Width: 1423 / 1.5, Height: 991 / 1.5}
	must(t, s.persist())
	s.close()
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	if !s.Window.Maximized {
		t.Fatal("lost maximized state")
	}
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
