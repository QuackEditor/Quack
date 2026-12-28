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

func divergedFixture(t *testing.T) (string, func(...string)) {
	root, run := syncFixture(t)
	for _, name := range []string{"topic", "test/main"} {
		if name == "topic" {
			run("switch", "-c", name)
		} else {
			run("switch", name)
		}
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte(name+"\n"), 0644))
		run("commit", "-am", name)
	}
	return root, run
}
func TestSyncThreePane(t *testing.T) {
	ctx := context.Background()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, _ := divergedFixture(t)
	if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
		t.Fatal("no conflict")
	}
	s := snapshotFor(t, root)
	files, e := indexEntries(ctx, root, true)
	must(t, e)
	d, e := readConflict(ctx, s, "a", files["a"])
	must(t, e)
	if s.Operation != "Merge" || string(d.Left.Data) != "test/main\n" || string(d.Right.Data) != "topic\n" {
		t.Fatal(d)
	}
	c := &mergeEditor{record: &syncRecord{Root: root, Conflict: d}}
	c.field.set(string(d.Result.Data))
	c.field.multiline = true
	c.accept(2)
	if c.field.text != "test/main\ntopic\n" || !c.save() {
		t.Fatal(c.field.text)
	}
	r, e := loadSyncRecord(root)
	must(t, e)
	must(t, stagedConflict(ctx, root, r.Conflict, true))
	left, e := indexEntries(ctx, root, true)
	must(t, e)
	if len(left) != 0 {
		t.Fatal(left)
	}
	out, e := gitRun(ctx, root, "", "show", ":a")
	must(t, e)
	if out != "test/main\ntopic" {
		t.Fatal(out)
	}
	if stagedConflict(ctx, root, r.Conflict, true) == nil {
		t.Fatal("accepted stale conflict")
	}
}
func TestSyncMergeBlocks(t *testing.T) {
	text := "a\n<<<<<<< left\nL\n||||||| base\nb\n=======\nR\n>>>>>>> right\nz\n"
	c := &mergeEditor{}
	c.field.set(strings.Repeat(text, 2))
	c.field.at = 0
	c.field.multiline = true
	c.accept(0)
	c.accept(1)
	if c.field.text != "a\nL\nz\na\nR\nz\n" {
		t.Fatal(c.field.text)
	}
}
func TestSyncRenames(t *testing.T) {
	for _, c := range []struct {
		both bool
		eol  string
		lf   bool // our copy has LF where a checkout writes CRLF
	}{{false, "\n", false}, {true, "\n", false}, {false, "\r\n", false}, {true, "\r\n", false}, {false, "\r\n", true}, {true, "\r\n", true}} {
		both := c.both
		ctx := context.Background()
		root, run := syncFixture(t)
		if c.eol == "\r\n" {
			run("config", "core.autocrlf", "true")
			must(t, os.Remove(filepath.Join(root, "a")))
			run("checkout", "--", "a")
		}
		run("switch", "-c", "rename")
		run("mv", "a", "b")
		run("commit", "-qm", "theirs")
		run("switch", "test/main")
		if c.lf {
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte("base\n"), 0644))
			run("add", "a")
		}
		run("mv", "a", "c")
		run("commit", "-qm", "mine")
		if _, e := gitRun(ctx, root, "", "merge", "rename"); e == nil {
			t.Fatal("no rename conflict")
		}
		if ours, e := diskVersion(root, "c"); e != nil || c.lf && string(ours.Data) != "base\n" {
			t.Fatalf("the merge rewrote our copy: %q %v", ours.Data, e)
		}
		s := snapshotFor(t, root)
		files, e := indexEntries(ctx, root, true)
		must(t, e)
		g := renameGroups(ctx, s, files)["a"]
		if g == nil || g.Left != "c" || g.Right != "b" {
			t.Fatal(files, g)
		}
		d, e := g.draft(ctx, s, "b", files)
		must(t, e)
		g.KeepBoth = both
		must(t, stagedConflict(ctx, root, d, true))
		v, e := indexEntries(ctx, root, false)
		must(t, e)
		if (v["c"][0].id != "") != both || v["b"][0].id == "" || len(v) > 2 {
			t.Fatal(v)
		}
		for name := range v {
			disk, e := diskVersion(root, name)
			must(t, e)
			if string(disk.Data) != "base"+c.eol {
				t.Fatalf("%s got %q", name, disk.Data)
			}
			gitText(t, root, ":"+name, "base\n")
		}
	}
}
func TestSyncDeleteAndBinary(t *testing.T) {
	for _, binary := range []bool{false, true} {
		ctx := context.Background()
		root, run := syncFixture(t)
		run("switch", "-c", "topic")
		if binary {
			must(t, os.WriteFile(filepath.Join(root, "a"), []byte{0, 3}, 0644))
		} else {
			run("rm", "a")
		}
		run("commit", "-qam", "topic")
		run("switch", "test/main")
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte{0, 5}, 0644))
		run("commit", "-qam", "mine")
		if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
			t.Fatal("missing conflict")
		}
		s := snapshotFor(t, root)
		m, e := indexEntries(ctx, root, true)
		must(t, e)
		d, e := readConflict(ctx, s, "a", m["a"])
		must(t, e)
		if d.Left.text() || d.Right.text() {
			t.Fatal("unexpected text")
		}
		d.Result = d.Right
		must(t, stagedConflict(ctx, root, d, true))
		v, e := diskVersion(root, "a")
		must(t, e)
		if !v.same(d.Right) {
			t.Fatal(v)
		}
	}
}

