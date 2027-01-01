package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func gitText(t *testing.T, root, ref, want string) {
	t.Helper()
	got, err := gitCommand(context.Background(), root, "show", ref).Output()
	must(t, err)
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", ref, got, want)
	}
}

func stageForTest(t *testing.T, root string, e entry, sel *gitSelection) {
	t.Helper()
	ctx := context.Background()
	g := readGitStatus(ctx, root, gitStatus{})
	r := stageRequest{item: e, selection: sel, status: g}
	if !e.staged && g.paths[e.name].work != gitDeleted {
		var err error
		r.disk, err = os.Stat(filepath.Join(root, e.name))
		must(t, err)
	}
	must(t, r.run(ctx, root))
}

func TestGitStagePartialInSubfolder(t *testing.T) {
	root, run := gitFixture(t)
	ctx := context.Background()
	dir := filepath.Join(root, "src")
	must(t, os.Mkdir(dir, 0755))
	const name = "-[a] file.ts"
	path := filepath.Join(dir, name)
	write := func(text string) { must(t, os.WriteFile(path, []byte(text), 0644)) }
	const head = "height=100\nwidth=25\ncity=Berlin\nnight=true\nroof=2\nlanes=4"
	const staged = "height=120\nwidth=25\ncity=Berlin\nnight=true\nroof=2\nlanes=4"
	const working = "height=140\nnight=true\nroof=2\ndoors=12\ntowers=3\nlanes=4"
	write(head)
	run("add", ".")
	run("commit", "-qm", "initial")
	write(staged)
	must(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("external\n"), 0644))
	run("add", ".")
	write(working)
	g := readGitStatus(ctx, dir, gitStatus{})
	key := filepath.Join("src", name)
	if g.count != 2 || len(g.staged) != 2 || g.workCount != 1 || g.staged["README.md"].kind != gitAdded {
		t.Fatal(g)
	}
	a := scrollApp()
	a.session = &session{root: dir, Width: 240}
	a.git.gitStatus = g
	a.open(name)
	defer a.current().doc.close()
	defer a.changes.stop()
	a.toggleGitView()
	waitDiff(t, a)
	if !strings.HasPrefix(contents(a.changes.before), "height=120\n") {
		t.Fatal("gutter did not use index", contents(a.changes.before))
	}
	sel := newGitSelection()
	sel.added[3] = true
	stageForTest(t, dir, entry{name: name}, sel)
	gitText(t, root, ":src/"+name, strings.Replace(staged, "lanes", "doors=12\nlanes", 1))
	gitText(t, root, ":README.md", "external\n")
	stageForTest(t, dir, entry{name: key, staged: true}, selForAdded(5))
	gitText(t, root, ":src/"+name, staged)
	// A single deletion from a replacement keeps every unselected line.
	sel = newGitSelection()
	sel.removed[1] = true
	stageForTest(t, dir, entry{name: name}, sel)
	gitText(t, root, ":src/"+name, strings.Replace(staged, "width=25\n", "", 1))
	stageForTest(t, dir, entry{name: key, staged: true}, sel)
	gitText(t, root, ":src/"+name, staged)
	stageForTest(t, dir, entry{name: "README.md", staged: true}, nil)
	if err := commitStaged(ctx, dir, g, "stale", false); err == nil {
		t.Fatal("committed a changed index")
	}
	gitText(t, root, "HEAD:src/"+name, head)
	run("add", "README.md")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	must(t, commitStaged(ctx, dir, g, "Adjust height\n\nKeep working draft", false))
	gitText(t, root, "HEAD:src/"+name, staged)
	gitText(t, root, "HEAD:README.md", "external\n")
	msg, err := gitRun(ctx, root, "", "log", "-1", "--format=%B")
	must(t, err)
	if msg != "Adjust height\n\nKeep working draft" {
		t.Fatal(msg)
	}
	got, err := os.ReadFile(path)
	must(t, err)
	if string(got) != working {
		t.Fatalf("working file modified: %s", got)
	}
}

func selForAdded(i int) *gitSelection { s := newGitSelection(); s.added[i] = true; return s }

