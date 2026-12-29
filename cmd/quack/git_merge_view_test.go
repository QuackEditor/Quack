package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func mergeFixture(left, right, result string) *mergeEditor {
	file := func(s string) syncFile { return syncFile{"100644", []byte(s)} }
	c := &mergeEditor{goal: -1, record: &syncRecord{Conflict: &conflictDraft{Name: "a.go", Stage: "merge", Left: file(left), Right: file(right), Result: file(result)}}}
	c.field.set(result)
	c.field.multiline = true
	c.field.at, c.field.anchor = 0, 0
	return c
}

func spanText(line string, spans []textSpan) []string {
	var list []string
	for _, s := range spans {
		list = append(list, line[s.from:s.to])
	}
	return list
}

func TestChangedWords(t *testing.T) {
	for _, c := range []struct {
		old, next string
		want      []string
	}{
		{"a := weight(1)\n", "a := weight(2)\n", []string{"2"}},
		{"return x\n", "return x, nil\n", []string{", nil"}},
		{"return x, nil\n", "return x\n", nil},
		{"width := 10 * size\n", "height := 10 * scale\n", []string{"height", "scale"}},
		{"alpha beta\n", "entirely different words\n", nil},
		{"καλημέρα κόσμε\n", "καλημέρα Γη\n", []string{"Γη"}},
		{"", "new\n", nil},
	} {
		if got := spanText(c.next, changedWords(c.old, c.next)); !slices.Equal(got, c.want) {
			t.Errorf("%q to %q: %q, want %q", c.old, c.next, got, c.want)
		}
	}
	// Splitting a statement in two marks only what is new.
	base, side := "one\nf(a, b)\nend\n", "one\nf(\n\ta, c)\nend\n"
	got := findMergeChanges([]byte(base), []byte(side))
	if !got.lines[1] || !got.lines[2] || got.lines[0] || got.lines[3] || !slices.Equal(spanText("\ta, c)", got.words[2]), []string{"c"}) {
		t.Fatal(got)
	}
	if got := findMergeChanges([]byte("a\nb\nc\n"), []byte("a\nc\n")); !got.cuts[1] || len(got.lines) > 0 {
		t.Fatal(got)
	}
}

func TestAlignMerge(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"a", "a"}, {"a\nb\n", "a\nx\ny\nb\n"}, {"a\nb\nc\n", "c\n"}, {"a\n", "a"}, {"", "x\ny\n"}, {"x\ny", "p\nq\nr\n"}} {
		rows, at := alignMerge([]byte(c[0]), []byte(c[1]))
		for side := range at {
			next := 0
			for i, row := range rows {
				if row[side] < 0 {
					continue
				}
				if row[side] != next || at[side][next] != i {
					t.Fatalf("%q side %d: line %d in %v, %v", c, side, next, rows, at)
				}
				next++
			}
			if next != textLines(c[side]) || at[side][next] != len(rows) {
				t.Fatalf("%q side %d: %d lines in %v", c, side, next, rows)
			}
		}
	}
}

const mergedText = "top\n<<<<<<< HEAD\nL1\nL2\n||||||| base\nB\n=======\nR1\n>>>>>>> topic\nmid\nleft only\nright only\nby hand\nend\n"

func TestMergeRegions(t *testing.T) {
	a := scrollApp()
	c := mergeFixture("top\nL1\nL2\nmid\nleft only\nend\n", "top\nR1\nmid\nright only\nend\n", mergedText)
	v, _ := a.mergeView(c)
	if len(v.regions) != 1 {
		t.Fatal(v.regions)
	}
	r := v.regions[0]
	if r.sides != [2][2]int{{1, 3}, {1, 2}} || r.rows != [2]int{1, 3} || r.line != 1 || r.baseLine != 4 || r.midLine != 6 || r.endLine != 8 || r.toLine != 9 {
		t.Fatalf("%+v", r)
	}
	want := []mergeTint{mergeSame, mergeMarker, mergeCurrent, mergeCurrent, mergeMarker, mergeBase, mergeMarker, mergeIncoming, mergeMarker,
		mergeSame, mergeCurrent, mergeIncoming, mergeEdited, mergeSame, mergeSame}
	if !slices.Equal(v.tints, want) {
		t.Fatal(v.tints)
	}
	if v.source[2] != 1 || v.source[3] != 2 || v.source[7] != 1 || v.source[10] != 4 || v.source[11] != 3 {
		t.Fatal(v.source)
	}
	for i := 1; i < len(v.anchors); i++ {
		if p, q := v.anchors[i-1], v.anchors[i]; q.line <= p.line || q.row < p.row {
			t.Fatal(v.anchors)
		}
	}
	if !v.unresolved {
		t.Fatal("unresolved")
	}
	a.runMergeAction(c, useBoth, 0)
	if v, _ = a.mergeView(c); len(v.regions) != 0 || v.unresolved || !strings.HasPrefix(c.field.text, "top\nL1\nL2\nR1\nmid\n") {
		t.Fatalf("%q", c.field.text)
	}
}

