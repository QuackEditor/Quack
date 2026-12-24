package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBOMHeader(t *testing.T) {
	const mark = "\ufeff"
	const body = "id,name\r\n1,Zoë\ufeff\r\n"
	path := fixture(t, "people.csv", mark+body)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	if contents(d.root) != body || d.eol != "\r\n" || d.root.offset(0, 1, 4) != 1 || findNext(d.root, []byte("name"), 0) != 3 {
		t.Fatalf("unexpected CSV text or offsets %q", contents(d.root))
	}
	d.set(cursor{0, 2})
	if d.selection() != "id" {
		t.Fatal("BOM leaked into CSV header")
	}
	d.typeText("key", false)
	d.set(point(0))
	d.typeText("row_", false)
	must(t, d.save())
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != mark+"row_key"+body[2:] {
		t.Fatalf("save %q", b)
	}
	var s statusBar
	s.fileInfo(d)
	if s.encoding != "UTF-8 BOM" || !strings.HasPrefix(s.info, fileSize(len(b))) {
		t.Fatal(s)
	}
	d.set(cursor{0, d.root.len()})
	d.erase(false, false)
	must(t, d.save())
	b, err = os.ReadFile(path)
	must(t, err)
	if string(b) != mark {
		t.Fatalf("empty body %q", b)
	}
	d.history(false)
	must(t, d.save())
	for _, opt := range []matchOptions{{}, {WholeWord: true}} {
		out := make(chan result)
		go searchProject(context.Background(), filepath.Dir(path), "name", nil, out, nil, opt)
		hit, ok := <-out
		if !ok {
			t.Fatal("missing header match")
		}
		if hit.pos != 8 || !strings.Contains(hit.preview, "row_key,name") || strings.Contains(hit.preview, mark+"row") {
			t.Fatal(hit)
		}
		for range out {
			t.Error("extra result")
		}
	}
}

func TestBOMDraftAndPages(t *testing.T) {
	const mark = "\ufeff"
	body := strings.Repeat("x", pageSize*initialPages+1) + "\nend"
	path := fixture(t, "large", mark+body)
	f := tab{Name: "large"}
	dir := filepath.Dir(path)
	must(t, f.load(dir))
	d := f.doc
	waitForIndex(t, d)
	if contents(d.root) != body || d.root.start(1) != len(body)-3 {
		t.Fatal("page offsets")
	}
	d.typeText("prefix", false)
	f.capture()
	d.close()
	f.doc = nil
	must(t, f.load(dir))
	defer f.doc.close()
	if contents(f.doc.root) != "prefix"+body || f.doc.main() != point(6) {
		t.Fatal("lost draft")
	}
	old := tiny(mark + body)
	legacy := tab{Name: f.Name, Stamp: f.Stamp, Size: f.Size, Edits: diff(old, old.replace(3, 3, "prefix")), Carets: []cursor{point(9)}}
	must(t, legacy.load(dir))
	defer legacy.doc.close()
	if contents(legacy.doc.root) != "prefix"+body || legacy.doc.main() != point(6) {
		t.Fatal("lost pre-upgrade draft")
	}
}

func TestBOMBinary(t *testing.T) {
	for _, raw := range []string{"\ufeffx", "\ufeff\x00"} {
		d, err := loadDocument(fixture(t, "raw", raw), raw == "\ufeffx")
		must(t, err)
		if !d.binary() || contents(d.root) != raw {
			t.Fatal("binary prefix lost")
		}
		d.close()
	}
}

func TestSSHBOM(t *testing.T) {
	dir, raw := sshFixture(t)
	path := filepath.Join(dir, "x.csv")
	must(t, os.WriteFile(path, []byte("\ufeffid,name\n"), 0600))
	s := sshOpen(t, raw)
	d, err := s.remote.load("x.csv", false)
	must(t, err)
	defer d.close()
	d.typeText("new_", false)
	must(t, d.save())
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "\ufeffnew_id,name\n" {
		t.Fatalf("remote save %q", b)
	}
	out := make(chan result)
	go searchProject(context.Background(), raw, "name", nil, out, s.remote)
	hit := <-out
	if hit.pos != 7 {
		t.Fatal(hit)
	}
	for range out {
		t.Error("extra result")
	}
}

