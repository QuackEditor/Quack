package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGitInspectWithoutCheckout(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, body string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0644)) }
	write("a.go", "first\n")
	run("add", ".")
	run("commit", "-qm", "root")
	run("branch", "topic")
	run("branch", "second")
	write("a.go", "second\n")
	write("b.go", "file\n")
	run("add", ".")
	run("commit", "-qm", "change", "-m", "details")
	a := historyApp(t, root)
	a.h = 600
	a.open("a.go")
	a.focus = "code"
	a.typed("draft")
	d := a.doc()
	before, caret := d.root, d.main()
	a.toggleHistory()
	waitHistory(t, a)
	head := a.git.head
	h := a.history
	idx := historyIndex(t, a, "root")
	for _, ref := range []int{-1, 0, 1} {
		a.chooseHistory(idx, ref, ref < 0)
		waitHistory(t, a)
		if o := a.overview(); o == nil || len(o.files) != 1 || a.doc() != nil {
			t.Fatal("expected the whole commit")
		}
		press(a, "F8", 0)
		waitHistory(t, a)
		v := a.inspection()
		if v == nil || v.id != h.rows[idx].id || len(v.paths) != 1 || a.revision == nil || a.revision.old.root.len() != 0 || contents(a.revision.draft.root) != "first\n" {
			t.Fatal("root inspection", v)
		}
		if author := v.identity; author == nil || author.name != h.rows[idx].author || author.email != "test@example.com" || author.email != h.rows[idx].email {
			t.Fatal("missing or inconsistent author", author)
		}
		if a.gitJob != nil || a.checkout != nil || a.git.head != head || a.git.branch != "test/main" || a.picker != nil {
			t.Fatal("unexpected checkout")
		}
		press(a, "Escape", 0)
		if a.history != h || a.inspection() != nil || a.doc() != d || d.root != before || d.main() != caret {
			t.Fatal("lost draft")
		}
	}
	h.selected = 0
	press(a, "Return", 0)
	waitHistory(t, a)
	press(a, "F8", 0)
	waitHistory(t, a)
	v := a.inspection()
	if v == nil || v.message != "change\n\ndetails" || len(v.paths) != 2 || v.selected != 0 || !a.doc().readOnly || a.revision.draft == d {
		t.Fatal("expected a file list", v)
	}
	press(a, "F8", 0)
	waitHistory(t, a)
	if v.selected != 1 || a.revision == nil || contents(a.revision.draft.root) != "file\n" {
		t.Fatal("next file", v)
	}
	press(a, "Escape", 0)
	a.historyMenu(event{}, idx, historyHit{ref: 1})
	if got := labels(a.treeMenu.actions); !strings.HasPrefix(got[0], "Checkout ") || !slices.Contains(got, "Copy Branch Name") {
		t.Fatal(got)
	}
	press(a, "Escape", 0)
	if a.gitJob != nil || a.checkout != nil || d.root != before {
		t.Fatal("menu dismissal")
	}
	actual, err := gitObject(context.Background(), root, "HEAD")
	must(t, err)
	if actual != head {
		t.Fatal("inspection moved HEAD")
	}
}

func TestGitInspectMerge(t *testing.T) {
	root, run := gitFixture(t)
	run("commit", "-qm", "base", "--allow-empty")
	add := func(name string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0644))
		run("add", ".")
		run("commit", "-qm", name)
	}
	run("switch", "-qc", "topic")
	add("topic.txt")
	run("switch", "-q", "test/main")
	add("base.txt")
	run("merge", "--no-ff", "-qm", "merge", "topic")
	ctx := context.Background()
	id, err := gitObject(ctx, root, "HEAD")
	must(t, err)
	for i, want := range []string{"topic.txt", "base.txt"} {
		c, err := readCommit(ctx, root, id, i)
		must(t, err)
		if len(c.parents) != 2 || len(c.paths) != 1 || c.paths[0] != want {
			t.Fatal(c)
		}
	}
}