// Both sides of a conflict can repeat the same lines.
func TestMergeRegionsRepeatLines(t *testing.T) {
	left := "a\n\tColor\n}\n\nfunc f() {\n\treturn 1\n}\n"
	right := "a\n\tWeight\n}\n\nfunc f() {\n\treturn 2\n\treturn 3\n}\n"
	c := mergeFixture(left, right, "a\n<<<<<<< x\n\tColor\n}\n\nfunc f() {\n\treturn 1\n=======\n\tWeight\n}\n\nfunc f() {\n\treturn 2\n\treturn 3\n>>>>>>> y\n}\n")
	v, _ := scrollApp().mergeView(c)
	if r := v.regions[0]; r.sides != [2][2]int{{1, 6}, {1, 7}} || r.rows != [2]int{1, 7} {
		t.Fatalf("%+v", r)
	}
	for i, tint := range v.tints {
		if i == 0 || i > 14 {
			if tint != mergeSame {
				t.Fatal(i, tint)
			}
		}
	}
}

// Scrolling either half shows the same place in the other one.
func TestMergeScrollFollows(t *testing.T) {
	filler := func(name string) string { return strings.Repeat(name+"\n", 40) }
	var before, after strings.Builder
	for i := 0; i < 40; i++ {
		before.WriteString("before ")
		before.WriteString(strings.Repeat("x", i))
		before.WriteByte('\n')
		after.WriteString("after ")
		after.WriteString(strings.Repeat("y", i))
		after.WriteByte('\n')
	}
	left := before.String() + filler("L") + after.String()
	right := before.String() + "R\n" + after.String()
	result := before.String() + "<<<<<<< a\n" + filler("L") + "=======\nR\n>>>>>>> b\n" + after.String()
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a := scrollApp()
		a.prefs.WordWrap = wrap
		a.h = 900
		c := mergeFixture(left, right, result)
		v, f := a.mergeView(c)
		for _, line := range []int{0, 20, 40, 84, 100} {
			c.versionsLead = false
			c.at = position(v.screenRow(true, line))
			a.followMerge(c, v, f)
			row, _ := v.lineAt(false, int(c.above+.5))
			want := line
			if line == 84 {
				want = 80
			} else if line > 84 {
				want = line - 4
			}
			if row != want {
				t.Fatalf("wrap %v: result line %d is next to row %d, want %d", wrap, line, row, want)
			}
			at := c.at
			c.versionsLead, c.at = true, 0
			a.followMerge(c, v, f)
			if back, _ := v.lineAt(true, int(c.at+.5)); back != line {
				t.Fatalf("wrap %v: %v came back as %v", wrap, at, c.at)
			}
		}
	}
}

