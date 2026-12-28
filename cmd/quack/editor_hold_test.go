package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestEditorHold(t *testing.T) {
	root, _ := syncFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("changed\n"), 0644))
	a := historyApp(t, root)
	a.w, a.h, a.Width = 1100, 600, 320
	prepareStatusPainter(a)
	a.prefs.Minimap = false // see TestEditorHoldMinimap
	a.toggleGitView()
	t.Cleanup(func() { a.closeReview() })

	mark := quad{x: 400, y: 200, w: 1, h: 1, u: -1, color: 0x123456}
	caret := quad{x: 400, y: 200, w: 1, h: 1, u: -3}
	shown := func() {
		a.list = append(a.list[:0], quad{}, mark, caret, quad{})
		a.hold.start, a.hold.end, a.hold.frame = 1, 3, a.heldFrame()
		a.list = a.list[:0] // as flush leaves it
	}
	check := func(name string, want bool) {
		t.Helper()
		held := a.heldEditor()
		if want != slices.Equal(held, []quad{mark}) || !want && len(held) > 0 {
			t.Fatalf("%s: held %v, want %v", name, held, want)
		}
		if want {
			// A second frame during the same load repeats the first.
			a.drawEditor(held)
			a.list = a.list[:0]
			if again := a.heldEditor(); !slices.Equal(again, []quad{mark}) {
				t.Fatalf("%s: lost the held frame: %v", name, again)
			}
		}
	}

	shown()
	check("idle", false)

	// A changed file waits for its comparison instead of showing plain text.
	a.open("a")
	shown()
	a.pollDiff(time.Now())
	at := a.hold.at
	a.pollGitProgress(at.Add(-time.Millisecond))
	if a.nextGitProgress != at {
		t.Fatal("the deadline does not wake the window")
	}
	check("working", true)
	a.paint = false
	a.pollGitProgress(at)
	check("working at the deadline", false)
	if !a.paint {
		t.Fatal("the deadline did not repaint")
	}
	waitDiff(t, a)
	if a.revision == nil {
		t.Fatal("no working comparison")
	}

	a.git.staged = map[string]stagedFile{"a": {kind: gitAdded}}
	a.openReview(entry{name: "a", staged: true})
	shown()
	check("staged", true)
	a.pollGitProgress(a.review.labelAt)
	shown()
	check("staged at the deadline", false)

	// Moved glyphs or a new layout make the old frame unusable.
	a.openReview(entry{name: "a", staged: true})
	shown()
	before := a.hold.frame
	a.atlas++
	if before == a.heldFrame() {
		t.Fatal("atlas reset kept the old frame")
	}
	a.atlas--
	a.Width++
	if before == a.heldFrame() {
		t.Fatal("resize kept the old frame")
	}
}

// Opening a file waits for its overview, with and without word wrap.
func TestEditorHoldMinimap(t *testing.T) {
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		root, run := syncFixture(t)
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte("changed\n"), 0644))
		a := historyApp(t, root)
		a.w, a.h, a.Width = 1500, 600, 320
		prepareStatusPainter(a)
		a.prefs.Minimap, a.prefs.MinimapWidth, a.prefs.WordWrap = true, 100, wrap
		t.Cleanup(func() { a.closeReview(); a.minimap.stop() })

		finish := func(name string) {
			t.Helper()
			// Leave the deadline alone so only a finished overview ends this.
			for end := time.Now().Add(5 * time.Second); a.editorHeld(); time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("wrap %v, %s: the overview never arrived", wrap, name)
				}
				a.paint = false
				a.pollReview()
				a.pollDiff(time.Now())
				a.pollMinimap(time.Now())
			}
			if !a.mapReady() || !a.paint {
				t.Fatalf("wrap %v, %s: revealed without its overview", wrap, name)
			}
			a.pollGitProgress(time.Now())
			if !a.hold.at.IsZero() || !a.hold.mapAt.IsZero() {
				t.Fatalf("wrap %v, %s: still waiting after the load", wrap, name)
			}
		}
		a.open("a")
		if a.mapWidth() == 0 || !a.editorHeld() {
			t.Fatalf("wrap %v: did not wait for the overview", wrap)
		}
		finish("file")

		// A slow overview gives up at the deadline.
		a.minimap.stop()
		a.minimap = minimap{}
		at := time.Now()
		a.hold.wait(at)
		a.pollGitProgress(at.Add(mapHoldDelay - time.Millisecond))
		if !a.editorHeld() || a.nextGitProgress != at.Add(mapHoldDelay) {
			t.Fatalf("wrap %v: the overview lost its extra time", wrap)
		}
		a.paint = false
		a.pollGitProgress(at.Add(mapHoldDelay))
		if a.editorHeld() || !a.paint {
			t.Fatalf("wrap %v: waited past the deadline", wrap)
		}

		// The texture on screen stays until the comparison is ready.
		a.toggleGitView()
		a.open("a")
		if a.pollMinimap(time.Now()); a.minimap.doc != nil {
			t.Fatalf("wrap %v: replaced the overview of held content", wrap)
		}
		finish("comparison")
		if a.revision == nil {
			t.Fatal("no working comparison")
		}

		run("add", "a")
		a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
		a.openReview(entry{name: "a", staged: true})
		finish("staged")
		if a.revision == nil {
			t.Fatal("no staged comparison")
		}
	}
}

