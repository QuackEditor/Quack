package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitRevision(t *testing.T, a *app) *revisionPreview {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.pollDiff(time.Now())
		p := a.revision
		if p == nil {
			t.Fatalf("revision closed: %s", a.notice)
		}
		if !p.busy() {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatal("revision timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFileHistoryMenuAndRenames(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	name := "-[a] file.go"
	dir := filepath.Join(root, "nested")
	must(t, os.Mkdir(dir, 0755))
	before := "package old\nfunc keep() {}\n"
	must(t, os.WriteFile(filepath.Join(root, "old.go"), []byte(before), 0644))
	run("add", ".")
	run("commit", "-qm", "first")
	run("switch", "-qc", "other")
	must(t, os.WriteFile(filepath.Join(root, "old.go"), []byte("only on other"), 0644))
	run("commit", "-qam", "elsewhere")
	run("switch", "-q", "test/main")
	run("mv", "old.go", "nested/second.go")
	run("commit", "-qm", "move")
	run("mv", "nested/second.go", "nested/"+name)
	a := historyApp(t, dir)
	a.h = 600
	head := a.git.head
	a.mouse(event{kind: evDown, button: 3, x: 48, y: a.sidebarList().origin() + 4})
	m := a.treeMenu
	if m == nil || m.action(5).label != "Timeline" || m.action(5).icon != iconTimeline || m.action(4).mode != "duplicate" || m.action(2).mode != "rename" {
		t.Fatal(m)
	}
	a.chooseTreeAction(5)
	waitHistory(t, a)
	h := a.history
	if h.file != name || h.total != 2 || h.rows[0].email != "test@example.com" || h.rows[1].file.path != "old.go" || h.rows[0].file.path != "nested/second.go" {
		t.Fatalf("%+v", h)
	}
	// Selecting the hash in file mode cannot check out a commit.
	a.chooseHistory(0, -1, false)
	a.chooseHistory(1, -1, true)
	p := waitRevision(t, a)
	if p.commit.subject != "first" || contents(a.doc().root) != before || a.gitJob != nil || a.git.head != head || a.activeName() != name {
		t.Fatal(p, a.notice)
	}
	if a.doc() == a.session.doc() || !a.doc().readOnly || len(p.hunks) != 1 || p.old.root.len() != 0 || !p.draft.readOnly {
		t.Fatal("expected first revision against an empty file")
	}
	press(a, "Return", 0)
	if a.focus != "code" || a.revision != p {
		t.Fatal("Enter should focus the existing preview")
	}
	for _, mode := range keyboardModes {
		a.prefs.KeyboardMode = mode
		a.typed("test")
		press(a, "Backspace", 0)
		press(a, "Delete", 0)
		if a.doc().dirty() || a.current().dirty() || contents(a.doc().root) != before {
			t.Fatal("edited revision", mode)
		}
	}
	a.prefs.KeyboardMode = regularMode
	press(a, "F", ctrl)
	a.typed("keep")
	press(a, "Return", 0)
	if a.doc().selection() != "keep" {
		t.Fatal(a.doc().selection(), a.dialog)
	}
	press(a, "Escape", 0)
	var copied string
	must(t, a.doc().copyOrCut(false, func(s string) bool { copied = s; return true }))
	if copied != "keep" {
		t.Fatal(copied)
	}
	press(a, "Escape", 0)
	if a.history != nil || a.revision != nil || a.doc() != a.session.doc() || a.doc().dirty() {
		t.Fatal("did not return to editor")
	}
}

func TestFileHistoryArrowPreviews(t *testing.T) {
	root, run := gitFixture(t)
	for _, text := range []string{"first", "second", "third"} {
		must(t, os.WriteFile(filepath.Join(root, "note.txt"), []byte(text+"\n"), 0644))
		run("add", "note.txt")
		run("commit", "-qm", text)
	}
	a := historyApp(t, root)
	a.h = 600
	a.mouse(event{kind: evDown, button: 3, x: 48, y: a.sidebarList().origin() + 4})
	a.chooseTreeAction(5)
	waitHistory(t, a)
	check := func(i int) *revisionPreview {
		t.Helper()
		p := waitRevision(t, a)
		if a.focus != "tree" || a.history.selected != i || p.commit.id != a.history.rows[i].id ||
			contents(p.draft.root) != p.commit.subject+"\n" || a.gitJob != nil || len(a.Tabs) != 1 {
			t.Fatalf("row %d, preview %q, focus %q", a.history.selected, p.commit.subject, a.focus)
		}
		return p
	}
	press(a, "Down", 0)
	first := check(0)
	press(a, "Up", 0)
	if check(0) != first {
		t.Fatal("reloaded at top boundary")
	}
	press(a, "Down", 0)
	press(a, "Down", 0)
	check(2)
	press(a, "Up", 0)
	check(1)

	// Clicking a commit also leaves the list ready for another arrow.
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: 55, y: a.sidebarList().origin() + a.commitStride() + 4})
	}
	check(0)
	press(a, "Down", 0)
	check(1)
	if a.historyAt(a.mx, a.my) >= 0 {
		t.Fatal("hovered commit still covers the keyboard preview")
	}
	if !a.revision.split {
		t.Fatal("expected side by side by default")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	b := a.diffViewBox(gutterView)
	a.mouse(event{kind: evDown, button: 1, x: b.x + 5, y: b.y + 5})
	press(a, "Up", 0)
	p := check(0)
	if p.split || !a.prefs.GitGutter {
		t.Fatal("lost gutter view during navigation")
	}
	press(a, "Return", 0)
	press(a, "Down", 0)
	if a.focus != "code" || a.revision != p || p.old.main().Head == 0 || p.draft.dirty() {
		t.Fatal("arrows should move the caret after Enter")
	}
	press(a, "Escape", 0)
	a.toggleHistory()
	waitHistory(t, a)
	press(a, "Down", 0)
	if a.history.selected != 1 || a.gitJob != nil || a.revision != nil || a.checkout != nil {
		t.Fatal("repository history must only move the selection")
	}
}