func TestMergeKeys(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := scrollApp()
	// Closing the tab stores the session, which needs a file on disk.
	a.state = filepath.Join(t.TempDir(), "session.json")
	path := filepath.Join(t.TempDir(), "file")
	must(t, os.WriteFile(path, nil, 0644))
	info, err := os.Stat(path)
	must(t, err)
	a.Tabs[0].doc.disk = info
	text := "\tone\n<<<<<<< a\nL\n=======\nR\n>>>>>>> b\nmid\n<<<<<<< a\nL\n=======\nR\n>>>>>>> b\n"
	c := mergeFixture("\tone\nL\nmid\nL\n", "\tone\nR\nmid\nR\n", text)
	c.record.Root = t.TempDir()
	a.openMerge(c)
	if a.doc() != nil || a.guestFile() != "" || a.comparedFile() != "a.go" || !a.fileTabSelected() || !a.current().merges() {
		t.Fatal("the tab underneath still owns the editor")
	}
	key := func(name string, mod modifiers) bool {
		e := command{key: name, mod: mod}.event()
		e.kind = evKey
		return a.mergeEvent(e)
	}
	first, second := strings.Index(text, "<<<"), strings.LastIndex(text, "<<<")
	second = strings.LastIndex(text[:second+3], "\n") + 1
	for _, step := range []struct {
		mod modifiers
		at  int
	}{{0, first}, {0, second}, {0, first}, {shift, second}, {shift, first}} {
		if !key("F7", step.mod) || c.field.at != step.at {
			t.Fatalf("at %d, want %d", c.field.at, step.at)
		}
	}
	// The digit also arrives as text.
	key("2", alt)
	a.mergeEvent(event{kind: evText, key: "2"})
	if !strings.HasPrefix(c.field.text, "\tone\nR\nmid\n<<<<<<< a") {
		t.Fatalf("%q", c.field.text)
	}
	key("Home", ctrl)
	key("End", 0)
	key("Return", 0)
	a.mergeEvent(event{kind: evText, key: "x"})
	if !strings.HasPrefix(c.field.text, "\tone\n\tx\nR") {
		t.Fatalf("%q", c.field.text)
	}
	// Typing is stored when it pauses.
	if c.saveAt.IsZero() || a.wait() > 80 {
		t.Fatal("nothing scheduled")
	}
	a.pollMerge(c.saveAt)
	if !c.saveAt.IsZero() {
		t.Fatal("still scheduled")
	}
	if r, err := loadSyncRecord(c.record.Root); err != nil || string(r.Conflict.Result.Data) != c.field.text {
		t.Fatal("edits not stored", err)
	}
	if key("P", ctrl) || key(",", ctrl) || key("Tab", ctrl) {
		t.Fatal("took a global shortcut")
	}
	a.focus = "search"
	if key("Left", 0) || a.mergeEvent(event{kind: evText, key: "z"}) {
		t.Fatal("took input for the search field")
	}
	a.focus = "code"
	a.mergeEvent(event{kind: evText, key: "y"})
	key("Escape", 0)
	if r, err := loadSyncRecord(c.record.Root); err != nil || string(r.Conflict.Result.Data) != c.field.text {
		t.Fatal("closed without storing the last key", err)
	}
	if a.syncUI.editor != nil || a.doc() == nil || a.guestFile() != "" {
		t.Fatal("still open")
	}
}

func TestMergeMouse(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := scrollApp()
	a.h, a.w = 700, 1400
	c := mergeFixture("one\nL\nend\n", "one\nR\nend\n", "one\n<<<<<<< a\nL\n=======\nR\n>>>>>>> b\nend word\n")
	c.record.Root = t.TempDir()
	a.openMerge(c)
	_, f := a.mergeView(c)
	pane := f.panes[resultPane]
	at := func(line, col int) event {
		return event{kind: evDown, button: 1, clicks: 1, x: pane.x + f.gutter[resultPane] + col*a.cw + 1, y: pane.y + line*a.lh + 3}
	}
	e := at(6, 2)
	a.mergeEvent(e)
	e.kind = evMouse
	e.x += 3 * a.cw
	a.mergeEvent(e)
	e.kind = evUp
	a.mergeEvent(e)
	if got := c.field.text[c.field.anchor:c.field.at]; got != "d w" || c.selecting {
		t.Fatalf("selected %q", got)
	}
	e = at(6, 5)
	e.clicks = 2
	a.mergeEvent(e)
	a.mergeEvent(event{kind: evUp, button: 1})
	if got := c.field.text[c.field.anchor:c.field.at]; got != "word" {
		t.Fatalf("double click selected %q", got)
	}
	if a.mergeEvent(event{kind: evDown, button: 1, x: 20, y: 300}) {
		t.Fatal("took a click in the sidebar")
	}
	// The bar can be dragged, but only its edge shows the resize pointer.
	for y, want := range map[int]int{f.bar.y: cursorNS, f.bar.y + f.bar.h/2: cursorArrow} {
		if icon, ok := a.mergePointer(f.bar.x+f.bar.w/3, y); !ok || icon != want {
			t.Fatal("pointer over the bar", y, icon)
		}
	}
	// The choices beside the conflict.
	v, f := a.mergeView(c)
	found := false
	for _, b := range a.mergeButtons(c, v, f) {
		if b.w <= 0 || b.x < a.Width || b.x+b.w > a.w {
			t.Fatalf("button outside the editor %+v", b)
		}
		if b.small && b.action == useIncoming {
			found = true
			a.mergeEvent(event{kind: evDown, button: 1, clicks: 1, x: b.x + 3, y: b.y + 3})
			break
		}
	}
	if !found || c.field.text != "one\nR\nend word\n" {
		t.Fatalf("%q", c.field.text)
	}
}