func TestSyncMergeKeepsLineEndings(t *testing.T) {
	for which, want := range []string{"L\r\n", "R\r\n", "L\r\nR\r\n"} {
		c := &mergeEditor{}
		c.field.set("a\r\n<<<<<<< left\r\nL\r\n=======\r\nR\r\n>>>>>>> right\r\nz\r\n")
		c.field.multiline = true
		c.accept(which)
		if c.field.text != "a\r\n"+want+"z\r\n" {
			t.Fatalf("choice %d: %q", which, c.field.text)
		}
		c.field.key(event{key: "Backspace"})
		if c.field.text != "a\r\n"+strings.TrimSuffix(want, "\r\n")+"z\r\n" {
			t.Fatalf("choice %d after Backspace: %q", which, c.field.text)
		}
	}
}

// A heading in the file can be underlined with the same seven characters.
func TestSyncMergeSeparatorInText(t *testing.T) {
	left, right := "Install\n=======\nL\n", "Install\n=======\nR\n=======\n"
	for _, base := range []string{"", "||||||| base\nInstall\n=======\n"} {
		for which, want := range []string{left, right, left + right} {
			c := mergeFixture("a\n"+left+"z", "a\n"+right+"z", "a\n<<<<<<< left\n"+left+base+"=======\n"+right+">>>>>>> right\nz")
			c.accept(which)
			if c.field.text != "a\n"+want+"z" {
				t.Fatalf("choice %d: %q", which, c.field.text)
			}
		}
	}
	// After an edit the versions don't tell anymore.
	text := "<<<<<<< left\nInstall\n=======\nL2\n=======\nR\n>>>>>>> right\n"
	c := mergeFixture("Install\n=======\nL\n", "R\n", text)
	scrollApp().runMergeAction(c, useIncoming, 0)
	if c.field.text != text || c.problem == "" {
		t.Fatalf("%q %q", c.field.text, c.problem)
	}
}

func TestMergePasteKeepsLineEndings(t *testing.T) {
	for _, end := range []string{"\n", "\r\n"} {
		c := mergeFixture("", "", "a"+end+"z"+end)
		c.field.insert("one\r\ntwo\n")
		if want := strings.Join([]string{"one", "two", "a", "z", ""}, end); c.field.text != want {
			t.Fatalf("%q, want %q", c.field.text, want)
		}
	}
}

func TestMergeCursorStaysOutsideCRLF(t *testing.T) {
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a := scrollApp()
		a.prefs.WordWrap = wrap
		c := mergeFixture("L\r\nz", "L\r\nz", "L\r\nz")
		v, _ := a.mergeView(c)
		if lo, hi := v.panes[resultPane].line(0); lo != 0 || hi != 1 {
			t.Fatal(lo, hi)
		}
		for line, end := range []int{1, 4} {
			if parts := v.fragments(resultPane, line); len(parts) != 1 || parts[0].hi != end {
				t.Fatal(parts)
			}
			a.hitMergeRow(c, v, line, 500)
			if c.field.at != end {
				t.Fatalf("clicked at %d, want %d", c.field.at, end)
			}
		}
	}
}

func TestSyncConflictMarkers(t *testing.T) {
	for text, want := range map[string]bool{
		"<<<<<<< left\nL\n=======\nR\n>>>>>>> right\n": true,
		"L\n=======\nR\n>>>>>>> right\n":               true,
		"L\n||||||| base\nb\n":                         true,
		"a\r\n<<<<<<< left\r\nL\r\n":                   true,
		"<<<<<<<<<< left\nL\n":                         true,
		"Title\n=======\n<<<<<< six\n>> quote\n":       false,
		"a <<<<<<< b\n<<<<<<<\n":                       false,
	} {
		if hasConflictMarker(text) != want {
			t.Errorf("%q: want %v", text, want)
		}
	}
	c := &mergeEditor{record: &syncRecord{Conflict: &conflictDraft{Stage: "merge"}}}
	c.field.set("L\n>>>>>>> right\n")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	(&app{session: &session{}}).finishMergeEdit(c, 5)
	if c.problem != "Resolve the remaining conflict markers first" {
		t.Fatalf("staged a leftover marker: %q", c.problem)
	}
	c.record.Conflict.Stage = "draft"
	if c.unresolved() {
		t.Fatal("blocked restoring local work that quotes a marker")
	}
}

