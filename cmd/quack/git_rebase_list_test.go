package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func rebaseApp(t *testing.T) (*app, func(...string), func(...string) string) {
	t.Helper()
	root, run, git := rebaseFixture(t)
	a := historyApp(t, root)
	a.Width, a.h = 380, 700
	a.palette = &themes[0]
	a.files.glyphs = a.ui.glyphs // enough to wrap messages
	a.ui.glyphs['·'] = a.ui.glyphs['.']
	return a, run, git
}

func (e *rebaseList) lines() (list []string) {
	for _, r := range e.rows {
		list = append(list, r.action+" "+r.subject())
	}
	return list
}

func wantRebase(t *testing.T, a *app, selected int, lines ...string) {
	t.Helper()
	if a.rebase == nil {
		t.Fatal("no list:", a.notice)
	}
	if got := a.rebase.lines(); !slices.Equal(got, lines) || a.rebase.selected != selected {
		t.Fatalf("got %q at %d, want %q at %d", got, a.rebase.selected, lines, selected)
	}
	a.rebaseLayout()
}

func rowY(a *app, i int) int {
	s := a.rebaseLayout().list
	return s.origin() + i*s.stride + s.stride/2
}

func TestSyncRebaseListKeys(t *testing.T) {
	a, _, git := rebaseApp(t)
	a.rebaseFrom(snapshotFor(t, a.root), git("rev-parse", "HEAD~2"))
	waitSync(t, a)
	wantRebase(t, a, 0, "pick two", "pick three", "pick four")
	if !a.rebaseShown() || a.focus != rebaseFocus || a.graphPanelShown() {
		t.Fatal("the list should fill the sidebar", a.focus)
	}
	if _, err := a.rebaseSteps(); err != errNothingToRebase {
		t.Fatal(err)
	}
	press(a, "S", 0)
	if _, err := a.rebaseSteps(); err == nil || !strings.Contains(err.Error(), "No earlier commit") {
		t.Fatal(err)
	}
	press(a, "Down", alt)
	wantRebase(t, a, 1, "pick three", "squash two", "pick four")
	if got := a.rebase.field.text; got != "three\n\n#three in the body\n\ntwo\n\n#two in the body" {
		t.Fatalf("%q", got)
	}
	press(a, "Down", 0)
	if a.rebase.text != nil || a.inspection() == nil || a.inspection().ref.ID != git("rev-parse", "HEAD") || a.focus != rebaseFocus {
		t.Fatal("expected the commit without a message", a.focus)
	}
	press(a, "D", 0)
	press(a, "Up", 0)
	press(a, "Tab", 0)
	if a.focus != rebaseMessage {
		t.Fatal(a.focus)
	}
	a.rebase.field.selectAll()
	a.regularText("Two and three\n#12 stays")
	// Edited text stays when the group changes, and gets what is new.
	press(a, "Escape", 0)
	press(a, "Down", 0)
	press(a, "S", 0)
	if got := a.rebase.field.text; got != "Two and three\n#12 stays\n\nfour\n\n#four in the body" {
		t.Fatalf("%q", got)
	}
	press(a, "D", 0)
	press(a, "Up", 0)
	a.rebaseLayout()
	press(a, "Return", ctrl)
	waitSync(t, a)
	if a.rebase != nil {
		t.Fatal("still open:", a.notice)
	}
	if got := git("log", "-2", "--format=%B"); got != "Two and three\n#12 stays\n\none\n\n#one in the body" {
		t.Fatalf("%q", got)
	}
}

func TestSyncRebaseListMouse(t *testing.T) {
	a, _, git := rebaseApp(t)
	a.rebaseFrom(snapshotFor(t, a.root), git("rev-list", "--max-parents=0", "HEAD"))
	waitSync(t, a)
	wantRebase(t, a, 0, "pick root", "pick one", "pick two", "pick three", "pick four")
	x := a.rebaseActionWidth() + 20
	a.mouse(event{kind: evDown, button: 1, x: x, y: rowY(a, 3)})
	a.mouse(event{kind: evMouse, x: x, y: rowY(a, 2)})
	a.mouse(event{kind: evMouse, x: x, y: rowY(a, 1)})
	a.mouse(event{kind: evUp, button: 1, x: x, y: rowY(a, 1)})
	wantRebase(t, a, 1, "pick root", "pick three", "pick one", "pick two", "pick four")
	if a.drag != "" || a.inspection() == nil {
		t.Fatal(a.drag)
	}
	clickAt(a, 20, rowY(a, 4))
	if a.treeMenu == nil || len(a.treeMenu.actions) != len(rebaseActions) {
		t.Fatal("expected the actions")
	}
	a.chooseTreeAction(1)
	wantRebase(t, a, 4, "pick root", "pick three", "pick one", "pick two", "reword four")
	if a.focus != rebaseMessage || a.rebase.field.text != "four\n\n#four in the body" {
		t.Fatal(a.focus, a.rebase.field.text)
	}
	l := a.rebaseLayout()
	if f := l.message.frame; l.list.top()+l.list.height > f.y || f.y+f.h > l.start.y {
		t.Fatal("the message overlaps", l.list, f, l.start)
	}
	a.rebase.field.set("")
	clickAt(a, l.start.x+5, l.start.y+5)
	if a.syncUI.busy != nil || !strings.HasPrefix(a.notice, "Write a message") {
		t.Fatal(a.notice)
	}
	a.rebase.field.set("4")
	clickAt(a, l.start.x+5, l.start.y+5)
	waitSync(t, a)
	if got := strings.Join(strings.Fields(git("log", "--format=%s")), " "); got != "4 two one three root" || a.rebase != nil {
		t.Fatal(got, a.notice)
	}
}

