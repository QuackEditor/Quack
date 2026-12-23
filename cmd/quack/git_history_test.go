package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func waitHistory(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.gitJob != nil || a.git.requested || a.git.result != nil || a.history.busy() {
		a.pollGitJob()
		a.pollGit(time.Now())
		a.pollHistory()
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for history", a.notice)
		}
		time.Sleep(time.Millisecond)
	}
	if a.history == nil || a.history.err != nil {
		t.Fatal("history unavailable", a.notice)
	}
}

func historyApp(t *testing.T, root string) *app {
	t.Helper()
	a := scrollApp()
	a.session = &session{root: root, state: filepath.Join(t.TempDir(), "state"), Width: 260, Expanded: map[string]bool{}}
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	a.rebuild()
	t.Cleanup(func() {
		a.closeHistory()
		a.git.stop()
		a.changes.stop()
		for _, tab := range a.Tabs {
			if tab.doc != nil {
				tab.doc.close()
			}
		}
	})
	return a
}

func historyIndex(t *testing.T, a *app, subject string) int {
	t.Helper()
	for i, row := range a.history.rows {
		if row.subject == subject {
			return i
		}
	}
	t.Fatal("missing commit", subject, a.history.rows)
	return -1
}

func TestGitHistoryGraph(t *testing.T) {
	for n, want := range map[int64]string{-1: "now", 60: "1m", 7200: "2h", 172800: "2d", 14 * 86400: "2w", 61 * 86400: "2mo", 400 * 86400: "1y"} {
		if got := historyAge(n); got != want {
			t.Fatalf("%d: %s", n, got)
		}
	}
	root, run := gitFixture(t)
	a := historyApp(t, root)
	if a.history != nil {
		t.Fatal("loaded on startup")
	}
	a.toggleHistory()
	waitHistory(t, a)
	if len(a.history.rows) != 0 || a.history.total != 0 {
		t.Fatal("unborn branch")
	}
	a.closeHistory()
	run("commit", "--allow-empty", "-qm", "root")
	run("branch", "topic")
	run("commit", "--allow-empty", "-qm", "left")
	run("switch", "-q", "topic")
	run("commit", "--allow-empty", "-qm", "right · 日本語")
	run("switch", "-q", "test/main")
	run("merge", "--no-ff", "-qm", "merge", "topic")
	run("branch", "also", "topic")
	run("update-ref", "refs/remotes/origin/topic", "topic")
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/topic")
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	a.TreeRow = 5
	a.status.branch = box{6, a.contentBottom(), 60, statusHeight}
	for _, kind := range []int{evDown, evUp} {
		a.statusMouse(event{kind: kind, button: 1, x: 32, y: a.contentBottom() + 5}, 0)
	}
	waitHistory(t, a)
	rows := a.history.rows
	if len(rows) != 4 || a.history.total != 4 || rows[0].id != a.git.head || !slices.Equal(rows[0].parents, []int{0, 1}) || len(rows[3].parents) != 0 || rows[3].joins != 2 {
		t.Fatal(rows)
	}
	idx := historyIndex(t, a, "right · 日本語")
	if !slices.Equal(rows[idx].refs, []historyRef{{name: "also"}, {name: "topic"}}) {
		t.Fatal(rows[idx])
	}
	a.historyMenu(event{}, idx, historyHit{ref: -1, more: true})
	a.chooseTreeAction(0)
	if a.picker == nil || len(a.picker.matches) != 2 || a.gitJob != nil {
		t.Fatal("expected picker")
	}
	press(a, "Down", 0)
	press(a, "Return", 0)
	waitHistory(t, a)
	if a.git.branch != "topic" || a.git.head != rows[idx].id {
		t.Fatal(a.git.branch, a.notice)
	}
	a.historyMenu(event{}, historyIndex(t, a, "right · 日本語"), historyHit{ref: -1, hash: true})
	a.chooseTreeAction(0)
	waitHistory(t, a)
	if !strings.HasPrefix(a.git.branch, "HEAD ") || a.git.head != rows[idx].id {
		t.Fatal("hash didn't detach", a.notice)
	}
	press(a, "Escape", 0)
	if a.history != nil || a.TreeRow != 5 {
		t.Fatal("tree not restored")
	}
	a.toggleHistory()
	a.toggleGitView()
	if a.gitView == nil || a.history != nil {
		t.Fatal("Git Changes did not replace history")
	}
}

func TestGitHistoryDateOrder(t *testing.T) {
	root, run := gitFixture(t)
	commit := func(subject, date string) {
		t.Setenv("GIT_COMMITTER_DATE", date+" +0000")
		run("commit", "--allow-empty", "-qm", subject)
	}
	commit("update main base", "1700000000")
	commit("update main tip", "1700000003")
	run("switch", "--orphan", "gh-pages")
	commit("update site base", "1700000001")
	commit("update site tip", "1700000002")
	run("switch", "test/main")

	a := historyApp(t, root)
	a.toggleHistory()
	checkOrder := func() {
		t.Helper()
		waitHistory(t, a)
		var got []string
		for _, row := range a.history.rows {
			got = append(got, row.subject)
		}
		want := []string{"update main tip", "update site tip", "update site base", "update main base"}
		if !slices.Equal(got, want) {
			t.Fatal(got)
		}
	}
	checkOrder()
	press(a, "F", ctrl)
	a.typed("update")
	checkOrder()
}