// Resolves conflicts through the menus. An empty pick accepts the proposed name.
type conflictUI struct {
	*testing.T
	a *app
}

func (u conflictUI) wait() {
	u.Helper()
	for deadline := time.Now().Add(10 * time.Second); u.a.syncUI.busy != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			u.Fatal("sync task timed out")
		}
		u.a.pollSync(time.Now())
	}
}
func (u conflictUI) menu(picks ...string) {
	u.Helper()
	u.a.recoverMenu(snapshotFor(u.T, u.a.root))
	for _, pick := range picks {
		if u.a.picker == nil {
			u.Fatalf("no menu for %q: %s", pick, u.a.notice)
		}
		if pick != "" {
			u.a.typed(pick)
		}
		press(u.a, "Return", 0)
		u.wait()
	}
}
func (u conflictUI) edit(text string, action int) {
	u.Helper()
	c := u.a.syncUI.editor
	if c == nil {
		u.Fatal("merge editor closed", u.a.notice)
	}
	if text != "" {
		c.field.set(text)
	}
	u.a.finishMergeEdit(c, action)
	u.wait()
}

func TestSyncConflictChangedOutside(t *testing.T) {
	const save, resolve, back = 4, 5, 6
	for _, reopen := range [][]string{{"Resume a"}, {"Resolve file", "a"}} {
		for _, leave := range []int{save, back} {
			t.Run(fmt.Sprint(reopen[0], leave), func(t *testing.T) {
				ctx := context.Background()
				root, _ := divergedFixture(t)
				if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
					t.Fatal("no conflict")
				}
				u := conflictUI{t, historyApp(t, root)}
				u.menu("Resolve file", "a")
				u.edit("draft\n", leave)

				// An unchanged file keeps the draft.
				u.menu(reopen...)
				if c := u.a.syncUI.editor; c == nil || c.field.text != "draft\n" {
					t.Fatal("lost the draft", u.a.notice)
				}
				u.edit("", back)

				must(t, os.WriteFile(filepath.Join(root, "a"), []byte("outside\n"), 0644))
				u.menu(reopen...)
				if c := u.a.syncUI.editor; c == nil || c.field.text != "outside\n" {
					t.Error("reopened the old draft")
				}
				u.edit("", resolve)
				if left, e := indexEntries(ctx, root, true); e != nil || len(left) > 0 {
					t.Fatal("still unresolved", u.a.notice, e)
				}
				if out, e := gitRun(ctx, root, "", "show", ":a"); e != nil || out != "outside" {
					t.Fatal(out, e)
				}
				u.menu("Save a copy of a", "")
				if v, e := diskVersion(root, "a.resolution"); e != nil || string(v.Data) != "draft\n" {
					t.Fatalf("earlier result lost: %q %v", v.Data, e)
				}
			})
		}
	}
}

func TestSyncRenameChoiceChanged(t *testing.T) {
	ctx := context.Background()
	root, run := syncFixture(t)
	run("switch", "-c", "rename")
	run("mv", "a", "b")
	run("commit", "-qm", "theirs")
	run("switch", "test/main")
	run("mv", "a", "c")
	run("commit", "-qm", "mine")
	if _, e := gitRun(ctx, root, "", "merge", "rename"); e == nil {
		t.Fatal("no rename conflict")
	}
	u := conflictUI{t, historyApp(t, root)}
	u.menu("Resolve file", "renamed", "Use c")
	u.edit("draft\n", 6)
	u.menu("Resolve file", "renamed", "Use c")
	if c := u.a.syncUI.editor; c == nil || c.field.text != "draft\n" {
		t.Fatal("lost the draft", u.a.notice)
	}
	u.edit("", 6)
	u.menu("Resolve file", "renamed", "Keep both")
	if u.a.syncUI.editor != nil {
		u.edit("", 5)
	}
	for _, name := range []string{"b", "c"} {
		if v, e := diskVersion(root, name); e != nil || string(v.Data) != "base\n" {
			t.Errorf("%s = %q %v", name, v.Data, e)
		}
	}
	if left, e := indexEntries(ctx, root, true); e != nil || len(left) > 0 {
		t.Fatal("still unresolved", u.a.notice, e)
	}
	u.menu("Save a copy of c", "")
	if v, e := diskVersion(root, "c.resolution"); e != nil || string(v.Data) != "draft\n" {
		t.Fatalf("earlier result lost: %q %v", v.Data, e)
	}
}
