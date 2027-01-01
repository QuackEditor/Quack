package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestGitLoadingMessages(t *testing.T) {
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	a.w, a.h, a.Width = 1100, 600, 320
	prepareStatusPainter(a)
	a.icons[iconClose] = a.icons[iconDown]
	a.small.glyphs['→'] = a.small.glyphs['-']
	// Use the glyph coordinates to read the labels painted without GL.
	for r, g := range a.small.glyphs {
		g.at.x = 100 + int(r)
		a.small.glyphs[r] = g
	}
	painted := func(draw func()) string {
		a.list = a.list[:0]
		draw()
		var text strings.Builder
		for _, q := range a.list {
			if q.u >= 100 {
				text.WriteRune(rune(q.u - 100))
			}
		}
		return text.String()
	}
	const spinner = ""
	check := func(at time.Time, draw func(), want string) {
		t.Helper()
		a.loading.shown = false
		a.paint = false
		a.pollGitProgress(at.Add(-time.Millisecond))
		if got := painted(draw); at.IsZero() || a.paint || a.loading.shown || strings.Contains(got, "…") || strings.Contains(got, "No ") || strings.Contains(got, "Identical") {
			t.Fatalf("premature message before %q: %q", want, got)
		}
		a.pollGitProgress(at)
		if got := painted(draw); !a.paint || !strings.Contains(got, want) || want == spinner && !a.loading.shown {
			t.Fatalf("expected %q at deadline, painted %q", want, got)
		}
	}

	a.toggleHistory()
	drawHistory := func() { a.drawHistory(a.sidebarList()) }
	check(a.history.labelAt, drawHistory, spinner)
	waitHistory(t, a)
	a.prefs.GitAvatars = avatarOff
	a.history.query.set("missing")
	before := time.Now()
	a.updateHistoryQuery()
	if a.history.pending.labelAt.Before(before.Add(200 * time.Millisecond)) {
		t.Fatal("typing debounce counted toward search progress")
	}
	check(a.history.pending.labelAt, drawHistory, "Searching…")
	waitHistory(t, a)
	if got := painted(drawHistory); !strings.Contains(got, "No matching commits") {
		t.Fatal(got)
	}
	a.history.query.set("")
	a.updateHistoryQuery()
	a.chooseHistory(0, -1, false)
	v := a.inspection()
	check(v.labelAt, a.codeView, spinner)
	waitHistory(t, a)
	a.inspectFile(v, 0)
	check(v.labelAt, a.codeView, spinner)
	waitHistory(t, a)
	a.loadHistory("a")
	check(a.history.labelAt, drawHistory, spinner)
	waitHistory(t, a)
	a.previewRevision(a.history.rows[0], false)
	check(a.revision.labelAt, a.codeView, spinner)
	p := waitRevision(t, a)
	p.draft.typeText("edit", true)
	a.pollRevision(time.Now())
	drawBar := func() { a.drawRevisionBar(p) }
	if got := painted(drawBar); strings.Contains(got, "Comparing") || strings.Contains(got, "Identical") {
		t.Fatal("comparison during typing debounce", got)
	}
	p.start(a.root)
	check(p.labelAt, drawBar, "Comparing…")
	waitRevision(t, a)
	a.toggleGitView()
	a.git.staged = map[string]stagedFile{"a": {kind: gitAdded}}
	a.openReview(entry{name: "a", staged: true})
	defer a.closeReview()
	check(a.review.labelAt, a.drawReview, spinner)
}

