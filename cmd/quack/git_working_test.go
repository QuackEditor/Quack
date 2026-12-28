package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitWorkingActions(t *testing.T) {
	root, run := gitFixture(t)
	name := "height.txt"
	path := filepath.Join(root, name)
	write := func(s string) { must(t, os.WriteFile(path, []byte(s), 0644)) }
	write("100\nkeep\nfooter")
	run("add", ".")
	run("commit", "-qm", "initial")
	write("120\nkeep\nfooter")
	run("add", ".")
	write("130\nkeep\nother")
	a := historyApp(t, root)
	a.w, a.h = 1500, 550 // Two full panes.
	a.open(name)
	d := a.doc()
	d.apply([]change{{0, 3, "140\nmore"}}, false)
	a.toggleGitView()
	waitDiff(t, a)
	p := a.revision
	if p == nil || !p.right || !p.working || len(p.hunks) != 2 || contents(p.old.root) != "120\nkeep\nfooter" {
		t.Fatal("missing working comparison")
	}
	click := func(row int) {
		t.Helper()
		x := a.Width + a.documentGutter(p.old) - 8
		a.revisionPress(event{button: 3, x: x, y: a.editorList().origin() + row*a.lh + 4})
	}
	click(1)
	if a.treeMenu != nil {
		t.Fatal("alignment padding offered a change")
	}
	click(0)
	if a.treeMenu == nil || a.treeMenu.action(0).label != "Stage This Change" || a.treeMenu.action(1).label != "Restore This Change" {
		t.Fatal("missing block menu")
	}
	a.chooseTreeAction(1)
	awaitScan(t, a)
	if contents(d.root) != "120\nkeep\nother" {
		t.Fatal(contents(d.root), a.notice)
	}
	press(a, "Z", ctrl)
	waitDiff(t, a)
	if contents(d.root) != "140\nmore\nkeep\nother" {
		t.Fatal("missing undo", contents(d.root))
	}
	click(0)
	a.chooseTreeAction(0)
	if a.dialog != "stage" {
		t.Fatal("missing save prompt")
	}
	press(a, "Escape", 0)
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "130\nkeep\nother" {
		t.Fatal("cancel wrote to disk")
	}
	click(0)
	a.chooseTreeAction(0)
	press(a, "Return", 0)
	a.finishSave(true)
	waitGitAction(t, a)
	gitText(t, root, ":height.txt", "140\nmore\nkeep\nfooter")
	b, err = os.ReadFile(path)
	must(t, err)
	if string(b) != "140\nmore\nkeep\nother" {
		t.Fatal(string(b))
	}
}

func TestGitPickBothPanes(t *testing.T) {
	root, run := gitFixture(t)
	run("config", "core.autocrlf", "false")
	name := "values.txt"
	write := func(s string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644))
	}
	write("100\r\nkeep\r\nend")
	run("add", ".")
	run("commit", "-qm", "base")
	write("120\r\nkeep\r\nstaged")
	run("add", ".")
	write("130\r\nkeep\r\nunstaged")
	a := historyApp(t, root)
	a.w, a.h = 1500, 550
	a.open(name)
	d := a.doc()
	d.apply([]change{{0, 3, "140"}}, false)
	d.set(point(2))
	before, caret := d.root, d.main()
	a.toggleGitView()
	waitDiff(t, a)
	a.open(name)
	waitDiff(t, a)
	if p := a.revision; p == nil || !p.working || p.draft != d {
		t.Fatal("reopening a file lost its working comparison")
	}
	e := entry{name: name, staged: true}
	a.openReview(e)
	waitReview(t, a)
	p := a.revision
	if p == nil || len(p.hunks) != 2 {
		t.Fatal("missing staged preview")
	}
	y := a.editorList().origin() + 3
	for _, x := range []int{a.Width + 90, a.revisionDivider() + 90} {
		a.revisionPress(event{button: 1, ctrl: true, x: x, y: y})
	}
	a.revisionPress(event{button: 3, x: a.Width + 90, y: y})
	if m := a.treeMenu; m == nil || m.action(0).label != "Unstage Selection" || !m.git.selection.added[0] || !m.git.selection.removed[0] {
		t.Fatal("missing combined selection")
	}
	a.chooseTreeAction(0)
	waitGitAction(t, a)
	gitText(t, root, ":values.txt", "100\r\nkeep\r\nstaged")
	if d.root != before || d.main() != caret || !d.dirty() {
		t.Fatal("unstaging changed the draft")
	}
	b, err := os.ReadFile(filepath.Join(root, name))
	must(t, err)
	if string(b) != "130\r\nkeep\r\nunstaged" {
		t.Fatal("unstaging wrote to disk")
	}
}

