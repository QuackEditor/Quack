package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func binaryApp(t *testing.T, data string) *app {
	t.Helper()
	a := previewApp(t)
	a.w, a.h = 1120, 550
	a.win = &window{}
	must(t, os.WriteFile(filepath.Join(a.root, "sample"), []byte(data), 0600))
	a.open("sample")
	if !a.doc().binary() {
		t.Fatal("expected a binary preview", a.notice)
	}
	return a
}

func TestBinaryDetection(t *testing.T) {
	for _, data := range []string{"", "\ttext\n\r\n", "こんにちは 🦆", "\x1b[34mblue", strings.Repeat("x", 8191) + "🦆"} {
		d, err := loadDoc(fixture(t, "text.bin", data))
		must(t, err)
		d.close()
		if d.binary() {
			t.Errorf("text of length %d opened as binary", len(data))
		}
	}
	for _, data := range []string{"\x00", "data\x00end", "\xff\xfe", "\x01\x02\x03", "aa\x7f", "\x89PNG\r\n\x1a\n"} {
		d, err := loadDoc(fixture(t, "file.txt", data))
		must(t, err)
		if !d.binary() || contents(d.root) != data {
			t.Errorf("binary input %q was not preserved", data)
		}
		d.close()
	}
}

func TestHexPlaceholderDots(t *testing.T) {
	for _, p := range themes {
		for _, focus := range []bool{false, true} {
			for i := 0; i <= 255; i++ {
				ch, color := p.hexASCII(byte(i), focus)
				if i >= 32 && i <= 126 {
					if ch != rune(i) || color>>24 != 0 {
						t.Fatalf("%s: expected bright printable %02X", p.name, i)
					}
				} else if ch != '.' || color>>24 == 0 {
					t.Fatalf("%s: expected dim dot for %02X", p.name, i)
				}
			}
		}
	}
}

func TestBinaryHeaderOpen(t *testing.T) {
	requireXDG(t)
	const original = "\x00image"
	a := binaryApp(t, original)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	log := filepath.Join(dir, "args")
	t.Setenv("OPEN_LOG", log)
	must(t, os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(`#!/bin/sh
command -p printf '%s\n' "$@" >> "$OPEN_LOG"
`), 0700))
	const name = "-my duck #1 & $photo.png"
	must(t, a.session.rename("sample", name, a.prefs))
	a.typed("ff")
	d := a.doc()
	before := d.main()
	b := a.hexOpenBox()
	x, y := b.x+b.w/2, b.y+b.h/2
	click := func(x, button, clicks int) {
		a.mouse(event{kind: evDown, x: x, y: y, button: button, clicks: clicks})
		a.mouse(event{kind: evUp, x: x, y: y, button: button})
	}
	click(b.x-1, 1, 1)
	click(x, 3, 1)
	if a.openResult != nil {
		t.Fatal("opened outside the link or on right click")
	}
	click(x, 1, 1)
	first := a.openResult
	click(x, 1, 2)
	if first == nil || a.openResult != first {
		t.Fatal("expected one launch for a double click")
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for a.openResult != nil {
			if time.Now().After(deadline) {
				t.Fatal("xdg-open did not finish")
			}
			time.Sleep(time.Millisecond)
			a.tick()
		}
	}
	wait()
	if a.notice != "" {
		t.Fatal(a.notice)
	}
	got, err := os.ReadFile(log)
	must(t, err)
	if string(got) != filepath.Join(a.root, name)+"\n" {
		t.Fatalf("unexpected xdg-open arguments %q", got)
	}
	saved, err := os.ReadFile(d.path)
	must(t, err)
	if string(saved) != original || !d.dirty() || contents(d.root) != "\xffimage" || d.main() != before || a.drag != "" {
		t.Fatal("opening externally changed the file, draft or selection")
	}
	must(t, os.Remove(filepath.Join(dir, "xdg-open")))
	click(x, 1, 1)
	wait()
	if !strings.Contains(a.notice, "xdg-open") {
		t.Fatal("missing launcher error", a.notice)
	}
}