func TestGitInspectSpecialChanges(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644))
	}
	write("mode", "script\n")
	write("gone", "deleted\n")
	run("add", ".")
	run("commit", "-qm", "root")
	head, err := gitObject(context.Background(), root, "HEAD")
	must(t, err)
	run("rm", "-q", "gone")
	write("binary", "binary\x00data")
	write("long", strings.Repeat("\n", maxDiffHunks+1))
	run("add", "binary", "long")
	run("update-index", "--chmod=+x", "mode")
	run("update-index", "--add", "--cacheinfo", "160000", head, "module")
	run("commit", "-qm", "special")
	run("commit", "--allow-empty", "-qm", "empty")
	a := historyApp(t, root)
	a.open("mode")
	d := a.doc()
	d.typeText("unsaved", false)
	before := d.root
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "empty"), -1, false)
	waitHistory(t, a)
	if a.revision != nil || a.inspection().note != "No files changed" || a.doc() != nil {
		t.Fatal("expected an empty commit")
	}
	press(a, "S", ctrl)
	if a.saving != nil || d.root != before || !d.dirty() {
		t.Fatal("empty inspection saved the underlying draft")
	}
	press(a, "W", ctrl)
	if a.inspection() != nil || a.doc() != d || a.quit || a.dialog != "" {
		t.Fatal("empty inspection closed the underlying tab")
	}
	a.chooseHistory(historyIndex(t, a, "special"), -1, false)
	waitHistory(t, a)
	v := a.inspection()
	if v == nil || len(v.paths) != 5 {
		t.Fatal("missing special changes", v)
	}
	for name, problem := range map[string]string{"binary": "Binary change", "module": "Submodule change", "long": errPreviewLarge.Error()} {
		a.inspectFile(v, slices.Index(v.paths, name))
		waitHistory(t, a)
		if a.doc() != nil || a.revision != nil || v.note != problem {
			t.Fatal("expected an explanation for", name, v.note)
		}
	}
	a.inspectFile(v, slices.Index(v.paths, "mode"))
	waitHistory(t, a)
	if p := a.revision; p == nil || p.problem != "100644 → 100755" || len(p.hunks) != 0 {
		t.Fatal("missing mode change", v.note)
	}
	a.inspectFile(v, slices.Index(v.paths, "gone"))
	waitHistory(t, a)
	if p := a.revision; p == nil || contents(p.old.root) != "deleted\n" || p.draft.root.len() != 0 || !p.draft.readOnly {
		t.Fatal("missing deletion", v.note)
	}
}

func TestInspectorSubjectReflowsOnResize(t *testing.T) {
	a := scrollApp()
	const subject = "Clarify commit details"
	v := &commitInspector{commitDetails: commitDetails{message: subject + "\n\nBody text", paths: []string{"README.md"}}}
	for _, width := range []int{200, 320, 200} {
		a.Width = width
		s := a.inspectorList(v, scrollList{height: 600})
		if (v.subjectLines > 1) != (width == 200) {
			t.Fatalf("width %d: unexpected wrapping %q", width, v.lines)
		}
		if got := strings.Join(v.lines[:v.subjectLines], " "); got != subject {
			t.Fatalf("width %d: subject %q", width, got)
		}
		if !slices.Equal(v.lines[v.subjectLines:], []string{"", "Body text"}) || s.count != v.fileRow(0)+1 {
			t.Fatalf("width %d: unexpected message or file rows %q, %d", width, v.lines, s.count)
		}
	}
}

func TestInspectorMatchesCommitCard(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), lane: 2}
	a := historyHintApp(c, 1)
	when := time.Date(2026, time.August, 12, 14, 23, 12, 0, time.Local).Unix()
	for _, r := range localDateTime(when) {
		a.small.glyphs[r] = a.small.glyphs['0']
	}
	a.small.glyphs['‹'] = a.small.glyphs['0']
	v := &commitInspector{commitDetails: commitDetails{id: c.id, message: "Subject\n\nBody", byline: "Test", when: when}}
	a.history.inspect = v
	drawn := func(id symbol, color ink) bool {
		a.list = nil
		a.drawInspector(v, a.sidebarList())
		return slices.ContainsFunc(a.list, func(q quad) bool {
			return int(q.u) == a.icons[id].x && q.color == color
		})
	}
	if !drawn(iconClock, a.muted) || drawn(iconDuplicate, a.dim) || drawn(iconDuplicate, a.fg) {
		t.Fatal("expected a clock beside the date and no copy button until hover")
	}
	v.copiedUntil = time.Now()
	if !drawn(iconCheck, a.green) {
		t.Fatal("expected a check after copying")
	}
	a.tickInspector(v, v.copiedUntil)
	if !v.copiedUntil.IsZero() || drawn(iconCheck, a.green) {
		t.Fatal("the check should clear")
	}
	// One background covers the hash and its icon.
	list := a.sidebarList()
	b := a.commitHashButton(v, list.header)
	for _, x := range []int{commitHashX + 2, b.x + b.w - 4} {
		a.mx, a.my = x, b.y+4
		if !drawn(iconDuplicate, a.fg) {
			t.Fatal("no copy button on hover")
		}
		if !slices.Contains(a.list, quad{uint16(b.x), uint16(b.y), uint16(b.w), uint16(b.h), -1, 0, a.toolHover()}) || !a.overInspectorHeading(x, b.y+4) {
			t.Fatal("expected one button for the hash and its icon", x, b)
		}
	}
	// It lines up with the heading over the comparison, separator included.
	if list.top() != list.header+revisionBar || b.y != list.header || b.y+b.h != list.top()-1 || !slices.Contains(a.list, quad{0, uint16(list.top() - 1), uint16(a.Width - 1), 1, -1, 0, a.border}) {
		t.Fatal("expected full-height buttons above a separator", b, list.top())
	}
	if !a.overInspectorHeading(20, b.y+4) || a.overInspectorHeading(b.x+b.w+3, b.y+4) || a.overInspectorHeading(20, list.top()+4) {
		t.Fatal("wrong pointer in the heading")
	}
}