// The two sides of a merge are told apart by color in every theme.
func TestMergeColorsDiffer(t *testing.T) {
	for _, p := range themes {
		far := 0
		for shift := 0; shift <= 16; shift += 8 {
			d := int(p.gitNew>>shift&255) - int(p.incoming>>shift&255)
			far += d * d
		}
		if far < 60*60 {
			t.Errorf("%s: %06x and %06x look alike", p.name, p.gitNew, p.incoming)
		}
	}
}

func TestMergeUndo(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := scrollApp()
	a.w, a.h = 1400, 700
	text := "<<<<<<< a\nL\n=======\nR\n>>>>>>> b\n"
	c := mergeFixture("L\n", "R\n", text)
	c.record.Root = t.TempDir()
	a.openMerge(c)
	undo := func() (mergeButton, bool) {
		v, f := a.mergeView(c)
		for _, b := range a.mergeButtons(c, v, f) {
			if b.action == undoMerge && b.kind != disabledAction {
				return b, true
			}
		}
		return mergeButton{}, false
	}
	if _, ok := undo(); ok {
		t.Fatal("nothing to undo yet")
	}
	a.runMergeAction(c, useIncoming, -1)
	b, ok := undo()
	if c.field.text != "R\n" || !ok {
		t.Fatal("no Undo button", c.field.text)
	}
	a.mergeEvent(event{kind: evDown, button: 1, clicks: 1, x: b.x + 3, y: b.y + 3})
	if v, _ := a.mergeView(c); c.field.text != text || len(v.regions) != 1 {
		t.Fatalf("%q", c.field.text)
	}
}

func TestMergeUndoMovesNothing(t *testing.T) {
	for _, width := range []int{420, 600, 800, 1400} {
		a := scrollApp()
		a.w, a.h = width, 600
		c := mergeFixture("L\n", "R\n", "<<<<<<< a\nL\n=======\nR\n>>>>>>> b\nend\n")
		boxes := func() map[mergeAction]box {
			v, f := a.mergeView(c)
			m := map[mergeAction]box{}
			for _, b := range a.mergeButtons(c, v, f) {
				if !b.small {
					m[b.action] = b.box
				}
			}
			return m
		}
		before := boxes()
		c.field.at, c.field.anchor = c.field.len(), c.field.len()
		c.field.insert("x")
		if after := boxes(); !maps.Equal(before, after) {
			t.Fatalf("%d wide: %v became %v", width, before, after)
		}
	}
}

// A merge with conflicts in a, b and c.
func mergeTabs(t *testing.T) (u conflictUI, run func(...string), settle func()) {
	ctx := context.Background()
	root, run := syncFixture(t)
	names := []string{"a", "b", "c"}
	write := func(text string) {
		for _, name := range names {
			must(t, os.WriteFile(filepath.Join(root, name), []byte(text+"\n"), 0644))
		}
		must(t, os.WriteFile(filepath.Join(root, "plain.txt"), []byte("plain\n"), 0644))
		run("add", "-A")
		run("commit", "-qm", text)
	}
	write("base")
	run("switch", "-qc", "topic")
	write("theirs")
	run("switch", "-q", "test/main")
	write("ours")
	if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
		t.Fatal("no conflict")
	}
	u = conflictUI{t, historyApp(t, root)}
	a := u.a
	a.h, a.focused = 700, true
	a.git.gitStatus = readGitStatus(ctx, root, gitStatus{})
	settle = func() {
		t.Helper()
		for i := 0; i < 3; i++ {
			a.pollSync(time.Now())
			u.wait()
			a.restoreMerge()
			u.wait()
		}
	}
	settle()
	return u, run, settle
}