func TestGitWorkingOutsideCommit(t *testing.T) {
	const tail = "keep the text around the draft\nand far from the other change\nlast\n"
	for _, test := range []struct {
		name, staged, outside string
		commit                bool
	}{
		{"same lines", "", "ONE\n" + tail, true},
		{"more lines", "", "zero\none\n" + tail, true},
		{"staged", "1\n" + tail, "zero\n1\n" + tail, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, run := gitFixture(t)
			path := filepath.Join(root, "values.txt")
			write := func(s string) { must(t, os.WriteFile(path, []byte(s), 0644)) }
			write("one\n" + tail)
			run("add", ".")
			run("commit", "-qm", "initial")
			if test.staged != "" {
				write(test.staged)
				run("add", ".")
			}
			a := historyApp(t, root)
			a.w, a.h = 1500, 550
			a.open("values.txt")
			d := a.doc()
			d.apply([]change{{d.root.start(3), d.root.start(3) + 4, "draft"}}, false)
			a.toggleGitView()
			waitDiff(t, a)
			if p := a.revision; p == nil || !p.working || len(p.hunks) != 1 {
				t.Fatal("missing working comparison")
			}

			write(test.outside)
			run("add", ".")
			if test.commit {
				run("commit", "-qm", "outside")
			}
			a.checkDisk()
			waitDiff(t, a) // The file reloads before the Git status is ready.
			for a.git.requested || a.git.result != nil {
				a.pollGit(time.Now())
				time.Sleep(time.Millisecond)
			}
			waitDiff(t, a)
			d = a.session.doc()
			if want := strings.Replace(test.outside, "last", "draft", 1); contents(d.root) != want {
				t.Fatalf("draft %q, want %q", contents(d.root), want)
			}
			p := a.revision
			if p == nil || len(p.hunks) != 1 {
				t.Fatal("missing refreshed comparison")
			}
			if got := contents(p.old.root); got != test.outside {
				t.Errorf("left pane %q, want %q", got, test.outside)
			}

			old := p.old
			at := d.root.start(d.root.lines() - 2)
			d.apply([]change{{at, at, "my "}}, false)
			waitDiff(t, a)
			if p = a.revision; p == nil || p.old != old || len(p.hunks) != 1 {
				t.Fatal("typing replaced the left pane")
			}
			a.restoreWorking(p, &p.hunks[0])
			awaitScan(t, a)
			if got := contents(d.root); got != test.outside {
				t.Errorf("restored %q, want %q (%s)", got, test.outside, a.notice)
			}
		})
	}
}

func TestGitWorkingStaleRestore(t *testing.T) {
	root, run := gitFixture(t)
	path := filepath.Join(root, "values.txt")
	must(t, os.WriteFile(path, []byte("first\nlast"), 0644))
	run("add", ".")
	run("commit", "-qm", "initial")
	must(t, os.WriteFile(path, []byte("first\n"), 0644))
	a := historyApp(t, root)
	a.h = 550
	a.open("values.txt")
	d := a.doc()
	a.toggleGitView()
	waitDiff(t, a)
	p := a.revision
	if p == nil || len(p.hunks) != 1 || p.hunks[0].added != 0 {
		t.Fatal("missing final deletion")
	}
	a.restoreWorking(p, &p.hunks[0])
	awaitScan(t, a)
	if contents(d.root) != "first\nlast" {
		t.Fatal("lost unterminated final line", contents(d.root))
	}
	press(a, "Z", ctrl)
	waitDiff(t, a)
	p = a.revision
	run("add", ".")
	a.restoreWorking(p, &p.hunks[0])
	awaitScan(t, a)
	if contents(d.root) != "first\n" || a.notice != errChangeMoved.Error() {
		t.Fatal("restored a stale revision", contents(d.root), a.notice)
	}
	gitText(t, root, ":values.txt", "first\n")
}