// Going between comparisons must not flick the wrap button off and on.
func TestEditorHoldStatus(t *testing.T) {
	root, run := syncFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("changed\n"), 0644))
	run("add", "a")
	a := historyApp(t, root)
	a.w, a.h, a.Width = 1500, 600, 320
	prepareStatusPainter(a)
	a.code.glyphs, a.caption.glyphs = a.small.glyphs, a.small.glyphs
	a.small.glyphs['→'] = a.small.glyphs['-']
	for i := range a.icons {
		a.icons[i] = box{x: i, w: 20, h: 20}
	}
	a.prefs.Minimap, a.prefs.WordWrap = false, wrapOff
	a.toggleGitView()
	t.Cleanup(func() { a.closeReview() })
	e := entry{name: "a", staged: true}
	a.openReview(e)
	if a.review.loading == nil || !a.wrapEnabled(a.wrapPath()) {
		t.Fatal("wrap is off while the comparison loads")
	}
	waitReview(t, a)
	if a.revision == nil || !a.wrapEnabled(a.wrapPath()) {
		t.Fatal("wrap is off in the comparison")
	}

	// The status bar is part of the held frame.
	a.list = a.list[:0]
	a.drawEditor(nil)
	bar := func(list []quad) (n int) {
		for _, q := range list {
			if q.u != -3 && int(q.y) >= a.h-statusHeight {
				n++
			}
		}
		return n
	}
	want := bar(a.list)
	a.list = a.list[:0]
	a.openReview(e)
	held := a.heldEditor()
	a.drawEditor(held)
	if want == 0 || bar(a.list) != want || len(a.list) != len(held) {
		t.Fatalf("status bar was redrawn: %d quads, want %d", bar(a.list), want)
	}
}

// The message, file list and tab of a commit stay until the next one is read.
func TestEditorHoldCommit(t *testing.T) {
	root, run := syncFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("changed\n"), 0644))
	run("add", "a")
	run("commit", "-m", "second")
	a := historyApp(t, root)
	a.w, a.h, a.Width = 1100, 600, 320
	prepareStatusPainter(a)
	a.prefs.Minimap = false
	a.toggleHistory()
	waitHistory(t, a)

	side := quad{x: 20, y: 100, w: 1, h: 1, u: -1, color: 0x123456}
	page := quad{x: 400, y: 200, w: 1, h: 1, u: -1, color: 0x654321}
	caret := quad{x: 20, y: 20, w: 1, h: 1, u: -3}
	shown := func() {
		a.list = append(a.list[:0], quad{}, caret, side, page, quad{})
		a.hold.chrome, a.hold.start, a.hold.end, a.hold.frame = 1, 3, 4, a.heldFrame()
		a.list = a.list[:0] // as flush leaves it
	}
	shown()
	if a.heldChrome() != nil {
		t.Fatal("held an idle sidebar")
	}
	// From the list, then from one commit to another.
	for _, subject := range []string{"second", "first"} {
		if subject == "second" {
			a.chooseHistory(0, -1, false)
		} else {
			a.inspectCommit(a.history.rows[len(a.history.rows)-1].id, 0, "", 0)
		}
		shown()
		for frame := 0; frame < 2; frame++ { // a second frame during the load repeats the first
			chrome, held := a.heldChrome(), a.heldEditor()
			if !slices.Equal(chrome, []quad{side}) || !slices.Equal(held, []quad{page}) {
				t.Fatalf("%s: held %v and %v", subject, chrome, held)
			}
			a.drawChrome(chrome)
			a.drawEditor(held)
			a.list = a.list[:0]
		}
		at := a.inspection().labelAt
		a.pollGitProgress(at.Add(-time.Millisecond))
		if a.heldChrome() == nil {
			t.Fatal("gave up before the deadline")
		}
		if subject == "first" {
			a.pollGitProgress(at)
			if a.heldChrome() != nil {
				t.Fatal("held past the deadline")
			}
		}
		waitHistory(t, a)
		if a.heldChrome() != nil || a.inspection().message == "" || a.overview() == nil {
			t.Fatal("the loaded commit is not shown")
		}
	}
}

