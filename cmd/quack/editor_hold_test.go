package main

import (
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