func TestRevisionLiveComparisonAndRestore(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	path := filepath.Join(root, "note.txt")
	old := "first\r\nkeep\nold\nanchor\nstable\nlast"
	current := "first\r\nkeep\nanchor\ninserted\nstable\nlast"
	write := func(data string) { must(t, os.WriteFile(path, []byte(data), 0644)) }
	write(old)
	run("add", ".")
	run("commit", "-qm", "old")
	write(current)
	run("commit", "-qam", "new")
	run("mv", "note.txt", "renamed.txt")
	path = filepath.Join(root, "renamed.txt")
	a := historyApp(t, root)
	a.prefs.GitGutter = true
	a.h = 660
	a.open("renamed.txt")
	d := a.doc()
	d.set(point(d.root.len()))
	a.typed("!")
	draft := contents(d.root)
	a.loadHistory("renamed.txt")
	waitHistory(t, a)
	i := historyIndex(t, a, "old")
	a.revisionMenu(event{}, i)
	a.chooseTreeAction(1)
	p := waitRevision(t, a)
	if len(p.hunks) != 3 || contents(p.old.root) != old {
		t.Fatal(p.hunks)
	}
	press(a, "F7", 0)
	if p.open != &p.hunks[0] {
		t.Fatal(p.open)
	}
	press(a, "F7", 0)
	if p.open != &p.hunks[1] {
		t.Fatal(p.open)
	}
	press(a, "F7", 0)
	if p.open != &p.hunks[2] {
		t.Fatal("stuck on insertion", p.open)
	}
	press(a, "F7", shift)
	if p.open != &p.hunks[1] {
		t.Fatal("skipped insertion", p.open)
	}
	press(a, "F7", shift)
	if p.open != &p.hunks[0] {
		t.Fatal(p.open)
	}
	a.restoreRevisionChange(p, p.open)
	if contents(d.root) != "first\r\nkeep\nold\nanchor\ninserted\nstable\nlast!" || !p.right || !p.split {
		t.Fatal(contents(d.root))
	}
	checkDisk := func(want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		must(t, err)
		if string(data) != want {
			t.Fatalf("disk %q, want %q", data, want)
		}
	}
	checkDisk(current)
	waitRevision(t, a)
	if len(p.hunks) != 2 || p.hunks[0].removed != 0 {
		t.Fatal(p.hunks)
	}
	press(a, "Z", ctrl)
	waitRevision(t, a)
	if contents(d.root) != draft || len(p.hunks) != 3 {
		t.Fatal("block undo", p.hunks)
	}
	stale := &p.hunks[1]
	a.typed("!")
	modified := contents(d.root)
	a.restoreRevisionChange(p, stale)
	if contents(d.root) != modified || a.notice != errChangeMoved.Error() {
		t.Fatal("stale restore", a.notice)
	}
	press(a, "Z", ctrl)
	waitRevision(t, a)
	if contents(d.root) != draft {
		t.Fatal(contents(d.root))
	}
	restore := func() {
		t.Helper()
		a.revisionMenu(event{}, i)
		if a.treeMenu.action(0).label != "Restore and Save" {
			t.Fatal("missing restore")
		}
		a.chooseTreeAction(0)
		waitRevision(t, a)
		if a.dialog != "restoreRevision" {
			t.Fatal(a.dialog, a.notice)
		}
	}
	restore()
	press(a, "Escape", 0)
	if contents(d.root) != draft || a.saving != nil {
		t.Fatal("cancel")
	}
	checkDisk(current)
	staged, err := gitObject(context.Background(), root, ":renamed.txt")
	must(t, err)
	restore()
	press(a, "Return", 0)
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	checkDisk(old)
	if d.dirty() || a.doc() != d {
		t.Fatal("restored file is dirty")
	}
	after, err := gitObject(context.Background(), root, ":renamed.txt")
	must(t, err)
	if after != staged {
		t.Fatal("changed index")
	}
	press(a, "Z", ctrl)
	if contents(d.root) != draft || !d.dirty() {
		t.Fatal("missing previous draft", contents(d.root))
	}
	checkDisk(old)
	restore()
	write("external")
	p = a.revision
	a.restoreRevisionChange(p, &p.hunks[0])
	if contents(d.root) != draft || a.notice != errChangeMoved.Error() {
		t.Fatal("stale block restore", a.notice)
	}
	press(a, "Return", 0)
	if a.saving != nil || contents(d.root) != draft {
		t.Fatal("stale file overwritten")
	}
	checkDisk("external")
}

