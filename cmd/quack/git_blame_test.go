package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitBlame(t *testing.T, a *app) {
	t.Helper()
	now := time.Now()
	deadline := now.Add(8 * time.Second)
	for {
		a.tickBlame(now)
		if a.blame.pending == nil && a.blame.due.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("blame timeout")
		}
		time.Sleep(time.Millisecond)
		now = now.Add(time.Second)
	}
	if a.blame.err != nil {
		t.Fatal(a.blame.err)
	}
}

func TestGitBlameDraft(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, run := gitFixture(t)
	name := "one [β].txt"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("original\nsecond\nthird\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "first")
	run("mv", name, "renamed.txt")
	run("commit", "-qm", "rename")
	a := historyApp(t, root)
	a.open("renamed.txt")
	d := a.doc()
	d.set(point(0))
	a.typed("new line\n")
	d.set(point(d.root.start(1)))
	a.h = 550
	a.focus = "code"
	defer a.blame.stop()
	waitBlame(t, a)
	if a.blame.pending != nil || a.blame.data != nil || len(a.blame.rows) > 0 {
		t.Fatal("blame ran with both toggles off")
	}
	a.runCommand(command{id: toggleLineBlame})
	waitBlame(t, a)
	entry := a.blame.rows[1]
	if entry.id == "" || entry.author != "Quack" || entry.email != "test@example.com" || entry.path != name || entry.original != 1 || entry.subject != "first" || len(a.blame.rows) != 1 {
		t.Fatal("shifted blame", entry, a.blame.rows)
	}
	gutter := a.gutter()
	a.runCommand(command{id: toggleFileBlame})
	waitBlame(t, a)
	if len(a.blame.rows) != 4 || a.blame.rows[0].id != "" || a.blame.rows[3].original != 3 || a.gutter() <= gutter {
		t.Fatal("file blame", a.blame.rows)
	}
	a.runCommand(command{id: toggleLineBlame})
	if !a.prefs.FileBlame || a.prefs.LineBlame {
		t.Fatal("coupled controls")
	}
	waitBlame(t, a)
	before, caret := d.root, d.main()
	a.openAttribution(entry)
	waitHistory(t, a)
	if v := a.inspection(); v == nil || v.id != entry.id || a.revision == nil || a.revision.rightPath != name || !a.revision.right {
		t.Fatal("missing original commit", v)
	}
	press(a, "Escape", 0)
	if a.doc() != d || d.root != before || d.main() != caret || a.history != nil || !d.dirty() {
		t.Fatal("lost draft")
	}
	a.runCommand(command{id: toggleFileBlame})
	waitBlame(t, a)
	if a.blame.key.root != nil || a.blame.pending != nil || a.gutter() != gutter {
		t.Fatal("lingering blame")
	}
}

func TestGitBlameScrollLongestLine(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.code = a.small
	a.prefs.LineNumbers, a.prefs.GitAvatars = false, avatarOff
	a.prefs.ScrollSpeed, a.prefs.OverscrollBounce = 0, false
	a.git.branch = "main"
	d := a.doc()
	d.src = &source{}
	d.root = tiny("short\n" + strings.Repeat("\tx", 40))
	d.set(point(d.root.len()))
	plain := a.editorColumns().limit()
	a.prefs.LineBlame = true
	a.blame.key = a.blameKey()
	entry := attribution{id: "1234567", author: "Quack", subject: "Longest line", when: time.Now().Unix()}
	a.blame.rows = map[int]attribution{0: entry, 1: entry}

	a.scroll(event{x: a.codeX(), y: bar + a.lh, shift: true, dy: -100})
	a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
	if len(a.blame.hits) != 1 {
		t.Fatalf("no inline blame after scrolling to the right edge at %d px", a.editorColumns().offset())
	}
	hit := a.blame.hits[0]
	if hit.w != a.width(&a.small, "Quack · now · Longest line") || hit.x+hit.w > a.codeRight() || a.blameAt(hit.x, hit.y) != entry {
		t.Fatal("clipped or unclickable blame", hit)
	}
	d.set(point(0))
	if a.editorColumns().limit() != plain {
		t.Fatal("short line blame extended the widest line")
	}
	d.set(point(d.root.len()))
	a.blame.rows[1] = attribution{}
	if a.editorColumns().limit() <= plain {
		t.Fatal("uncommitted label is unreachable")
	}
	entry.subject = strings.Repeat("long ", 100)
	a.blame.rows[1] = entry
	if a.editorColumns().limit() > (d.root.widestLine(d.indent.size())-1)*a.cw {
		t.Fatal("long subject scrolled the line ending out of view")
	}
	a.prefs.LineBlame = false
	if a.editorColumns().limit() != plain {
		t.Fatal("disabled blame left extra scroll space")
	}
}

func TestGitBlameUntracked(t *testing.T) {
	root, _ := gitFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "new"), []byte("unsaved"), 0644))
	a := historyApp(t, root)
	a.open("new")
	a.prefs.FileBlame = true
	a.prefs.LineNumbers = false
	waitBlame(t, a)
	if len(a.blame.rows) != 1 || a.blame.rows[0].id != "" || a.gutter() <= 16 {
		t.Fatal(a.blame.rows)
	}
	a.prefs.FileBlame = false
	a.tickBlame(time.Now())
	if a.gutter() != 16 {
		t.Fatal("gutter left enabled")
	}
}