// The window sleeps between events. Every way of opening a file has to
// finish its overview without waiting for one, such as the mouse release.
func TestMinimapWithoutInput(t *testing.T) {
	root, run := syncFixture(t)
	write := func(text string) {
		for _, name := range []string{"a", "z"} {
			must(t, os.WriteFile(filepath.Join(root, name), []byte(name+text), 0644))
		}
	}
	write("one\n")
	run("add", "a", "z")
	run("commit", "-m", "both files")
	write("staged\n")
	run("add", "a", "z")
	write("changed\n")
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		for _, width := range []int{900, 1000, 1100, 1300, 1500, 2000} {
			a := historyApp(t, root)
			a.w, a.h, a.Width = width, 600, 260
			prepareStatusPainter(a)
			for _, f := range []*face{&a.code, &a.caption, &a.heading, &a.ui, &a.strong} {
				f.glyphs = a.small.glyphs
			}
			a.logos[iconProjectDuck] = [2]box{{w: 1, h: 1}, {w: 1, h: 1}}
			a.small.glyphs['→'] = a.small.glyphs['-']
			for i := range a.icons {
				a.icons[i] = box{x: i, w: 20, h: 20}
			}
			a.prefs.Minimap, a.prefs.MinimapWidth, a.prefs.WordWrap = true, 100, wrap
			a.prefs.EnableLSP, a.prefs.GitAvatars = false, avatarOff
			t.Cleanup(func() { a.closeReview(); a.minimap.stop() })
			// Like runProject, but input never arrives.
			settle := func(name string) {
				t.Helper()
				a.paint = true
				began := time.Now()
				for end := time.Now().Add(5 * time.Second); ; {
					now := time.Now()
					a.pollHistory()
					a.pollReview()
					a.pollDiff(now)
					a.pollGitProgress(now)
					a.pollMinimap(now)
					if a.paint {
						held := a.heldEditor()
						a.bindEditor()
						a.list = a.list[:0]
						a.drawEditor(held)
						if len(held) == 0 && a.mapPending() && time.Since(began) < gitProgressDelay {
							t.Errorf("wrap %v, width %d, %s: flashed without an overview", wrap, width, name)
						}
						a.list, a.paint = a.list[:0], false
					}
					// Only what is still loading wakes the window soon.
					if a.minimap.result == nil && a.minimap.due.IsZero() && a.nextGitProgress.IsZero() && !a.history.busy() && !a.revision.busy() && (a.review == nil || a.review.loading == nil) && a.changes.result == nil && a.changes.due.IsZero() {
						break
					}
					if time.Now().After(end) {
						t.Fatal("timeout", name)
					}
					time.Sleep(time.Millisecond)
				}
				if a.mapPending() {
					t.Errorf("wrap %v, width %d, %s: asleep without an overview", wrap, width, name)
				}
			}
			a.drawEditor(nil) // something to hold
			a.list = a.list[:0]
			for _, name := range []string{"a", "z"} {
				a.open(name)
				settle("file " + name)
			}
			a.toggleGitView()
			settle("changes")
			for _, name := range []string{"a", "z", "a"} {
				a.open(name)
				settle("working " + name)
			}
			for _, layout := range []string{unifiedLayout, splitLayout, unifiedLayout, ""} {
				a.prefs.DiffLayout = layout
				settle("layout " + layout)
			}
			for _, name := range []string{"a", "z"} {
				a.openReview(entry{name: name, staged: true})
				settle("staged " + name)
			}
			a.open("z")
			settle("working after staged")
			a.toggleHistory()
			settle("history")
			a.chooseHistory(historyIndex(t, a, "both files"), -1, false)
			waitHistory(t, a)
			press(a, "F8", 0)
			settle("commit")
			if v := a.inspection(); v == nil || a.revision == nil || len(v.paths) != 2 {
				t.Fatal("no commit comparison")
			}
			for _, i := range []int{1, 0} {
				a.inspectFile(a.inspection(), i)
				settle("commit file")
			}
		}
	}
}