func TestGitHistoryPaging(t *testing.T) {
	root, run := gitFixture(t)
	var input strings.Builder
	for i := 0; i < historyPage+3; i++ {
		fmt.Fprintf(&input, "commit refs/heads/test/main\ncommitter Quack <test@example.org> %d +0000\ndata 3\nlog\n\n", 1700000000+i)
	}
	_, err := gitRun(context.Background(), root, input.String(), "fast-import", "--quiet")
	must(t, err)
	// Only the remote tip includes the newest commit. Count shared ancestors once.
	run("update-ref", "refs/remotes/origin/ahead", "HEAD")
	run("update-ref", "refs/heads/test/main", "HEAD^")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	h := a.history
	if len(h.rows) != historyPage || h.next == nil || h.total != historyPage+3 {
		t.Fatal("first page", len(h.rows), h.total)
	}
	h.row = historyPage - 4
	a.pollHistory()
	waitHistory(t, a)
	if len(h.rows) != historyPage+3 || h.total != len(h.rows) || h.rows[historyPage].lane != h.rows[historyPage-1].parents[0] || h.next != nil {
		t.Fatal("continuation", len(h.rows), h.total)
	}
	a.toggleHistory()
	a.toggleHistory()
	waitHistory(t, a)
	a.closeHistory() // cancel a reader waiting for more demand
}

func TestGitHistoryRemoteAndDetached(t *testing.T) {
	root, run := gitFixture(t)
	run("commit", "--allow-empty", "-qm", "base")
	run("remote", "add", "origin", "../unused")
	run("update-ref", "refs/remotes/origin/test/main", "HEAD")
	run("commit", "--allow-empty", "-qm", "feature")
	run("update-ref", "refs/remotes/origin/new/topic", "HEAD")
	run("commit", "--allow-empty", "-qm", "local")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	local := a.git.head
	switchTo := func(subject string) {
		t.Helper()
		a.historyMenu(event{}, historyIndex(t, a, subject), historyHit{ref: 0})
		a.chooseTreeAction(0)
		waitHistory(t, a)
	}
	switchTo("feature")
	if a.git.branch != "new/topic" {
		t.Fatal(a.git.branch, a.notice)
	}
	upstream, err := gitRun(context.Background(), root, "", "rev-parse", "--abbrev-ref", "@{upstream}")
	must(t, err)
	if upstream != "origin/new/topic" {
		t.Fatal(upstream)
	}
	switchTo("base")
	if !strings.HasPrefix(a.git.branch, "HEAD ") || a.git.head != a.history.rows[historyIndex(t, a, "base")].id {
		t.Fatal(a.git.branch, a.notice)
	}
	run("commit", "--allow-empty", "-qm", "detached work")
	a.checkDisk()
	waitHistory(t, a)
	detached := a.git.head
	switchTo("local")
	if a.dialog != "keepBranch" || a.git.head != detached {
		t.Fatal("didn't prompt", a.notice)
	}
	press(a, "Escape", 0)
	if a.gitJob != nil || a.checkout != nil {
		t.Fatal("didn't cancel")
	}
	switchTo("local")
	press(a, "Return", 0)
	a.typed("test/main")
	press(a, "Return", 0)
	waitHistory(t, a)
	if a.git.head != detached || a.noticeIcon != iconWarning {
		t.Fatal("existing branch overwritten", a.notice)
	}
	switchTo("local")
	press(a, "Return", 0)
	a.typed("keep-work")
	press(a, "Return", 0)
	waitHistory(t, a)
	if a.git.branch != "test/main" || a.git.head != local {
		t.Fatal(a.git.branch, a.notice)
	}
	kept, err := gitRun(context.Background(), root, "", "rev-parse", "keep-work")
	must(t, err)
	if kept != detached {
		t.Fatal(kept, detached)
	}
}