func TestGitStageFiles(t *testing.T) {
	root, run := gitFixture(t)
	ctx := context.Background()
	name := "one.txt"
	path := filepath.Join(root, name)
	must(t, os.WriteFile(path, []byte("first\r\nsecond\r\nthird"), 0644))
	run("config", "core.autocrlf", "false")
	stageForTest(t, root, entry{name: name}, selForAdded(1))
	gitText(t, root, ":one.txt", "second\r\n")
	stageForTest(t, root, entry{name: name, staged: true}, selForAdded(0))
	if len(readGitStatus(ctx, root, gitStatus{}).staged) != 0 {
		t.Fatal("empty file left staged")
	}
	stageForTest(t, root, entry{name: name}, nil)
	stageForTest(t, root, entry{name: name, staged: true}, nil)
	if len(readGitStatus(ctx, root, gitStatus{}).staged) != 0 {
		t.Fatal("unstaging before first commit")
	}
	run("add", ".")
	run("commit", "-qm", "initial")
	run("mv", name, "new.txt")
	stageForTest(t, root, entry{name: "new.txt", staged: true}, nil)
	gitText(t, root, ":one.txt", "first\r\nsecond\r\nthird")
	if len(readGitStatus(ctx, root, gitStatus{}).staged) != 0 {
		t.Fatal("rename source left staged")
	}
	sel := newGitSelection()
	sel.removed[1] = true
	stageForTest(t, root, entry{name: name}, sel)
	gitText(t, root, ":one.txt", "first\r\nthird")
	stageForTest(t, root, entry{name: name}, nil)
	stageForTest(t, root, entry{name: name, staged: true}, sel)
	gitText(t, root, ":one.txt", "second\r\n")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unstage recreated working file")
	}
}

func TestGitStageLineEndings(t *testing.T) {
	const lf, crlf = "first\nsecond\nthird\n", "first\r\nsecond\r\nthird\r\n"
	const edited = "first\r\nSECOND\r\nthird\r\n"
	for _, tc := range []struct {
		name, autocrlf, attributes string
		index, work, want          string
	}{
		{"autocrlf, CRLF in index", "true", "", crlf, edited, edited},
		{"autocrlf, LF in index", "true", "", lf, edited, "first\nSECOND\nthird\n"},
		{"autocrlf, new file", "true", "", "", edited, "SECOND\n"},
		{"no conversion", "false", "", crlf, edited, edited},
		{"text=auto, CRLF in index", "false", "* text=auto\n", crlf, edited, edited},
		{"text=auto, LF in index", "false", "* text=auto\n", lf, edited, "first\nSECOND\nthird\n"},
		{"eol=crlf, LF in index", "false", "* text eol=crlf\n", lf, edited, "first\nSECOND\nthird\n"},
		{"eol=crlf, CRLF in index", "false", "* text eol=crlf\n", crlf, edited, "first\r\nSECOND\nthird\r\n"},
		{"mixed index, CRLF line", "true", "", "first\r\nsecond\nthird\n", "first\r\nSECOND\r\nthird\n", "first\r\nSECOND\r\nthird\n"},
		{"mixed index, LF line", "true", "", "first\r\nsecond\r\nthird\n", "first\r\nSECOND\nthird\n", "first\r\nSECOND\nthird\n"},
		{"mixed file, LF in index", "true", "", lf, "first\r\nSECOND\r\nthird\n", "first\nSECOND\nthird\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, run := gitFixture(t)
			name := "one.txt"
			path := filepath.Join(root, name)
			run("config", "core.autocrlf", "false")
			sel := selForAdded(1)
			if tc.index != "" {
				must(t, os.WriteFile(path, []byte(tc.index), 0644))
				run("add", ".")
				run("commit", "-qm", "initial")
				sel.removed[1] = true
			}
			run("config", "core.autocrlf", tc.autocrlf)
			must(t, os.WriteFile(filepath.Join(root, ".gitattributes"), []byte(tc.attributes), 0644))
			must(t, os.WriteFile(path, []byte(tc.work), 0644))
			// Git compares times in seconds. Restoring the index below could
			// otherwise hide an edit of the same size.
			must(t, os.Chtimes(path, time.Time{}, time.Unix(1, 0)))
			// The staged line must match what adding the whole file stores.
			index := filepath.Join(root, ".git", "index")
			saved, err := os.ReadFile(index)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			run("add", name)
			whole, err := gitCommand(context.Background(), root, "show", ":"+name).Output()
			must(t, err)
			if line := strings.SplitAfter(string(whole), "\n")[1]; !strings.Contains(tc.want, line) {
				t.Fatalf("git add stores %q", whole)
			}
			if saved == nil {
				must(t, os.Remove(index))
			} else {
				must(t, os.WriteFile(index, saved, 0644))
			}
			stageForTest(t, root, entry{name: name}, sel)
			gitText(t, root, ":"+name, tc.want)
		})
	}
}

