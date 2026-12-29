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
		if o == nil || a.current().title() != title || !a.overviewSelected() || a.doc() != nil || a.compactReview() {
			t.Fatalf("expected %s, got %q", title, a.current().title())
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
	must(t, os.WriteFile(path, []byte("another edit\n"), 0644))
	a.git.requested = true
	waitStageOverview(t, a)
	if o := a.overview(); o == nil || len(o.files) != 1 || o.files[0].lines[1].text != "another edit" {
		t.Fatal("refresh missed new content at the same path", o)
	}
	run("add", "change")
	a.git.requested = true
	waitStageOverview(t, a)
	if o := a.overview(); o == nil || len(o.files) != 0 || o.note != "No changes" {
		t.Fatal("expected an empty overview after staging", o)
	}
}

func waitStageOverview(t *testing.T, a *app) *commitOverview {
	t.Helper()
	waitGitAction(t, a)
	deadline := time.Now().Add(5 * time.Second)
	for a.git.requested || a.git.result != nil || a.review.busy() {
		a.pollGit(time.Now())
		a.pollOverview(a.overview())
		if time.Now().After(deadline) {
			t.Fatal("overview did not refresh", a.notice)
		}
		time.Sleep(time.Millisecond)
	}
	o := a.overview()
	if o == nil || a.review == nil || o.note != "" && o.note != "No changes" {
		t.Fatal("lost the changes page", o, a.notice)
	}
	return o
}

func TestChangesOverviewStageButtons(t *testing.T) {
	root, run := gitFixture(t)
	path := filepath.Join(root, "mix")
	write := func(text string) { must(t, os.WriteFile(path, []byte(text), 0644)) }
	first := "a\r\nkeep\r\nb\r\n"
	changed := "A\r\nextra\r\nkeep\r\nB\r\n"
	middle := strings.Repeat("same\r\n", 12)
	tail := strings.Repeat("w", overviewText+20) + "last"
	base := first + middle + "end"
	work := changed + middle + tail
	write(base)
	run("add", ".")
	run("commit", "-qm", "base")
	write(work)
	a := historyApp(t, root)
	defer a.closeReview()
	a.w, a.h, a.Width = 970, 850, 245
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.open("mix")
	d := a.doc()
	a.typed("draft")
	draft := d.root
	a.toggleGitView()
	open := func(staged bool) {
		a.openReview(entry{dir: true, staged: staged})
		waitStageOverview(t, a)
	}
	// Click the actual heading, counting @@ groups from one. Zero is the file.
	click := func(which int, label string) {
		t.Helper()
		o := a.overview()
		s := a.overviewList()
		if len(o.files) != 1 {
			t.Fatal(label, o.files, a.notice)
		}
		f := &o.files[0]
		line, y, h := overviewHead, s.top(), s.stride+a.overviewRise()
		if which > 0 {
			for i, r := range o.rows {
				if r.line >= 0 && f.lines[r.line].sign == '@' {
					which--
					if which == 0 {
						line, y, h = r.line, s.origin()+i*s.stride, s.stride
						break
					}
				}
			}
		}
		b, action := a.overviewStageButton(f, line, y, h)
		if which != 0 || b.w == 0 || action.label != label {
			t.Fatal("wrong button", action, b, which, label)
		}
		e := event{kind: evDown, x: b.x + b.w/2, y: b.y + b.h/2, button: 1, clicks: 1}
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
		if a.gitJob == nil {
			t.Fatalf("%s didn't start: %s (%s)", label, a.notice, a.dialog)
		}
		waitStageOverview(t, a)
	}
	open(false)
	click(2, "Stage Hunk")
	gitText(t, root, ":mix", first+middle+tail)
	click(1, "Stage Hunk")
	gitText(t, root, ":mix", work)
	open(true)
	click(1, "Unstage Hunk")
	gitText(t, root, ":mix", first+middle+tail)
	click(0, "Unstage File")
	gitText(t, root, ":mix", base)
	if data, err := os.ReadFile(path); err != nil || string(data) != work || d.root != draft || !d.dirty() {
		t.Fatal("hunk actions changed the working file or draft")
	}
	// The file action keeps the usual save prompt.
	open(false)
	s := a.overviewList()
	b, _ := a.overviewStageButton(&a.overview().files[0], overviewHead, s.top(), s.stride+a.overviewRise())
	e := event{kind: evDown, button: 1, x: b.x + 3, y: b.y + 4, clicks: 2}
	a.mouse(e)
	if a.gitJob != nil || a.pendingStage != nil {
		t.Fatal("double click staged another file")
	}
	e.clicks = 1
	a.mouse(e)
	if a.dialog != "stage" {
		t.Fatal("did not confirm saving the draft")
	}
	a.confirmStage(false)
	gitText(t, root, ":mix", base)
	// Changing text at identical line numbers invalidates the displayed patch.
	write(strings.Replace(work, "extra", "other", 1))
	click(1, "Stage Hunk")
	gitText(t, root, ":mix", base)
	if a.notice != errChangeMoved.Error() {
		t.Fatal("missing stale patch message", a.notice)
	}
}