func (u conflictUI) tabs(want ...string) {
	u.Helper()
	var got []string
	for _, t := range u.a.Tabs {
		name := t.title()
		if t.merges() {
			name += "!"
		}
		if !t.Preview {
			name += "+"
		}
		got = append(got, name)
	}
	if !slices.Equal(got, want) {
		u.Fatalf("%q, want %q", got, want)
	}
}

func (u conflictUI) click(i, clicks int) {
	s := u.a.conflictPane().scrollList
	u.a.mouse(event{kind: evDown, button: 1, clicks: clicks, x: 60, y: s.origin() + i*s.stride + 4})
}

func TestMergeTabs(t *testing.T) {
	u, run, settle := mergeTabs(t)
	a, tabs, click := u.a, u.tabs, u.click
	shown := func(name string) {
		t.Helper()
		c := a.syncUI.editor
		if name == "" {
			if c != nil {
				t.Fatal("still open")
			}
		} else if c == nil || c.record.Conflict.Name != name || !a.mergeTabOpen() || a.current().diff.path != name {
			t.Fatal("not showing", name, a.notice)
		}
	}
	click(0, 1)
	settle()
	shown("a")
	tabs("a!")
	click(1, 1) // takes the place of the temporary tab
	settle()
	shown("b")
	tabs("b!")
	click(2, 1)
	click(2, 2) // while it is still loading
	settle()
	shown("c")
	tabs("c!+")
	click(0, 1)
	settle()
	shown("a")
	// Another file leaves it open, and it comes back with the draft.
	a.syncUI.editor.field.set("draft\n")
	a.openMode("plain.txt", true)
	settle()
	shown("")
	tabs("c!+", "a!", "plain.txt")
	a.switchTab(1)
	settle()
	shown("a")
	if a.syncUI.editor.field.text != "draft\n" {
		t.Fatalf("%q", a.syncUI.editor.field.text)
	}
	c := a.syncUI.editor
	if a.switchTab(1); a.syncUI.editor != c {
		t.Fatal("clicking the selected tab loaded it again")
	}
	a.keepPreview() // double click on the tab
	a.finishMergeEdit(c, 6)
	shown("a") // Escape only closes a temporary one
	tabs("c!+", "a!+", "plain.txt")
	a.removeTab(1, false)
	settle()
	tabs("c!+", "plain.txt")
	shown("")
	// Resolving a file continues in the same place.
	a.switchTab(0)
	settle()
	shown("c")
	a.syncUI.editor.field.set("c\n")
	a.finishMergeEdit(a.syncUI.editor, 5)
	settle()
	shown("a")
	tabs("a!", "plain.txt")
	// The operation ends somewhere else.
	a.openMode("plain.txt", true)
	run("merge", "--abort")
	a.syncUI.next = time.Time{}
	settle()
	tabs("plain.txt")
}

func TestMergeUndoAfterSwitch(t *testing.T) {
	u, _, settle := mergeTabs(t)
	a := u.a
	u.click(0, 1)
	settle()
	before := a.syncUI.editor.field.text
	a.runMergeAction(a.syncUI.editor, useCurrent, 0)
	a.openMode("plain.txt", true)
	settle()
	a.switchTab(0)
	settle()
	if got := a.syncUI.editor.field.text; got != "ours\n" {
		t.Fatalf("%q", got)
	}
	a.runMergeAction(a.syncUI.editor, undoMerge, 0)
	if got := a.syncUI.editor.field.text; got != before {
		t.Fatalf("%q, want %q", got, before)
	}
}

// The menu of the conflict list works beside an open conflict.
func TestMergeAbortFromMenu(t *testing.T) {
	u, _, settle := mergeTabs(t)
	a := u.a
	u.click(0, 1)
	settle()
	u.menu("Abort Merge", "Abort")
	settle()
	if a.syncUI.editor != nil {
		t.Fatal("still open")
	}
	a.openMode("plain.txt", true)
	settle()
	if r, err := loadSyncRecord(a.root); r != nil || err != nil {
		t.Fatal("the record came back", r, err)
	}
	u.tabs("plain.txt")
}