func TestBOMGitDraft(t *testing.T) {
	dir, run := gitFixture(t)
	const name = "people.csv"
	must(t, os.WriteFile(filepath.Join(dir, name), []byte("\ufeffid,name\n1,Zoë\n"), 0600))
	run("add", name)
	run("commit", "-qm", "fixture")
	a := scrollApp()
	a.session = &session{root: dir, Width: 200}
	a.open(name)
	d := a.doc()
	defer d.close()
	defer a.changes.stop()
	a.git.gitStatus = readGitStatus(context.Background(), dir, gitStatus{})
	d.set(point(d.root.start(1)))
	d.typeText("2,Ada\n", false)
	waitDiff(t, a)
	if h := a.changes.hunks; len(h) != 1 || h[0].line != 1 || h[0].removed != 0 {
		t.Fatal("spurious header edit", h)
	}
	old, err := readRevision(context.Background(), dir, "HEAD:"+name)
	must(t, err)
	if contents(old.root) != contents(d.saved) || !old.hasBOM() {
		t.Fatal("revision lost encoding")
	}
}

func TestChangeEncoding(t *testing.T) {
	const body = "l_english:\n key:0 \"Zoë\"\n"
	a := previewApp(t)
	path := filepath.Join(a.root, "text.yml")
	must(t, os.WriteFile(path, []byte(body), 0600))
	a.open("text.yml")
	pick := func(query string) {
		t.Helper()
		choose(t, a, "change file encoding", pickEncoding)
		a.typed(query)
		press(a, "Return", 0)
	}
	save := func(want string) {
		t.Helper()
		if !a.saveFiles(false) || !a.finishSave(true) {
			t.Fatal("not saved")
		}
		b, err := os.ReadFile(path)
		must(t, err)
		if string(b) != want || a.current().dirty() {
			t.Fatalf("saved %q, dirty %v", b, a.current().dirty())
		}
	}
	pick("UTF-8 with BOM")
	if !a.current().dirty() || contents(a.doc().root) != body {
		t.Fatal("expected an unsaved encoding change with the same text")
	}
	save(utf8BOM + body)
	a.typed("# ")
	save(utf8BOM + "# " + body)
	pick("UTF-8")
	save("# " + body)
	a.doc().history(false)
	save(body)
}

func TestEncodingDraft(t *testing.T) {
	for _, bom := range []bool{false, true} {
		body := "a: 1\n"
		disk := body
		if bom {
			disk = utf8BOM + body
		}
		path := fixture(t, "x.yml", disk)
		f := tab{Name: "x.yml"}
		must(t, f.load(filepath.Dir(path)))
		f.doc.bom = !bom
		f.capture()
		f.doc.close()
		f.doc = nil
		if !f.dirty() {
			t.Fatal("unloaded draft looks saved")
		}
		must(t, f.load(filepath.Dir(path)))
		if d := f.doc; d.bom == bom || !d.dirty() || contents(d.root) != body {
			t.Fatal("lost the encoding choice")
		}
		must(t, f.doc.save())
		f.capture()
		if f.dirty() || f.NewBOM != nil || f.BOM == bom {
			t.Fatal("encoding still unsaved")
		}
		f.doc.close()
	}
}

func TestStatusEncodingButton(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1000, 400
	prepareStatusPainter(a)
	a.drawStatus()
	b := a.status.format
	if b.w == 0 {
		t.Fatal("no encoding button")
	}
	for _, kind := range []int{evDown, evUp} {
		a.statusMouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2}, 0)
	}
	if a.picker == nil || a.picker.hint != "File encoding" {
		t.Fatal("encoding picker did not open")
	}
}