func TestGitHistorySaveAndSwitch(t *testing.T) {
	root, run := gitFixture(t)
	write := func(file, data string) { must(t, os.WriteFile(filepath.Join(root, file), []byte(data), 0644)) }
	write("version", "older")
	write("notes", "original")
	run("add", ".")
	run("commit", "-qm", "old")
	run("branch", "old")
	write("version", "newer")
	run("commit", "-qam", "new")
	a := historyApp(t, root)
	a.open("version")
	a.keepPreview()
	a.open("notes")
	a.toggleHistory()
	waitHistory(t, a)
	prev := historyIndex(t, a, "old")
	save := func() {
		t.Helper()
		a.historyMenu(event{}, prev, historyHit{ref: 0})
		a.chooseTreeAction(0)
		if a.dialog != "switch" {
			t.Fatal("missing Save All prompt", a.notice)
		}
		press(a, "Return", 0)
		if a.gitJob != nil || a.saving == nil {
			t.Fatal("did not wait for save")
		}
	}
	a.doc().typeText("A", false)
	a.historyMenu(event{}, prev, historyHit{ref: 0})
	a.chooseTreeAction(0)
	press(a, "Escape", 0)
	if !a.hasDrafts() || a.gitJob != nil || a.saving != nil {
		t.Fatal("cancel lost draft")
	}
	save()
	a.doc().typeText("B", false)
	a.finishSave(true)
	if a.gitJob != nil || !a.hasDrafts() {
		t.Fatal("lost concurrent edit")
	}
	save()
	a.finishSave(true)
	waitHistory(t, a)
	if a.git.branch != "old" || a.hasDrafts() || contents(a.Tabs[0].doc.root) != "older" {
		t.Fatal("switch failed", a.notice)
	}
	data, err := os.ReadFile(filepath.Join(root, "notes"))
	must(t, err)
	if string(data) != "ABoriginal" {
		t.Fatal(string(data))
	}
	a.switchTab(0)
	a.doc().typeText("changed", false)
	prev = historyIndex(t, a, "new")
	save()
	a.finishSave(true)
	waitHistory(t, a)
	if a.git.branch != "old" || contents(a.doc().root) != "changedolder" || a.noticeIcon != iconWarning {
		t.Fatal("overwritten", a.notice)
	}
	a.doc().typeText("more", false)
	write("version", "outside")
	save()
	if a.finishSave(true) || a.gitJob != nil || !a.hasDrafts() {
		t.Fatal("started after failed save")
	}
}

func TestGitHistoryStaleTip(t *testing.T) {
	root, run := gitFixture(t)
	run("commit", "--allow-empty", "-qm", "base")
	run("branch", "topic")
	run("commit", "--allow-empty", "-qm", "latest")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	tip := a.history.rows[historyIndex(t, a, "base")]
	r := checkoutRequest{head: a.git.head, branch: a.git.branch, id: tip.id, ref: tip.refs[0]}
	run("branch", "-f", "topic", "HEAD")
	if err := r.run(context.Background(), root); !errors.Is(err, errCheckoutMoved) {
		t.Fatal("stale tip", err)
	}
}

func TestHistoryHintMovesAsOneSurface(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: "Fix scrolling", author: "Test", email: "test@example.org"}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a := scrollApp()
		a.h, a.focused = 560, true
		a.history = &gitHistory{rows: []historyCommit{c}, query: &input{}}
		a.buttonHint = c.id // the hover delay has elapsed
		prepareStatusPainter(a)
		a.scale, a.ui = dpi, a.small
		// Preload the panel masks so the whole hint can be drawn without GL.
		for _, r := range []int{6, 7} {
			a.disks[r] = box{w: 2 * dpi.px(r), h: 2 * dpi.px(r)}
		}
		a.panelShadow = box{w: 256, h: 256}
		a.lights = map[lightProfile]box{{dpi.px(6), dpi.px(56)}: {w: 128, h: dpi.px(56)}}
		row := a.sidebarList()
		start := dpi.px(row.origin() + 1)
		var first []quad
		for px := start; px < dpi.px(row.origin()+row.stride-1); px++ {
			y := dpi.logical(px)
			a.mouse(event{kind: evMouse, x: 100, y: y, yOffsetPx: px - dpi.px(y)})
			a.list = a.list[:0]
			a.drawButtonHint()
			if len(a.list) == 0 || a.shiftY != (scrollShift{}) {
				t.Fatalf("missing hint or leaked translation at %gx, pixel %d", dpi, px)
			}
			// Remove only the pointer translation. Every glyph, panel edge
			// and shadow must retain identical dimensions and relative position.
			for i := range a.list {
				a.list[i].y -= uint16(px - start)
			}
			if first == nil {
				first = slices.Clone(a.list)
			} else if !slices.Equal(first, a.list) {
				t.Fatalf("commit hint shifted internally at %gx, pixel %d", dpi, px)
			}
		}
	}
}

func TestHistoryCurve(t *testing.T) {
	for _, dpi := range []scale{.75, 1, 1.25, 1.5, 2, 4} {
		pen := dpi.historyPen()
		for _, dir := range []int{-1, 1} {
			curve := historyCurve{dir * dpi.px(11), dpi.px(23)}
			img := curve.mask(pen)
			w, h := img.Rect.Dx(), img.Rect.Dy()
			for y := 0; y < h; y++ {
				var total, weighted int
				for x := 0; x < w; x++ {
					alpha := int(img.AlphaAt(x, y).A)
					total += alpha
					weighted += x * alpha
				}
				if total == 0 {
					t.Fatalf("%gx disconnected at %d", dpi, y)
				}
				mid := float64(weighted) / float64(total)
				if dir < 0 {
					mid = float64(w-1) - mid
				}
				if y == 0 && mid > float64(pen)/2 || y == h-1 && mid < float64(w-1)-float64(pen)/2 {
					t.Fatalf("%gx edge misses center at %d: %g", dpi, y, mid)
				}
			}
			p := painter{historyBends: map[historyCurve]box{curve: {3, 5, w, h}}}
			p.resetAtlas()
			if len(p.historyBends) > 0 {
				t.Fatal("stale curve")
			}
		}
	}
}