func TestRevisionAlignment(t *testing.T) {
	r := &document{root: tiny("a\nb\nc\nd\ne\nf\ng\n")}
	p := &revisionPreview{draft: r, snapshot: r.root, row: 5}
	p.install(revisionResult{old: &document{root: tiny("a\nc\nd\nx\ny\ne\nf\ng\n")}, hunks: []gitHunk{{old: 1, line: 1, added: 1}, {old: 3, line: 4, removed: 2}}})
	if p.row != 6 || p.draftPosition() != 5 {
		t.Fatal("shifted anchor", p.row, p.draftPosition())
	}
	p.toggleSplit()
	if p.row != 7 {
		t.Fatal(p.row)
	}
	for _, g := range []lineGaps{p.leftRows, p.rightRows} {
		for line := 0; line < 9; line++ {
			if g.source(g.view(line)) != line {
				t.Fatal(g, line)
			}
		}
	}
	for _, h := range [][2]int{{0, 0}, {1, 2}, {2, 3}, {5, 4}, {7, 6}} {
		if p.leftRows.view(h[0]) != p.rightRows.view(h[1]) {
			t.Fatal(h)
		}
	}
	p.toggleSplit()
	if p.row != 6 {
		t.Fatal("toggle lost position")
	}
}

func TestRevisionSwitchAndExit(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	name := "file.txt"
	write := func(s string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644))
	}
	write("binary\x00blob")
	run("add", ".")
	run("commit", "-qm", "binary")
	body := strings.Repeat("middle\n", 120)
	write(body)
	run("commit", "-qam", "text")
	write(strings.Repeat("new line\n", 20) + body)
	run("commit", "-qam", "insert")
	must(t, os.WriteFile(filepath.Join(root, "first.txt"), []byte("first"), 0644))
	a := historyApp(t, root)
	a.prefs.GitGutter = true
	a.h = 600
	a.open("first.txt")
	original := a.doc()
	a.typed("draft")
	start := original.main()
	a.loadHistory(name)
	waitHistory(t, a)
	a.previewRevision(a.history.rows[0], false)
	p := waitRevision(t, a)
	p.row = 70
	p.old.set(point(p.old.root.start(78)))
	a.previewRevision(a.history.rows[1], false)
	p = waitRevision(t, a)
	if p.row != 50 || p.old.main().Head != p.old.root.start(58) {
		t.Fatal("lost location in earlier revision", p.row, p.old.main())
	}
	p.toggleSplit()
	a.previewRevision(a.history.rows[0], false)
	p = waitRevision(t, a)
	if !p.split || p.row != 70 || p.old.main().Head != p.old.root.start(78) || len(a.Tabs) != 2 {
		t.Fatal("lost location returning to latest", p.row, p.old.main())
	}
	if _, err := readRevision(context.Background(), root, a.history.rows[2].file.blob); err == nil || !strings.Contains(err.Error(), "binary") {
		t.Fatal("binary comparison", err)
	}
	press(a, "W", ctrl)
	if a.history != nil || a.doc() != original || original.main() != start || contents(original.root) != "draftfirst" {
		t.Fatal("did not return to original draft")
	}
}