func TestBinaryOpenHover(t *testing.T) {
	a := binaryApp(t, "\x00abc")
	for _, w := range []int{570, 1120} {
		a.w = w
		b := a.hexOpenBox()
		x, y := b.x+b.w/2, b.y+b.h/2
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: y})
		if !a.paint || a.win.cursor != cursorHand || b.x+b.w != a.w-scrollW {
			t.Fatal("missing Open hover", b)
		}
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: a.editorList().top()})
		if !a.paint || a.win.cursor != cursorText {
			t.Fatal("stale Open hover over bytes")
		}
		grid := a.hexGrid()
		a.mouse(event{kind: evMouse, x: grid.offset, y: a.editorList().top()})
		if a.win.cursor != cursorArrow {
			t.Fatal("expected arrow over byte offsets")
		}
		a.mouse(event{kind: evMouse, x: grid.hex, y: a.editorList().top()})
		if a.win.cursor != cursorText {
			t.Fatal("expected text cursor over first byte")
		}
	}
	a.open("a.go")
	if a.editorRegion(a.w-scrollW-20, bar+12) == editorHexOpen {
		t.Fatal("Open link active in a text file")
	}
}

func TestBinaryOverwrite(t *testing.T) {
	const input = "\x00Hello.\n\xff"
	a := binaryApp(t, input)
	d := a.doc()
	grid, s := a.hexGrid(), a.editorList()
	click := func(x int) {
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, x: x, y: s.origin() + 2, button: 1, clicks: 1})
		}
	}
	click(grid.hexX(0) + a.cw)
	a.typed("f")
	a.typed("z")
	if d.dirty() || !a.current().Preview || a.hexHigh != 'F' {
		t.Fatal("incomplete or invalid pair changed data")
	}
	a.key(event{key: "Escape"})
	if a.hexHigh != 0 {
		t.Fatal("did not cancel high digit")
	}
	a.typed("8")
	a.typed("a")
	if contents(d.root) != "\x8aHello.\n\xff" || d.main() != point(1) || a.current().Preview {
		t.Fatal("byte overwrite", d.main())
	}
	a.key(event{ctrl: true, key: "Z"})
	if d.dirty() || contents(d.root) != input {
		t.Fatal("pair should undo as a single byte")
	}
	a.key(event{ctrl: true, key: "Y"})
	click(grid.ascii + a.cw)
	a.typed("World")
	const want = "\x8aWorld.\n\xff"
	if contents(d.root) != want || d.main() != point(6) {
		t.Fatal("ASCII overwrite", contents(d.root), d.main())
	}
	a.typed("abcde")
	a.typed("ñ")
	a.typed("\n")
	for _, k := range []string{"X", "D", "/", "H", "Backspace", "Delete"} {
		a.key(event{ctrl: true, key: k})
	}
	for _, k := range []string{"Return", "Tab", "Backspace", "Delete"} {
		a.key(event{key: k})
	}
	d.typeText("edit", false)
	d.apply([]change{{0, 3, "oops"}}, false)
	a.field.set("World")
	a.find(true, true)
	a.key(event{ctrl: true, key: "A"})
	if text, err := d.hexSelection(); err != nil || text != "8A 57 6F 72 6C 64 2E 0A FF" {
		t.Fatal(text, err)
	}
	if d.asciiColumn || contents(d.root) != want || a.dialog != "" {
		t.Fatal("invalid input, overflow or text command changed bytes")
	}
	read := func() string { b, err := os.ReadFile(d.path); must(t, err); return string(b) }
	if read() != input {
		t.Fatal("wrote to disk before save")
	}
	a.open("a.go")
	a.typed("text edit")
	a.activate(0)
	if !a.saveFiles(true) || len(a.saving.items) != 2 || !a.finishSave(true) {
		t.Fatal("Save All missed a file", a.notice)
	}
	if read() != want || len(a.current().Edits) > 0 || d.dirty() {
		t.Fatal("wrong binary save", read())
	}
}