func TestGitSelectionLines(t *testing.T) {
	d := gitDelta{before: []string{"a\n", "b\n", "c\n"}, after: []string{"A\n", "B\n", "C\n"}, hunks: []gitHunk{{removed: 3, added: 3}}}
	s := selForAdded(1)
	s.removed[1] = true
	got, err := d.selected(s, false)
	must(t, err)
	if got != "a\nB\nc\n" {
		t.Fatal(got)
	}
	got, err = d.selected(s, true)
	must(t, err)
	if got != "A\nb\nC\n" {
		t.Fatal(got)
	}
	d = gitDelta{before: []string{"size\n"}, after: []string{"width\n", "height\n"}, hunks: []gitHunk{{removed: 1, added: 2}}}
	got, err = d.selected(selForAdded(0), false)
	must(t, err)
	if got != "size\nwidth\n" {
		t.Fatal(got)
	}
}

func waitGitAction(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.gitJob != nil {
		a.pollGitJob()
		if time.Now().After(deadline) {
			t.Fatal("git action timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestGitCommitFooter(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	must(t, os.WriteFile(filepath.Join(root, "new"), []byte("data"), 0644))
	run("add", ".")
	a := scrollApp()
	a.session = &session{root: root, Width: 240}
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	a.toggleGitView()
	a.focus = "commit"
	press(a, "Return", ctrl)
	if a.gitJob != nil {
		t.Fatal("empty commit message")
	}
	a.typed("subject")
	press(a, "Return", 0)
	a.typed("body\r\nbody")
	want := "subject\nbody\nbody"
	if a.commit.text != want {
		t.Fatal(a.commit.text)
	}
	a.toggleGitView()
	a.toggleGitView()
	if a.commit.text != want {
		t.Fatal("lost draft")
	}
	if runtime.GOOS != "windows" {
		hooks := t.TempDir()
		run("config", "core.hooksPath", hooks)
		hook := filepath.Join(hooks, "pre-commit")
		must(t, os.WriteFile(hook, []byte("#!/bin/sh\necho rejected >&2\nexit 1\n"), 0755))
		a.focus = "commit"
		press(a, "Return", ctrl)
		waitGitAction(t, a)
		if !strings.Contains(a.notice, "rejected") || a.commit.text != want {
			t.Fatal(a.notice, a.commit.text)
		}
		must(t, os.Remove(hook))
		run("config", "--unset", "core.hooksPath")
	}
	a.focus = "commit"
	press(a, "Return", ctrl)
	waitGitAction(t, a)
	if a.commit.text != "" {
		t.Fatal("commit failed", a.notice)
	}
	gitText(t, root, "HEAD:new", "data")
}

func TestGitDirtySelection(t *testing.T) {
	root, run := gitFixture(t)
	path := filepath.Join(root, "test.txt")
	must(t, os.WriteFile(path, []byte("base\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "initial")
	a := scrollApp()
	a.session = &session{root: root, state: filepath.Join(t.TempDir(), "state"), Width: 200}
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	a.open("test.txt")
	d := a.doc()
	defer d.close()
	a.toggleGitView()
	d.set(point(d.root.len()))
	d.typeText("one\ntwo\nthree\n", false)
	d.carets = []cursor{{5, 9}, {6, 8}, {9, 9}}
	menu := &treeMenu{doc: d, version: d.version}
	a.stageEditorMenu(menu)
	if menu.git == nil || len(menu.git.selection.added) != 1 || !menu.git.selection.added[1] {
		t.Fatal("overlap, empty cursor or end at next row")
	}
	start := func() {
		a.treeMenu = menu
		a.chooseTreeAction(0)
		if a.dialog != "stage" || a.saving != nil || a.gitJob != nil {
			t.Fatal("missing confirmation")
		}
	}
	start()
	press(a, "Escape", 0)
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "base\n" || a.pendingStage != nil {
		t.Fatal("cancel saved edits")
	}
	gitText(t, root, ":test.txt", "base\n")
	start()
	press(a, "Return", 0)
	if a.saving == nil || a.gitJob != nil {
		t.Fatal("staging did not wait for save")
	}
	a.finishSave(true)
	waitGitAction(t, a)
	gitText(t, root, ":test.txt", "base\none\n")
	b, err = os.ReadFile(path)
	must(t, err)
	if string(b) != "base\none\ntwo\nthree\n" {
		t.Fatal(string(b))
	}
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	d.set(point(d.root.len()))
	d.typeText("new draft\n", false)
	before, caret := d.root, d.main()
	a.prefs.GitGutter = true // Exercise the compact patch selector.
	a.openReview(entry{name: "test.txt", staged: true})
	deadline := time.Now().Add(5 * time.Second)
	for a.review.loading != nil {
		a.pollReview()
		if time.Now().After(deadline) {
			t.Fatal("preview timeout")
		}
		time.Sleep(time.Millisecond)
	}
	if a.doc() != nil || len(a.review.lines) != 2 || a.review.lines[1].text != "one" {
		t.Fatal(a.review.lines)
	}
	a.focus = "review"
	a.typed("should not edit")
	a.review.toggle(1)
	sel := a.review.selection()
	if sel == nil || !sel.added[1] {
		t.Fatal(sel)
	}
	a.startStage(&stageRequest{status: a.git.gitStatus, item: a.review.item, selection: sel})
	waitGitAction(t, a)
	gitText(t, root, ":test.txt", "base\n")
	a.closeReview()
	if a.doc() != d || d.root != before || d.main() != caret || !d.dirty() {
		t.Fatal("preview changed the editor")
	}
}

func TestGitCancelStaleStage(t *testing.T) {
	for _, cause := range []string{"save failed", "draft changed", "index changed"} {
		t.Run(cause, func(t *testing.T) {
			root, run := gitFixture(t)
			path := filepath.Join(root, "a")
			must(t, os.WriteFile(path, []byte("base\n"), 0644))
			run("add", ".")
			run("commit", "-qm", "initial")
			a := scrollApp()
			a.session = &session{root: root, state: filepath.Join(t.TempDir(), "state"), Width: 200}
			a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
			a.open("a")
			d := a.doc()
			defer d.close()
			d.typeText("draft\n", false)
			a.startStage(&stageRequest{status: a.git.gitStatus, item: entry{name: "a"}})
			if cause == "save failed" {
				must(t, os.WriteFile(path, []byte("changed externally\n"), 0644))
			}
			if cause == "index changed" {
				must(t, os.WriteFile(filepath.Join(root, "other"), []byte("terminal"), 0644))
				run("add", "other")
			}
			a.confirmStage(true)
			if cause == "draft changed" {
				d.typeText("more\n", false)
			}
			a.finishSave(true)
			waitGitAction(t, a)
			gitText(t, root, ":a", "base\n")
			if cause == "index changed" {
				gitText(t, root, ":other", "terminal")
			}
		})
	}
}

func TestGitChangeScopeAndExternalRefresh(t *testing.T) {
	root, run := gitFixture(t)
	dir := filepath.Join(root, "sub")
	must(t, os.Mkdir(dir, 0755))
	must(t, os.WriteFile(filepath.Join(dir, "old"), []byte("old"), 0644))
	run("add", ".")
	run("commit", "-qm", "initial")
	run("mv", "sub/old", "external")
	ctx := context.Background()
	g := readGitStatus(ctx, dir, gitStatus{})
	if g.count != 1 || g.workCount != 0 || g.staged["external"].from != filepath.Join("sub", "old") {
		t.Fatal(g)
	}
	stageForTest(t, dir, entry{name: "external", staged: true}, nil)
	gitText(t, root, ":sub/old", "old")
	run("add", "external")
	now := readGitStatus(ctx, dir, g)
	must(t, os.WriteFile(filepath.Join(root, "external"), []byte("updated\n"), 0644))
	run("add", "external")
	next := readGitStatus(ctx, dir, now)
	if now.staged["external"].after == next.staged["external"].after || next.count != 2 {
		t.Fatal("missed terminal update")
	}
}

func waitReview(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.review != nil && a.review.loading != nil {
		a.pollReview()
		if time.Now().After(deadline) {
			t.Fatal("review timeout")
		}
		time.Sleep(time.Millisecond)
	}
	if a.review == nil {
		t.Fatal("missing review")
	}
}

func TestGitStagedSplit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, run := gitFixture(t)
	write := func(s string) { must(t, os.WriteFile(filepath.Join(root, "size.go"), []byte(s), 0644)) }
	write("height=100\nkeep\n")
	run("add", ".")
	run("commit", "-qm", "initial")
	write("height=120\nextra\nkeep\n")
	run("add", ".")
	a := historyApp(t, root)
	a.w = 1500
	a.toggleGitView()
	e := entry{name: "size.go", staged: true}
	a.openReview(e)
	waitReview(t, a)
	p := a.revision
	if p == nil || !p.split || !p.old.readOnly || !p.draft.readOnly || a.current() != nil || contents(p.old.root) != "height=100\nkeep\n" || contents(p.draft.root) != "height=120\nextra\nkeep\n" {
		t.Fatal("expected independent snapshots", a.review.info)
	}
	if p.leftRows.view(1) != 2 || p.hunks[0].offset != 0 {
		t.Fatal("alignment", p.hunks)
	}
	a.open("size.go")
	d := a.doc()
	a.focus = "code"
	a.typed("draft")
	start, caret := d.root, d.main()
	a.openReview(e)
	waitReview(t, a)
	p = a.revision
	a.focus = "code"
	for _, mode := range keyboardModes {
		a.prefs.KeyboardMode = mode
		for _, p.right = range []bool{false, true} {
			a.typed("X")
			press(a, "Backspace", 0)
			press(a, "Z", ctrl)
			if a.doc().dirty() || a.doc() == d || d.root != start || d.main() != caret {
				t.Fatal("leaked edit", mode, p.right)
			}
		}
	}
	a.setGitGutter(true)
	waitReview(t, a)
	prefs, err := loadPreferences()
	must(t, err)
	if !prefs.GitGutter || !a.compactReview() || len(a.review.lines) == 0 {
		t.Fatal("view toggle")
	}
	a.setGitGutter(false)
	waitReview(t, a)
	if a.revision == nil || !a.revision.split {
		t.Fatal("lost split preference")
	}
	a.closeGitView()
	if a.doc() != d || d.root != start || d.main() != caret || !d.dirty() {
		t.Fatal("lost draft")
	}
}

func TestGitStageBOM(t *testing.T) {
	const bom = utf8BOM
	pick := func(removed, added bool) *gitSelection {
		s := newGitSelection()
		s.removed[0], s.added[0] = removed, added
		return s
	}
	for _, c := range []struct {
		before, after  string
		removed, added bool
		staged         string
	}{
		{bom + "a\nz\n", bom + "b\nz\n", false, true, bom + "a\nb\nz\n"},
		{bom + "a\nz\n", bom + "b\nz\n", true, false, bom + "z\n"},
		{bom + "a\nz\n", bom + "b\nz\n", true, true, bom + "b\nz\n"},
		{bom + "a\nz\n", "a\nz\n", true, true, "a\nz\n"},
		{bom + "a\nz\n", "b\nz\n", false, true, bom + "a\nb\nz\n"},
		{"a\nz\n", bom + "b\nz\n", false, true, "a\nb\nz\n"},
		{"a\nz\n", bom + "a\nz\n", true, true, bom + "a\nz\n"},
		{bom + "a\nz\n", "z\n", true, false, "z\n"},
		{bom + "a\n", "", true, false, ""},
	} {
		d := gitDelta{}
		var err error
		d.before, err = gitLines([]byte(c.before))
		must(t, err)
		d.after, err = gitLines([]byte(c.after))
		must(t, err)
		d.hunks = []gitHunk{{removed: 1, added: len(d.after) - len(d.before) + 1}}
		got, err := d.selected(pick(c.removed, c.added), false)
		must(t, err)
		if got != c.staged {
			t.Errorf("stage %q to %q: got %q, want %q", c.before, c.after, got, c.staged)
		}
		// Restoring only the removed row puts it back on top.
		if c.removed && c.added {
			got, err := d.selected(pick(true, false), true)
			must(t, err)
			if want := c.before[:strings.Index(c.before, "z")] + strings.TrimPrefix(c.after, bom); got != want {
				t.Errorf("restore: got %q, want %q", got, want)
			}
		}
		// Unstaging the same rows starts from the other side.
		if got == c.after {
			got, err = d.selected(pick(c.removed, c.added), true)
			must(t, err)
			if got != c.before {
				t.Errorf("unstage: got %q, want %q", got, c.before)
			}
		}
	}
}

func TestGitCommitClickAway(t *testing.T) {
	a := scrollApp()
	a.h = 700
	a.files = a.ui
	a.git.branch = "main"
	a.toggleGitView()
	a.commit.set("draft")
	l := a.commitLayout()
	click := func(x, y int) {
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	}
	for _, outside := range []box{{x: l.frame.x, y: l.frame.y - 2}, l.button, {x: 5, y: a.searchRow().y - 2}} {
		click(l.field.x+1, l.field.y+1)
		if a.focus != "commit" {
			t.Fatal(a.focus)
		}
		click(outside.x, outside.y)
		if a.focus == "commit" || a.commit.text != "draft" {
			t.Fatal(outside, a.focus, a.commit.text)
		}
	}
}