func TestRevisionWaitsForIndex(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	const name = "long.txt"
	body := strings.Repeat("1234567890\n", initialPages*pageSize/10)
	must(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0644))
	run("add", ".")
	run("commit", "-qm", "long")
	a := historyApp(t, root)
	a.loadHistory(name)
	waitHistory(t, a)
	a.previewRevision(a.history.rows[0], false)
	if a.revision == nil || !a.revision.busy() {
		t.Fatal("lost preview request during indexing", a.notice)
	}
	d := a.session.doc()
	must(t, d.installIndex(<-d.src.indexResults()))
	p := waitRevision(t, a)
	if p.snapshot != d.root || len(p.hunks) != 0 || p.old.root.len() != len(body) {
		t.Fatal("did not compare complete document")
	}
}

func TestFileHistoryPagesAndMissingFiles(t *testing.T) {
	root, run := gitFixture(t)
	var input bytes.Buffer
	for i := 0; i < historyPage+2; i++ {
		fmt.Fprintf(&input, "commit refs/heads/test/main\ncommitter Quack <test@example.org> %d +0000\ndata 3\nlog\nM 100644 inline file\ndata 4\n%04d\n\n", 1700000000+i, i)
	}
	_, err := gitRun(context.Background(), root, input.String(), "fast-import", "--quiet")
	must(t, err)
	run("restore", "--source=HEAD", "--staged", "--worktree", "--", "file")
	run("rm", "-q", "file")
	run("commit", "-qm", "delete")
	must(t, os.WriteFile(filepath.Join(root, "file"), nil, 0644))
	run("add", "file")
	run("commit", "-qm", "empty")
	a := historyApp(t, root)
	a.loadHistory("absent")
	waitHistory(t, a)
	if a.history.total != 0 {
		t.Fatal("untracked file")
	}
	a.loadHistory("file")
	waitHistory(t, a)
	if a.history.total != historyPage+4 {
		t.Fatal(a.history.total)
	}
	a.chooseHistory(1, -1, false)
	if p := waitRevision(t, a); p.draft.root.len() != 0 || p.old.root.len() == 0 {
		t.Fatal("expected deleted content against empty")
	}
	a.chooseHistory(0, -1, false)
	p := waitRevision(t, a)
	if p.old.root.len() != 0 {
		t.Fatal("empty file")
	}
}
