package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChangesOverview(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
	middle := strings.Repeat("same\n", 14)
	write("both", "base\n"+middle+"end\n")
	write("gone", "deleted\n")
	run("add", ".")
	run("commit", "-qm", "initial")
	write("both", "index\n"+middle+"staged end\n")
	write("extra", "staged\n")
	run("add", ".")
	write("both", "disk\n"+middle+"work end\n")
	write("new file", "new\r\nlast")
	must(t, os.Remove(filepath.Join(root, "gone")))

	a := historyApp(t, root)
	defer a.closeReview()
	a.w, a.h, a.Width = 900, 500, 260
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.open("both")
	a.typed("draft")
	d := a.doc()
	caret := d.main()
	a.toggleGitView()
	click := func(x, y int) {
		a.mouse(event{kind: evDown, button: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	}
	page := func(title string, count int) *commitOverview {
		t.Helper()
		o := a.overview()
		if o == nil || a.overviewName() != title || !a.overviewSelected() || a.doc() != nil || a.compactReview() {
			t.Fatalf("expected %s, got %q", title, a.overviewName())
		}
		deadline := time.Now().Add(5 * time.Second)
		for o.busy() && time.Now().Before(deadline) {
			a.pollOverview(o)
			time.Sleep(time.Millisecond)
		}
		if o.busy() || o.note != "" || len(o.files) != count {
			t.Fatalf("%s: %d files, %s", title, len(o.files), o.note)
		}
		a.overviewList()
		return o
	}
	work, staged := a.sidebarPanes()
	click(48, work.header+5)
	o := page("Changes (Unstaged)", 3)
	if o.files[0].name != "both" || o.files[0].lines[1].text != "index" || o.files[0].lines[2].text != "disk" || o.files[0].added != 2 || o.files[1].kind != gitDeleted || o.files[2].kind != gitUntracked || o.files[2].lines[1].text != "new" || o.added != 4 || o.removed != 3 {
		t.Fatal("wrong unstaged hunks", o.files)
	}
	click(a.Width-17, work.header+5)
	work, staged = a.sidebarPanes()
	if work.count != 0 || a.overview() != o || staged.count != 2 {
		t.Fatal("folding changed the preview")
	}
	click(a.Width-44, staged.header+5)
	o = page("Changes (Staged)", 2)
	if o.files[0].lines[1].text != "base" || o.files[0].lines[2].text != "index" || o.files[1].name != "extra" || o.added != 3 || o.removed != 2 {
		t.Fatal("wrong staged hunks", o.files)
	}
	if w, s := a.sidebarPanes(); w.count != 0 || s.count != 2 {
		t.Fatal("opening the overview changed a fold")
	}
	a.openOverview(o, overviewRow{file: 0, line: len(o.files[0].lines) - 1})
	waitReview(t, a)
	if a.revision == nil || !a.review.item.staged || a.review.item.name != "both" || a.revision.draft.main().Head != a.revision.draft.root.start(15) {
		t.Fatal("did not open the staged change at its line")
	}
	click(12, work.header+5)
	page("Changes (Unstaged)", 3)
	if w, _ := a.sidebarPanes(); w.count != 0 {
		t.Fatal("opening a folded section expanded it")
	}
	a.closePreview()
	if a.doc() != d || d.main() != caret || !d.dirty() || a.gitView == nil {
		t.Fatal("preview displaced the draft or sidebar")
	}
	click(75, work.header+5)
	o = page("Changes (Unstaged)", 3)
	a.openOverview(o, overviewRow{file: 2, line: 2})
	if a.activeName() != "new file" || a.doc() == nil || a.doc().main().Head != a.doc().root.start(1) {
		t.Fatal("did not open the untracked file at its line")
	}
}

func TestChangesOverviewSubfolder(t *testing.T) {
	root, run := gitFixture(t)
	sub := filepath.Join(root, "sub")
	must(t, os.Mkdir(sub, 0755))
	write := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
	write("outside", "outside\n")
	write("sub/inside", "inside\n")
	run("add", ".")
	write("outside", "other\n")
	write("sub/inside", "edit\n")
	write("sub/binary", "a\x00b")
	write("sub/empty", "")
	ctx := context.Background()
	g := readGitStatus(ctx, sub, gitStatus{})
	files, err := g.changesOverview(ctx, sub, true)
	must(t, err)
	if len(files) != 2 || files[0].name != "outside" || files[1].name != filepath.Join("sub", "inside") {
		t.Fatal("expected entire staged index before first commit", files)
	}
	files, err = g.changesOverview(ctx, sub, false)
	must(t, err)
	if len(files) != 3 || files[0].info != "Binary file" || files[1].info != "Empty file" || files[2].name != "inside" {
		t.Fatal("expected only project files", files)
	}
}

func TestChangesOverviewRefresh(t *testing.T) {
	root, run := gitFixture(t)
	path := filepath.Join(root, "change")
	must(t, os.WriteFile(path, []byte("first\n"), 0644))
	a := historyApp(t, root)
	defer a.closeReview()
	a.toggleGitView()
	a.openReview(a.entries[0])
	refresh := func() {
		t.Helper()
		a.git.requested = true
		deadline := time.Now().Add(5 * time.Second)
		for a.git.requested || a.git.result != nil || a.review.busy() {
			a.pollGit(time.Now())
			a.pollOverview(a.overview())
			if time.Now().After(deadline) {
				t.Fatal("timed out refreshing changes")
			}
			time.Sleep(time.Millisecond)
		}
	}
	must(t, os.WriteFile(path, []byte("another edit\n"), 0644))
	refresh()
	if o := a.overview(); o == nil || len(o.files) != 1 || o.files[0].lines[1].text != "another edit" {
		t.Fatal("refresh missed new content at the same path", o)
	}
	run("add", "change")
	refresh()
	if o := a.overview(); o == nil || len(o.files) != 0 || o.note != "No changes" {
		t.Fatal("expected an empty overview after staging", o)
	}
}