func TestHexDraftAndSearch(t *testing.T) {
	a := binaryApp(t, "\x00"+strings.Repeat("x", 14)+"AB\x00C.\xff")
	a.key(event{key: "Tab"})
	d := a.doc()
	d.set(point(15))
	a.typed("Dot")
	if d.root.len() != 21 {
		t.Fatal(d.root.len())
	}
	if m := d.hexMatches(16, 20, "Dot"); !m[0] || !m[1] || m[2] || m[3] {
		t.Fatal("missed a match starting above the viewport", m)
	}
	if m := d.hexMatches(0, 16, "Dot"); !m[15] || m[14] {
		t.Fatal("missed a match ending below the viewport", m)
	}
	if m := d.hexMatches(0, 21, "."); m[0] || !m[19] || m[20] {
		t.Fatal("placeholder incorrectly highlighted", m)
	}
	a.key(event{ctrl: true, key: "F"})
	a.typed("Dot")
	if a.findBarHeight() == 0 {
		t.Fatal("find panel hides the first bytes")
	}
	a.key(event{key: "Return"})
	if d.main() != (cursor{15, 18}) {
		t.Fatal("missed unsaved match across row boundary", d.main())
	}
	a.field.set(".")
	d.set(point(0))
	a.key(event{key: "Return"})
	if d.main() != (cursor{19, 20}) {
		t.Fatal("placeholder matched literal period", d.main())
	}
	a.key(event{key: "Escape"})
	a.key(event{key: "Tab"})
	d.set(point(0))
	a.typed("41 00 fe")
	want := "A\x00\xfe" + strings.Repeat("x", 12) + "DotC.\xff"
	if contents(d.root) != want {
		t.Fatalf("%q", contents(d.root))
	}
	must(t, a.persist())
	a.session.close()
	s, err := openSession(a.root)
	must(t, err)
	a.session = s
	a.activate(0)
	d = a.doc()
	if !d.binary() || !d.dirty() || contents(d.root) != want || len(d.conflict) != 0 {
		t.Fatal("lost binary draft")
	}
	a.key(event{ctrl: true, key: "S"})
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal("save failed", a.notice)
	}
	b, err := os.ReadFile(d.path)
	must(t, err)
	if string(b) != want {
		t.Fatalf("saved %q", b)
	}
}

func TestHexOverwriteAcrossPages(t *testing.T) {
	original := strings.Repeat("x", pageSize*2)
	a := binaryApp(t, "\x00"+original[1:])
	d := a.doc()
	d.set(point(pageSize - 2))
	a.typed("F0 9F A6 86")
	d.set(point(pageSize))
	a.typed("00")
	if got := string(d.root.read(pageSize-2, pageSize+2)); got != "\xf0\x9f\x00\x86" {
		t.Fatalf("edited bytes as a text cluster: %x", got)
	}
	a.key(event{ctrl: true, key: "End"})
	a.typed("ff")
	a.typed("01")
	if d.root.len() != len(original) || d.root.at(len(original)-1) != 0xff {
		t.Fatal("overwrite passed EOF")
	}
}

func TestHexRecoveryKeepsOffsets(t *testing.T) {
	a := binaryApp(t, "\x00Hello")
	a.key(event{key: "Tab"})
	a.typed("!")
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	a.typed("h")
	must(t, a.persist())
	a.session.close()
	s, err := openSession(a.root)
	must(t, err)
	a.session = s
	a.activate(0)
	d := a.doc()
	if !d.binary() || !d.asciiColumn || contents(d.root) != "!hello" {
		t.Fatal("lost binary mode after overwriting the final nonprintable byte")
	}
	// Moving a matching text fragment elsewhere must not relocate raw edits.
	must(t, os.WriteFile(d.path, []byte("prefix!Hello"), 0600))
	a.checkDisk()
	d = a.doc()
	if len(d.conflict) != 1 || contents(d.root) != "prefix!Hello" || d.save() == nil {
		t.Fatal("applied binary draft at a different offset")
	}
}