func TestRestoreLostFinalNewline(t *testing.T) {
	for _, tc := range []struct {
		name, base, draft string
		row               int
	}{
		{"one line", "a\nb\nc\n", "a\nb", 2},
		{"several lines", "a\nb\nc\nd\n", "a\nb", 2},
		{"blank line", "a\n\n", "a", 1},
		{"unterminated base", "a\nb\nc", "a\nb", 2},
		{"CRLF", "a\r\nb\r\nc\r\n", "a\r\nb", 2},
		{"terminated draft", "a\nb\nc\n", "a\nb\n", 2},
		{"empty draft", "a\nb\n", "", 0},
	} {
		for _, action := range []string{"working", "head", "staged"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				root, run := gitFixture(t)
				run("config", "core.autocrlf", "false")
				path := filepath.Join(root, "values.txt")
				must(t, os.WriteFile(path, []byte(tc.base), 0644))
				run("add", ".")
				run("commit", "-qm", "initial")
				must(t, os.WriteFile(path, []byte(tc.draft), 0644))
				a := historyApp(t, root)
				a.h = 550
				a.open("values.txt")
				d := a.doc()
				if action == "working" {
					a.toggleGitView()
					waitDiff(t, a)
					p := a.revision
					if p == nil || len(p.hunks) != 1 {
						t.Fatal("missing final deletion")
					}
					a.restoreWorking(p, &p.hunks[0])
				} else {
					d.set(point(d.root.len()))
					a.restoreChange(action == "staged")
				}
				awaitScan(t, a)
				if got := contents(d.root); got != tc.base {
					t.Fatalf("got %q, want %q, notice %q", got, tc.base, a.notice)
				}
				if row := d.root.prefix(d.main().Head).lines; row != tc.row {
					t.Fatalf("caret on row %d, want %d", row, tc.row)
				}
				press(a, "Z", ctrl)
				if got := contents(d.root); got != tc.draft {
					t.Fatalf("undo: got %q, want %q", got, tc.draft)
				}
			})
		}
	}
}

// A file can stay modified without a change to show.
func TestGitWorkingLineEndings(t *testing.T) {
	const lf, crlf = "one\ntwo\nthree\n", "one\r\ntwo\r\nthree\r\n"
	for _, tc := range []struct{ name, autocrlf, staged, work, want string }{
		{"CRLF on disk", "false", lf, crlf, "LF → CRLF"},
		{"LF on disk", "false", crlf, lf, "CRLF → LF"},
		{"one CR", "false", lf, "one\ntwo\r\nthree\n", "LF → CRLF"},
		{"lost final newline", "false", lf, "one\ntwo\nthree", "LF → EOF"},
		{"new final newline", "false", "one\ntwo\nthree", lf, "EOF → LF"},
		{"edited line", "false", lf, "one\r\nTWO\r\nthree\r\n", "1 change"},
		{"converted by Git", "true", lf, crlf, ""},
	} {
		for _, view := range []string{"split", "gutter"} {
			t.Run(tc.name+"/"+view, func(t *testing.T) {
				root, run := gitFixture(t)
				run("config", "core.autocrlf", "false")
				path := filepath.Join(root, "values.txt")
				must(t, os.WriteFile(path, []byte("base\n"), 0644))
				run("add", ".")
				run("commit", "-qm", "initial")
				must(t, os.WriteFile(path, []byte(tc.staged), 0644))
				run("add", ".")
				run("config", "core.autocrlf", tc.autocrlf)
				must(t, os.WriteFile(path, []byte(tc.work), 0644))
				a := historyApp(t, root)
				a.w, a.h = 1500, 550
				a.prefs.GitGutter = view == "gutter"
				prepareStatusPainter(a)
				a.small.glyphs['→'] = a.small.glyphs['-']
				// Use the glyph coordinates to read the heading painted without GL.
				for r, g := range a.small.glyphs {
					g.at.x = 100 + int(r)
					a.small.glyphs[r] = g
				}
				check := func(want string) {
					t.Helper()
					waitDiff(t, a)
					a.list = a.list[:0]
					if a.revision != nil {
						a.drawRevisionBar(a.revision)
					} else if a.workBar() {
						a.drawWorkBar()
					}
					var text strings.Builder
					for _, q := range a.list {
						if q.u >= 100 {
							text.WriteRune(rune(q.u - 100))
						}
					}
					got := text.String()
					badge := strings.Contains(want, "→")
					if view == "gutter" && !badge {
						want = ""
					}
					if !strings.Contains(got, want) || (a.changes.endings != "") != badge {
						t.Fatalf("heading %q, want %q", got, want)
					}
				}
				a.open("values.txt")
				a.toggleGitView()
				check(tc.want)
				if tc.name == "one CR" {
					var m mapMarks
					m.update(&a.changes, a.revision, 4, wrapIndex{})
					if len(m.runs) != 1 || m.runs[0] != (mapMark{1, 2, 2}) {
						t.Fatalf("ending minimap marks: %v", m.runs)
					}
					for line := 0; line < 4; line++ {
						if a.endingMarked(a.doc(), line) != (line == 1) {
							t.Fatalf("wrong gutter mark on line %d", line)
						}
					}
					if a.changes.at(1) != nil {
						t.Fatal("ending marker exposed as actionable hunk")
					}
				}
				if tc.want == "" {
					return
				}
				if strings.Contains(tc.want, "→") {
					a.doc().apply([]change{{0, 0, "x"}}, false)
					check("1 change")
					a.focus = "code"
					press(a, "Z", ctrl)
					check(tc.want)
					return
				}
				// Staging the only change leaves the other line endings.
				stageForTest(t, root, entry{name: "values.txt"}, gitBlock(&a.changes.hunks[0]))
				gitText(t, root, ":values.txt", "one\nTWO\r\nthree\n")
				a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
				check("LF → CRLF")
			})
		}
	}
}