func TestSyncRebaseListCancel(t *testing.T) {
	a, _, git := rebaseApp(t)
	head := git("rev-parse", "HEAD")
	open := func() {
		t.Helper()
		a.rebaseFrom(snapshotFor(t, a.root), git("rev-parse", "HEAD~1"))
		waitSync(t, a)
		wantRebase(t, a, 0, "pick three", "pick four")
	}
	open()
	press(a, "Down", 0)
	press(a, "Escape", 0)
	if a.rebase != nil || a.picker != nil || a.inspection() != nil {
		t.Fatal("an unchanged list closes at once")
	}
	open()
	press(a, "D", 0)
	press(a, "Escape", 0)
	pickMenu(t, a, "Cancel")
	wantRebase(t, a, 0, "drop three", "pick four")
	a.rebaseFrom(snapshotFor(t, a.root), head)
	waitSync(t, a)
	wantRebase(t, a, 0, "drop three", "pick four")
	l := a.rebaseLayout()
	clickAt(a, l.cancel.x+5, l.cancel.y+5)
	pickMenu(t, a, "Discard")
	if a.rebase != nil || git("rev-parse", "HEAD") != head {
		t.Fatal("expected the list to close")
	}
}

// Local changes that are in the way get the same offer as for Pull.
func TestSyncRebaseListKeepsLocalWork(t *testing.T) {
	a, _, git := rebaseApp(t)
	must(t, os.WriteFile(filepath.Join(a.root, "four"), []byte("four\nmine\n"), 0644))
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	a.rebaseRecent(snapshotFor(t, a.root))
	waitSync(t, a)
	wantRebase(t, a, 0, "pick one", "pick two", "pick three", "pick four")
	press(a, "D", 0)
	a.startRebase()
	waitSync(t, a)
	if a.picker == nil || a.rebase == nil {
		t.Fatal("expected a choice", a.notice)
	}
	pickMenu(t, a, "Stash & Rebase")
	if got, _ := os.ReadFile(filepath.Join(a.root, "four")); string(got) != "four\nmine\n" || a.rebase != nil {
		t.Fatalf("%q %s", got, a.notice)
	}
	if got := strings.Join(strings.Fields(git("log", "--format=%s")), " "); got != "four three two root" {
		t.Fatal(got)
	}
}

func TestSyncRebaseListOntoBranch(t *testing.T) {
	a, run, git := mergeApp(t, true)
	a.files.glyphs = a.ui.glyphs
	run("switch", "-q", "topic")
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	s := snapshotFor(t, a.root)
	a.rebaseSince(s, branchGoal("rebase", s, "refs/heads/test/main"))
	waitSync(t, a)
	if a.rebase == nil || len(a.rebase.rows) != 2 || a.rebase.name != "test/main" {
		t.Fatal(a.notice)
	}
	press(a, "Down", 0)
	press(a, "D", 0) // the one that conflicts
	a.startRebase()
	waitSync(t, a)
	if a.rebase != nil || git("rev-parse", "HEAD~1") != git("rev-parse", "test/main") {
		t.Fatal(a.notice)
	}
}

// A narrow and short sidebar still has room for a row and the buttons.
func TestSyncRebaseListFits(t *testing.T) {
	a, _, _ := rebaseApp(t)
	a.rebaseRecent(snapshotFor(t, a.root))
	waitSync(t, a)
	a.setRebase("reword")
	for _, size := range [][2]int{{150, 300}, {220, 420}, {900, 1200}} {
		a.Width, a.h = size[0], size[1]
		a.rebaseLayout()
		l := a.rebaseLayout()
		if l.list.height < l.list.stride || l.start.w <= 0 || l.cancel.x+l.cancel.w >= a.Width || l.message.visible < 1 {
			t.Fatal(size, l)
		}
	}
	a.rebase.rows[0].published = true
	if n := a.rebase.published(); n != 1 {
		t.Fatal(n)
	}
}

// Skipping a commit that is only stopped for editing would lose the edits.
func TestSyncEditStopHasNoSkip(t *testing.T) {
	a, _, _ := rebaseApp(t)
	s := snapshotFor(t, a.root)
	runRebase(t, s, rebaseGoal(t, s, s.Pull.ID, "pick one", "edit two", "pick three", "pick four"))
	a.recoverMenu(snapshotFor(t, a.root))
	if names := menuNames(a); !slices.Contains(names, "Continue Rebase") || slices.Contains(names, "Skip This Commit") {
		t.Fatal(names)
	}
	// Git marks a conflict in a squash the same way.
	a, run, git := rebaseApp(t)
	for _, text := range []string{"five", "six", "seven"} {
		write(t, a, "a", text+"\n")
		run("commit", "-qam", text)
	}
	s = snapshotFor(t, a.root)
	runRebase(t, s, rebaseGoal(t, s, git("rev-parse", "HEAD~3"), "pick five", "squash seven", "squash six"))
	a.recoverMenu(snapshotFor(t, a.root))
	if names := menuNames(a); !slices.Contains(names, "Skip This Commit") {
		t.Fatal(names)
	}
}

// Closing the window stops Git, but the typed messages are still needed.
func TestSyncRebaseRecordAfterClose(t *testing.T) {
	a, _, _ := rebaseApp(t)
	s := snapshotFor(t, a.root)
	r := runRebase(t, s, rebaseGoal(t, s, s.Pull.ID, "pick one", "edit two", "pick three", "reword four:Last"))
	r.Phase = "integrating"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := recordOutcome(ctx, s, r, ctx.Err()); err == nil || r.Phase != "conflicts" {
		t.Fatal(err, r.Phase)
	}
}