func TestMergeResolvedOutside(t *testing.T) {
	for _, active := range []bool{false, true} {
		u, run, settle := mergeTabs(t)
		a := u.a
		a.openMode("plain.txt", false)
		u.click(0, 1)
		settle()
		if !active {
			a.switchTab(0)
		}
		a.leaveMerge()
		a.review = &gitReview{cancel: func() {}}
		a.focus = "commit"
		run("add", "a")
		a.syncUI.next = time.Time{}
		a.pollSync(time.Now())
		u.wait()
		u.tabs("plain.txt+")
		if a.review == nil || a.focus != "commit" {
			t.Fatal("left the comparison", active, a.focus)
		}
		a.review = nil
		if a.doc() == nil {
			t.Fatal("no file behind the comparison")
		}
	}
}

// The next conflict has a tab already, left of the last one.
func TestMergeNextKeptTab(t *testing.T) {
	u, _, settle := mergeTabs(t)
	u.click(1, 1)
	u.click(1, 2)
	settle()
	u.click(0, 1)
	settle()
	u.tabs("b!+", "a!")
	u.edit("a\n", 5)
	settle()
	u.tabs("b!+")
	if c := u.a.syncUI.editor; c == nil || c.record.Conflict.Name != "b" {
		t.Fatal("not showing b", u.a.notice)
	}
}

func TestMergeButtonsFit(t *testing.T) {
	for _, width := range []int{420, 600, 900, 1500} {
		a := scrollApp()
		a.w, a.h = width, 600
		c := mergeFixture("L\n", "R\n", "<<<<<<< a\nL\n=======\nR\n>>>>>>> b\n")
		v, f := a.mergeView(c)
		list := a.mergeButtons(c, v, f)
		for i, b := range list {
			if b.x < a.Width || b.x+b.w > a.w {
				t.Fatalf("%d wide: %+v", width, b)
			}
			for _, other := range list[:i] {
				if b.x < other.x+other.w && other.x < b.x+b.w && b.y < other.y+other.h && other.y < b.y+b.h {
					t.Fatalf("%d wide: %+v overlaps %+v", width, b, other)
				}
			}
		}
	}
}

func TestNextConflictFile(t *testing.T) {
	l := conflictSection{files: []conflictFile{{name: "a", blocks: 1}, {name: "b", resolved: true}, {name: "c", blocks: 2}, {name: "d", note: "deleted"}}}
	for _, step := range [][2]string{{"c", "d"}, {"d", "a"}, {"a", ""}, {"missing", ""}} {
		if next := l.resolve(step[0]); next != step[1] {
			t.Fatalf("%q after %q, want %q", next, step[0], step[1])
		}
	}
	if l.left() != 0 {
		t.Fatal(l.files)
	}
}