func TestHexSelectionAndFind(t *testing.T) {
	a := binaryApp(t, "\x00"+strings.Repeat("a", 14)+"ABC\t\xff")
	d := a.doc()
	s := a.editorList()
	g := a.hexGrid()
	if g.cols != 16 || s.count != 2 || a.mapWidth() != 0 {
		t.Fatal(g, s)
	}
	for i := 0; i < 16; i++ {
		for _, x := range []int{g.hexX(i), g.hexX(i) + a.cw, g.ascii + i*a.cw} {
			if a.at(x, s.origin()+1) != i {
				t.Fatalf("incorrect byte at column %d", i)
			}
		}
	}
	if a.at(g.hexX(15), s.origin()+a.lh) != 19 {
		t.Fatal("partial last row")
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: g.ascii + 15*a.cw, y: s.origin() + 1})
	a.mouse(event{kind: evMouse, x: g.hexX(1), y: s.origin() + a.lh + 1})
	a.mouse(event{kind: evUp, button: 1})
	if d.main() != (cursor{15, 18}) {
		t.Fatal(d.main())
	}
	a.key(event{key: "F", ctrl: true})
	if a.field.text != "ABC" || a.dialogLayout().parts[toggleReplace].w != 0 {
		t.Fatal(a.field.text)
	}
	a.key(event{key: "H", ctrl: true})
	if a.dialog != "find" {
		t.Fatal("replace allowed")
	}
	d.set(point(0))
	a.key(event{key: "Return"})
	if d.main() != (cursor{15, 18}) {
		t.Fatal("missed crossing match", d.main())
	}
	a.key(event{key: "Escape"})
	a.key(event{key: "G", ctrl: true})
	a.field.set("14")
	a.key(event{key: "Return"})
	if a.dialog != "goto" {
		t.Fatal("accepted out-of-range hex offset")
	}
	a.field.set("0x10")
	a.key(event{key: "Return"})
	a.key(event{key: "Left", shift: true})
	if d.hexOffset() != 15 || d.hexAnchor() != 16 {
		t.Fatal(d.main())
	}
	if text, err := d.hexSelection(); err != nil || text != "AB" {
		t.Fatal(text, err)
	}
}

func TestBinaryHugeSparseFile(t *testing.T) {
	a := previewApp(t)
	a.w, a.h = 1140, 480
	const size = 5<<30 + 3
	path := filepath.Join(a.root, "large.bin")
	f, err := os.Create(path)
	must(t, err)
	_, err = f.WriteAt([]byte("END"), size-3)
	must(t, err)
	must(t, f.Close())
	a.open("large.bin")
	d := a.doc()
	a.git.gitStatus = parseGitStatus("# branch.head main\x00? large.bin\x00", "")
	if !d.binary() || d.src.ready != nil || d.src.sums != nil || d.src.widths != nil || a.diffKey() != (diffKey{}) {
		t.Fatal("binary file triggered text indexing or git diff")
	}
	g, s := a.hexGrid(), a.editorList()
	if g.digits != 9 || g.cols != 16 || s.count != size/16+1 {
		t.Fatal(g, s)
	}
	a.key(event{key: "End", ctrl: true})
	if d.hexOffset() != size-1 || string(d.root.read(size-3, size)) != "END" {
		t.Fatal("failed to jump to last byte")
	}
	s.moveTo(s.limit())
	if s.index(s.top()) != s.count-1 {
		t.Fatal("last row not reachable")
	}
	a.key(event{key: "A", ctrl: true})
	if _, err := d.hexSelection(); err == nil {
		t.Fatal("unbounded clipboard copy")
	}
	a.key(event{key: "Escape"})
	d.row = 123.25
	a.w = 600
	a.editorList()
	if d.hexCols != 4 || d.row != 493 {
		t.Fatal("reflow lost byte position", d.hexCols, d.row)
	}
	must(t, a.persist())
	a.session.close()
	a.session, err = openSession(a.root)
	must(t, err)
	a.activate(0)
	a.editorList()
	if a.doc().row != 493 || a.doc().hexOffset() != size-1 || a.current().dirty() {
		t.Fatal("lost binary session state")
	}
}

func TestBinaryReplacementPreservesTextDraft(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	d := a.doc()
	must(t, os.WriteFile(d.path, []byte("\x00new data"), 0600))
	a.checkDisk()
	if a.doc() != d || !a.current().dirty() || a.current().problem == "" || d.save() == nil {
		t.Fatal("discarded text draft or allowed save over binary")
	}
	must(t, a.persist())
	if len(a.current().Edits) == 0 {
		t.Fatal("lost edit log")
	}
}