func TestCompactWorkingDiff(t *testing.T) {
	a := scrollApp()
	a.h, a.focus, a.gitView = 600, "tree", &gitView{}
	a.win, a.palette = &window{}, &themes[0]
	d := a.doc()
	a.changes.name, a.changes.snapshot = a.activeName(), d.root
	a.changes.hunks = []gitHunk{{old: 23, line: 23, added: 1, removed: 1}, {old: 30, line: 30, added: 1, removed: 1}}
	old := &document{root: d.root, readOnly: true}
	a.installWorking(old)
	p := a.revision
	if a.handlers != &wrappedEditor || d.main().Head != d.root.start(23) || p.row != 20 {
		t.Fatal("expected the first change in a wrapped comparison")
	}
	a.editorList()
	if a.visualRow(24)-a.visualRow(23) < 2 {
		t.Fatal("long lines did not wrap")
	}
	b := a.revisionSteps(p)
	a.mouse(event{kind: evDown, button: 1, x: b.x + b.w - 1, y: b.y + 1})
	if !a.scrolling() || d.main().Head != d.root.start(30) {
		t.Fatal("next change missed the draft line")
	}
	a.installWorking(old)
	if d.main().Head != d.root.start(30) {
		t.Fatal("refresh moved the caret")
	}
	for _, width := range []int{1600, 1920} {
		a.w = width
		a.bindEditor()
		a.editorList()
		if p.stacked || a.handlers != &wrappedEditor || len(a.Wraps) != 0 {
			t.Fatal("split view must wrap without changing the file setting", width)
		}
		base := p.rightRows.view(30)
		if a.visualRow(base+1)-a.visualRow(base) < 2 {
			t.Fatal("long change clipped in split view", width)
		}
	}
	a.setWrap(a.activeName(), false)
	if a.handlers != nil {
		t.Fatal("explicit wrap override ignored")
	}
	a.w = 800
	a.bindEditor()
	if a.handlers != nil {
		t.Fatal("resize lost the file override")
	}
	a.setWrap(a.activeName(), true)
	a.closeRevision()
	if a.handlers != nil || len(a.Wraps) != 0 {
		t.Fatal("wrapping leaked into the editor")
	}
}

func TestReplacementBoundaries(t *testing.T) {
	p := &revisionPreview{split: true, old: &document{root: tiny("aè🌻b")}, draft: &document{root: tiny("aé🌼b")}}
	p.snapshot = p.draft.root
	h := &gitHunk{added: 1, removed: 1}
	if p.replacement(h, false) != (cursor{1, 7}) || p.replacement(h, true) != (cursor{1, 7}) {
		t.Fatal("emphasis split a UTF-8 character")
	}
	p.draft.root = tiny("new text")
	if !p.replacement(h, true).empty() {
		t.Fatal("stale replacement after editing")
	}
}

func TestReplacementBackground(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.scale = 163.0 / 96
	for i, tint := range []ink{a.red, a.gitNew} {
		a.list = nil
		y := 41 + i*a.lh
		a.drawReplacement(selectionSpan{2, 5}, nil, 100, y, tint)
		b := a.drawRect(box{100 + 2*a.cw, y, 3 * a.cw, a.lh})
		want := quad{uint16(b.x), uint16(b.y), uint16(b.w), uint16(b.h), -1, 0, tint.opacity(66)}
		if len(a.list) != 1 || a.list[0] != want {
			t.Fatalf("expected a single full-height background %v, got %v", want, a.list)
		}
	}
}

func TestMixedEndingMarkers(t *testing.T) {
	old, current := []byte("a\r\nb\nc\nd"), []byte("a\nb\nc\r\nd")
	if got := endingSummary(old, current); got != "Mixed line endings" {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		data []byte
		want []string
	}{
		{old, []string{"CRLF", "LF", "LF", "EOF"}},
		{current, []string{"LF", "LF", "CRLF", "EOF"}},
	} {
		d, err := revisionDocument(tc.data)
		must(t, err)
		for line, want := range tc.want {
			if got := lineEnding(d.root, line); got != want {
				t.Fatalf("line %d: got %s, want %s", line, got, want)
			}
		}
	}
}