func TestConflictSection(t *testing.T) {
	ctx := context.Background()
	root, run := syncFixture(t)
	must(t, os.MkdirAll(filepath.Join(root, "dir"), 0755))
	must(t, os.WriteFile(filepath.Join(root, "dir", "b"), []byte("base\n"), 0644))
	run("add", "-A")
	run("commit", "-qm", "b")
	for _, name := range []string{"topic", "test/main"} {
		if name == "topic" {
			run("switch", "-c", name)
		} else {
			run("switch", name)
		}
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte(name+"\n"), 0644))
		if name == "topic" {
			run("rm", "-q", "dir/b")
		} else {
			must(t, os.WriteFile(filepath.Join(root, "dir", "b"), []byte("mine\n"), 0644))
		}
		run("commit", "-qam", name)
	}
	if _, e := gitRun(ctx, root, "", "merge", "topic"); e == nil {
		t.Fatal("no conflict")
	}
	u := conflictUI{t, historyApp(t, root)}
	a := u.a
	a.h = 700
	refresh := func() {
		t.Helper()
		a.git.gitStatus = readGitStatus(ctx, root, gitStatus{})
		a.syncUI.next = time.Time{}
		a.focused = true
		a.pollSync(time.Now())
		u.wait()
	}
	if a.conflictHeight() != 0 {
		t.Fatal("shown before anything is known")
	}
	refresh()
	b := filepath.Join("dir", "b")
	files := a.syncUI.conflicts.files
	if len(files) != 2 || files[0] != (conflictFile{name: "a", blocks: 1}) || files[1] != (conflictFile{name: b, note: "deleted"}) {
		t.Fatalf("%+v", files)
	}
	panel := a.conflictsPanel()
	if panel.h == 0 || panel.y+panel.h != a.contentBottom() || a.sidebarList().top()+a.sidebarList().height > panel.y {
		t.Fatal(panel, a.sidebarList())
	}
	row := func(i int) event {
		s := a.conflictPane().scrollList
		return event{kind: evDown, button: 1, clicks: 1, x: 60, y: s.origin() + i*s.stride + 4}
	}
	a.mouse(row(0))
	u.wait()
	c := a.syncUI.editor
	if c == nil || c.record.Conflict.Name != "a" || c.incoming != "topic" || string(c.record.Conflict.Base.Data) != "base\n" || !c.start {
		t.Fatal("not open", a.notice)
	}
	// Conflicts have to be gone before continuing.
	next, _ := a.conflictActions()
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: next.x + 5, y: next.y + 5})
	u.wait()
	if snapshotFor(t, root).Operation != "Merge" || a.syncUI.editor != nil {
		t.Fatal("continued with conflicts")
	}
	a.mouse(row(0))
	u.wait()
	u.edit("done\n", 5)
	// The next file opens by itself.
	u.wait()
	if c := a.syncUI.editor; c == nil || c.record.Conflict.Name != b {
		t.Fatal("the next conflict is not open")
	}
	a.finishMergeEdit(a.syncUI.editor, 6)
	refresh()
	if files = a.syncUI.conflicts.files; len(files) != 2 || !files[0].resolved || files[1].resolved || a.syncUI.conflicts.left() != 1 {
		t.Fatalf("%+v", files)
	}
	a.mouse(row(1))
	u.wait()
	// Its old text is next to the changed one.
	if c = a.syncUI.editor; c == nil {
		t.Fatal("the deleted file is not open", a.notice)
	}
	v, f := a.mergeView(c)
	if v.gone != 1 || v.panes[0].text != "mine\n" || v.panes[1].text != "base\n" || c.field.text != "mine\n" || !v.changes[1].lines[0] {
		t.Fatalf("%d %q %q %q", v.gone, v.panes[0].text, v.panes[1].text, c.field.text)
	}
	i := slices.IndexFunc(a.mergeButtons(c, v, f), func(b mergeButton) bool { return b.label == "Delete file" })
	if i < 0 {
		t.Fatal("no button to delete the file")
	}
	if slices.ContainsFunc(a.mergeButtons(c, v, f), func(b mergeButton) bool { return b.action == undoMerge }) {
		t.Fatal("Undo beside Delete file")
	}
	del := a.mergeButtons(c, v, f)[i]
	a.mergeEvent(event{kind: evDown, button: 1, clicks: 1, x: del.x + 3, y: del.y + 3})
	u.wait()
	if _, err := os.Stat(filepath.Join(root, b)); !os.IsNotExist(err) {
		t.Fatal("not deleted", err)
	}
	refresh()
	if a.syncUI.conflicts.left() != 0 || a.conflictHeight() == 0 {
		t.Fatalf("%+v", a.syncUI.conflicts)
	}
	next, _ = a.conflictActions()
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: next.x + 5, y: next.y + 5})
	u.wait()
	if s := snapshotFor(t, root); s.Operation != "" {
		t.Fatal("still merging", a.notice)
	}
	if a.gitView != nil || !strings.Contains(a.notice, "complete") {
		t.Fatal("not reported as complete", a.notice)
	}
	refresh()
	if a.conflictHeight() != 0 || len(a.syncUI.conflicts.files) != 0 {
		t.Fatal("list stayed after the merge")
	}
}

func TestConflictSectionRefresh(t *testing.T) {
	var section conflictSection
	s := syncSnapshot{Root: "repo", Operation: "Merge"}
	section.update(s, []conflictFile{{name: "b", blocks: 2}, {name: "d", blocks: 1}, {name: "f", blocks: 1}})
	active := []conflictFile{{name: "a"}, {name: "d", blocks: 3}, {name: "e"}}
	want := []conflictFile{{name: "a"}, {name: "b", resolved: true}, {name: "d", blocks: 3}, {name: "e"}, {name: "f", resolved: true}}
	if !section.update(s, active) || !slices.Equal(section.files, want) || section.update(s, active) {
		t.Fatal(section.files)
	}
	s.Operation = "Rebase"
	if !section.update(s, active) || !slices.Equal(section.files, active) {
		t.Fatal(section.files)
	}
}