func TestGitBlameSwitchDuringLookup(t *testing.T) {
	root, run := gitFixture(t)
	for _, name := range []string{"old", "new"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0644))
	}
	run("add", ".")
	run("commit", "-qm", "root")
	a := historyApp(t, root)
	defer a.blame.stop()
	a.prefs.LineBlame = true
	a.open("old")
	now := time.Now()
	a.tickBlame(now)
	a.tickBlame(now.Add(time.Second))
	if a.blame.pending == nil {
		t.Fatal("lookup never started")
	}
	a.open("new")
	waitBlame(t, a)
	row := a.blame.rows[0]
	if row.path != "new" || row.id == "" {
		t.Fatal("stale attribution", row)
	}
	a.openAttribution(row)
	if a.history.loading || a.history.source != nil {
		t.Fatal("blame link started a graph walk")
	}
	a.open("old")
	if a.history != nil || a.revision != nil || a.activeName() != "old" {
		t.Fatal("blame inspection survived a tab switch")
	}
}

func TestGitBlameHover(t *testing.T) {
	a := scrollApp()
	a.focused, a.h, a.git.branch = true, 500, "main"
	a.doc().src = &source{}
	a.prefs.LineBlame, a.prefs.FileBlame, a.prefs.GitAvatars = true, true, avatarOff
	prepareStatusPainter(a)
	entry := attribution{id: "1234567", author: "Quack", subject: "Hover", when: time.Now().Unix()}
	a.blame.key = a.blameKey()
	a.blame.rows = map[int]attribution{0: entry}
	const y = 150
	draw := func() {
		a.list, a.blame.hits = a.list[:0], a.blame.hits[:0]
		a.drawBlame(a.doc(), 0, y, a.Width, 500, a.codeRight(), true)
	}
	draw()
	if len(a.blame.hits) != 2 {
		t.Fatal(a.blame.hits)
	}
	for i, hit := range a.blame.hits {
		a.mouse(event{kind: evMouse, x: hit.x + 2, y: y + 1})
		draw()
		background := false
		bright := 0
		for _, q := range a.list {
			if q.color == a.hover {
				background = true
				if int(q.x) != a.Width || int(q.y) != y || int(q.w) != a.blameWidth(a.doc()) || int(q.h) != a.lh {
					t.Fatal("hover must cover exactly the blame gutter row", q)
				}
			}
			if q.color == a.fg {
				bright++
				if !hit.has(int(q.x), y) {
					t.Fatal("other annotation highlighted")
				}
			}
		}
		if background != (i == 0) {
			t.Fatal("only the gutter should have a hover background", hit)
		}
		if bright != len(entry.author) {
			t.Fatalf("bright glyphs: %d", bright)
		}
		a.buttonHint, a.buttonHintAt = entry.author, time.Time{}
		hint := func() quad {
			a.list = a.list[:0]
			a.drawButtonHint()
			for _, q := range a.list {
				if q.color == a.fg {
					return q
				}
			}
			t.Fatal("missing author hint")
			return quad{}
		}
		first := hint()
		a.paint = false
		a.mouse(event{kind: evMouse, x: a.mx + 12, y: y + a.lh - 1})
		if !a.paint {
			t.Fatal("moving within the same annotation did not repaint")
		}
		last := hint()
		if last.x != first.x+12 || last.y != first.y+uint16(a.lh-2) || int(last.y)+11 > y {
			t.Fatal("hint did not follow above line", first, last)
		}
		a.paint = false
		a.mouse(event{kind: evMouse, x: hit.x + hit.w, y: a.my})
		if !a.paint {
			t.Fatal("leaving annotation did not repaint")
		}
		draw()
		a.drawButtonHint()
		if a.buttonHint != "" {
			t.Fatal("hint remained after leaving")
		}
		for _, q := range a.list {
			if q.color == a.fg || q.color == a.hover {
				t.Fatal("blame stayed highlighted after leaving")
			}
		}
	}
}