func TestGitProgressOverlap(t *testing.T) {
	a := scrollApp()
	u := &a.syncUI
	a.syncTask("Fetching origin", func(ctx context.Context) (func(), error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	defer u.cancel()
	at := u.labelAt
	u.progress = make(chan string, 1)
	u.progress <- "50% · Receiving objects · origin"
	a.history = &gitHistory{loading: true, labelAt: at.Add(15 * time.Millisecond)}
	a.paint = false
	a.pollSync(at.Add(-time.Millisecond))
	a.pollGitProgress(at.Add(-time.Millisecond))
	if at.IsZero() || a.paint || u.visibleLabel() != "" || a.nextGitProgress != at {
		t.Fatal("transfer progress bypassed the delay")
	}
	a.pollGitProgress(at)
	if !a.paint || !strings.HasPrefix(u.visibleLabel(), "50%") || a.nextGitProgress != a.history.labelAt {
		t.Fatal("expected current progress and a separate history deadline")
	}
	a.closeHistory()
	a.paint = false
	a.pollGitProgress(at.Add(time.Second))
	if a.paint || !a.nextGitProgress.IsZero() {
		t.Fatal("dismissed history left a pending repaint")
	}
}

func TestLoadingSpinner(t *testing.T) {
	a := scrollApp()
	a.focused = true
	a.h = 600
	prepareStatusPainter(a)
	a.disks[2] = box{w: 4, h: 4} // no GL to cache the mask
	now := time.Now()
	a.paint = false
	a.animateLoading(now)
	if a.paint {
		t.Fatal("animated without a spinner on screen")
	}
	a.list = a.list[:0]
	a.drawLoading(box{100, 50, 400, 300})
	left, top, right, bottom := a.list[0].x, a.list[0].y, a.list[0].x, a.list[0].y
	for _, q := range a.list {
		left, right = min(left, q.x), max(right, q.x+q.w)
		top, bottom = min(top, q.y), max(bottom, q.y+q.h)
	}
	if x, y := (left+right)/2, (top+bottom)/2; int(x) != a.drawX(300) || int(y) != a.drawY(200) {
		t.Fatal("spinner off center", x, y)
	}
	a.animateLoading(now)
	if !a.paint || a.loading.frame != 1 {
		t.Fatal("spinner did not advance")
	}
	a.paint = false
	a.animateLoading(now.Add(time.Millisecond))
	if a.paint {
		t.Fatal("redrew too soon")
	}
	a.focused = false
	a.animateLoading(now.Add(time.Second))
	if a.paint {
		t.Fatal("animated in an unfocused window")
	}
}

// Reading a commit and then its diff is one wait for the user.
func TestInspectionKeepsOneDeadline(t *testing.T) {
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(0, -1, false)
	v := a.inspection()
	a.pollGitProgress(v.labelAt)
	details, err := v.ref.load(context.Background(), a.root)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan inspectionResult, 1)
	ch <- inspectionResult{details, nil}
	v.loading = ch
	a.pollInspection(v)
	if !v.busy() || !v.labelAt.IsZero() || a.contentPending() {
		t.Fatal("the diff restarted the delay with the spinner on screen")
	}
}

func TestMergeTabLoading(t *testing.T) {
	a := scrollApp()
	a.h = 600
	prepareStatusPainter(a)
	a.disks[2] = box{w: 4, h: 4} // no GL to cache the mask
	a.Tabs[0] = &tab{Name: "a (merge)", diff: &keptDiff{path: "a", merge: true}}
	// Nothing has started reading the conflict yet.
	now := time.Now()
	a.pollGitProgress(now)
	a.pollGitProgress(now.Add(gitProgressDelay - time.Millisecond))
	if a.codeView(); a.loading.shown {
		t.Fatal("spinner within the first 100 ms")
	}
	a.paint = false
	a.pollGitProgress(now.Add(gitProgressDelay))
	if a.codeView(); !a.loading.shown || !a.paint {
		t.Fatal("missing spinner")
	}
	a.syncUI.editor = &mergeEditor{}
	a.pollGitProgress(now.Add(time.Second))
	if a.loading.merge {
		t.Fatal("still waiting with the editor open")
	}
}

// The header must not lose its count each time Git refreshes.
func TestRefreshKeepsCommitCount(t *testing.T) {
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	total := a.history.total
	first := a.startHistory("")
	defer first.stopExcept(nil)
	a.graph = first
	a.pollGitProgress(first.countAt.Add(-time.Millisecond))
	if first.countAt.IsZero() {
		t.Fatal("fell back before the delay")
	}
	a.pollGitProgress(first.countAt)
	if !first.countAt.IsZero() {
		t.Fatal("no label for a slow count")
	}
	a.graph = nil
	if total <= 0 {
		t.Fatal("missing count", total)
	}
	a.refreshHistory(a.history)
	next := a.history.pending
	if next.total != total {
		t.Fatal("refresh dropped the count", next.total)
	}
	a.pollGitProgress(next.labelAt)
	if a.history != next || a.history.total != total {
		t.Fatal("count disappeared with the previous rows")
	}
	waitHistory(t, a)
	if a.history.total != total {
		t.Fatal("wrong count after refreshing", a.history.total)
	}
}