func TestChangesOverviewStageNewAndDeleted(t *testing.T) {
	root, run := gitFixture(t)
	gone := filepath.Join(root, "gone")
	must(t, os.WriteFile(gone, []byte("old\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "base")
	must(t, os.Remove(gone))
	must(t, os.WriteFile(filepath.Join(root, "new"), []byte("new\n"), 0644))
	must(t, os.WriteFile(filepath.Join(root, "binary"), []byte("zero\x00"), 0644))
	a := historyApp(t, root)
	defer a.closeReview()
	a.toggleGitView()
	for _, staged := range []bool{false, true} {
		a.openReview(entry{dir: true, staged: staged})
		o := waitStageOverview(t, a)
		if len(o.files) != 3 || o.files[0].name != "binary" {
			t.Fatal("missing files", o.files)
		}
		a.foldOverview(o, 0)
		for _, name := range []string{"gone", "new", "binary"} {
			o := waitStageOverview(t, a)
			for i := range o.files {
				f := &o.files[i]
				if f.name != name {
					continue
				}
				line := 0
				if name == "binary" {
					if !f.folded {
						t.Fatal("refresh unfolded the other file")
					}
					line = overviewHead
				}
				a.stageOverview(f, line)
				break
			}
			if a.gitJob == nil {
				t.Fatal("action unavailable", name, staged, a.notice)
			}
			waitStageOverview(t, a)
			if _, ok := a.git.staged[name]; ok == staged {
				t.Fatal(name, staged, a.notice)
			}
		}
		if a.overview().note != "No changes" {
			t.Fatal("expected an empty section")
		}
	}
	gitText(t, root, ":gone", "old\n")
}

func TestChangesOverviewPinnedHunk(t *testing.T) {
	root, run := gitFixture(t)
	base := strings.Repeat("before\n", 50)
	work := strings.Repeat("after\n", 50)
	gap := "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n"
	write := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
	write("a", base+gap+base)
	write("b", base)
	run("add", ".")
	run("commit", "-qm", "base")
	write("a", work+gap+work)
	write("b", work)
	a := historyApp(t, root)
	defer a.closeReview()
	a.w, a.h, a.Width = 900, 500, 260
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.toggleGitView()
	for _, staged := range []bool{false, true} {
		a.openReview(entry{dir: true, staged: staged})
		waitStageOverview(t, a)
		o, s := a.overview(), a.overviewList()
		top := s.top() + s.pad + s.stride
		if !staged {
			if len(o.hunks) != 3 {
				t.Fatal(o.hunks)
			}
			// The incoming heading pushes half the previous one behind the file.
			o.row = position(o.hunks[1]) - 1.5
			for y, want := range map[int]overviewRow{
				top - 1: o.rows[0], top: o.rows[o.hunks[0]], top + s.stride - 1: o.rows[o.hunks[1]],
			} {
				if r, ok := a.overviewAt(500, y); !ok || r != want {
					t.Fatal(y, r, want)
				}
			}
			o.row = position(o.heads[1] - 2)
			if r, ok := a.overviewAt(500, top); !ok || r.line != overviewGap {
				t.Fatal("hunk crossed file boundary", r)
			}
		}
		// Stage only the second hunk, then unstage it from its pinned button.
		i := o.hunks[len(o.hunks)-1]
		if !staged {
			i = o.hunks[1]
		}
		o.row = position(i) + 12.5
		a.codeView()
		r := o.rows[i]
		b, _ := a.overviewStageButton(&o.files[r.file], r.line, top, s.stride)
		e := event{kind: evDown, button: 1, clicks: 1, x: b.x + b.w/2, y: b.y + 1}
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
		if a.gitJob == nil {
			t.Fatal("pinned button missed", staged)
		}
		waitStageOverview(t, a)
		if staged {
			gitText(t, root, ":a", base+gap+base)
		} else {
			gitText(t, root, ":a", base+gap+work)
		}
	}
}

func TestChangesOverviewTabs(t *testing.T) {
	root, run := gitFixture(t)
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(root, "both"), []byte(strings.Repeat(text+"\n", 50)), 0644))
	}
	write("base")
	run("add", ".")
	run("commit", "-qm", "base")
	write("index")
	run("add", ".")
	write("disk")
	a := historyApp(t, root)
	t.Cleanup(a.closeReview)
	a.session.capture = a.captureWorld
	a.w, a.h, a.Width = 1100, 500, 260
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.toggleGitView()
	const space = 700
	a.layoutGuest(space)
	click := func(x, y, n int) {
		a.mouse(event{kind: evDown, button: 1, x: x, y: y, clicks: n})
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
	}
	section := func(staged bool, clicks int) {
		t.Helper()
		w, s := a.sidebarPanes()
		if staged {
			w = s
		}
		click(60, w.header+5, clicks)
		waitStageOverview(t, a)
		if !a.showingKept() || a.review.item.staged != staged {
			t.Fatal("wrong section", staged)
		}
		a.layoutGuest(space)
	}
	section(false, 1)
	start := a.tabRow.last
	a.animateTabs(start.Add(tabResizeTime / 2))
	a.layoutGuest(space)
	if len(a.tabs) != 1 || a.tabs[0].w <= tabOverlap || a.tabs[0].w >= a.tabRow.titles[0].w {
		t.Fatal("first preview didn't grow", a.tabs)
	}
	a.animateTabs(start.Add(tabResizeTime))
	a.layoutGuest(space)
	section(true, 1)
	if len(a.Tabs) != 1 || !a.current().Preview || a.tabRow.transition != nil {
		t.Fatal("expected an immediate preview swap")
	}
	a.overview().row = 12
	a = reopenWorld(t, a)
	if len(a.Tabs) != 1 || !a.current().Preview || !a.showingKept() || !a.review.item.staged || a.overview().row != 12 {
		t.Fatal("lost staged preview")
	}
	a.w, a.h = 1100, 500
	overviewGlyphs(a)
	section(false, 1)
	section(false, 2)
	if a.current().Preview {
		t.Fatal("header double click did not keep unstaged")
	}
	a.overview().row = 9
	section(true, 1)
	a.animateTabs(a.tabRow.last.Add(tabResizeTime))
	a.layoutGuest(space)
	if len(a.tabs) != 2 || !a.current().Preview {
		t.Fatal("missing staged preview", a.tabs)
	}
	b := a.tabs[1]
	click(b.x+50, b.y+b.h/2, 1)
	click(b.x+50, b.y+b.h/2, 2)
	if a.current().Preview {
		t.Fatal("tab double click did not keep staged")
	}
	a.overview().row = 17
	a = reopenWorld(t, a)
	if len(a.Tabs) != 2 || a.Tabs[0].Preview || a.Tabs[1].Preview || !a.showingKept() || !a.review.item.staged || a.overview().row != 17 {
		t.Fatal("lost kept tabs")
	}
	section(false, 1)
	if len(a.Tabs) != 2 || a.Active != 0 || a.overview().row != 9 || a.overview().files[0].lines[1].text != "index" {
		t.Fatal("did not return to unstaged")
	}
	a.switchTab(1)
	if o := waitStageOverview(t, a); o.row != 17 || o.files[0].lines[1].text != "base" {
		t.Fatal("did not return to staged")
	}
	a.toggleHistory()
	waitHistory(t, a)
	a.restoreKept()
	a.chooseHistory(historyIndex(t, a, "base"), -1, false)
	waitHistory(t, a)
	if a.review != nil || a.overview() != a.inspection().overview || len(a.Tabs) != 2 {
		t.Fatal("changes tab covered the commit preview")
	}
	a.leaveInspection()
	if !a.showingKept() || !a.review.item.staged {
		t.Fatal("lost staged tab after leaving commit")
	}
}
