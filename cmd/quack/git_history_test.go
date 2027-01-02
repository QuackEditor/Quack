package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/basicfont"
)

func waitHistory(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.gitJob != nil || (a.remote == nil && a.git.requested) || a.git.result != nil || a.history.busy() {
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
		a.closeGraph()
		a.git.stop()
		a.changes.stop()
		// A tab change may still be writing a checkpoint to the fixture.
		a.session.close()
	})
	a.palette = &themes[0]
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
	a.toggleHistory()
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
	if a.picker == nil || !slices.Equal(menuNames(a), []string{"", "also", "topic"}) || a.gitJob != nil {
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

func historyHintApp(c historyCommit, dpi scale) *app {
	a := scrollApp()
	a.h, a.focused = 560, true
	a.git.branch, a.syncUI.snap.Root = "main", "/project"
	a.history = &gitHistory{rows: []historyCommit{c}, query: &input{}}
	a.buttonHint = c.id // the hover delay has elapsed
	prepareStatusPainter(a)
	a.scale, a.ui, a.files = dpi, a.small, a.small
	a.hintMessage, a.fileBaseline = a.small, 4
	a.hintMessage.Face = basicfont.Face7x13
	// Localized month names and time markers can include non-ASCII glyphs.
	for _, r := range localDateTime(c.when) {
		a.small.glyphs[r] = a.small.glyphs['0']
	}
	for r, g := range a.small.glyphs {
		g.dy = -10
		a.small.glyphs[r] = g
	}
	a.avatarFace = a.small
	a.avatarFace.Face = basicfont.Face7x13
	a.disks[avatarSize/2] = box{w: dpi.px(avatarSize), h: dpi.px(avatarSize)}
	for _, id := range []symbol{iconDuplicate, iconCheck, iconClock, iconScrollUp, iconScrollDown} {
		a.icons[id] = box{x: int(id), w: dpi.px(20), h: dpi.px(20)}
	}
	a.scrollCap = box{w: dpi.thumbWidth(), h: dpi.thumbWidth()}
	// Preload the panel masks so the whole hint can be drawn without GL.
	for _, r := range []int{inlineRadius, 6, 7} {
		a.disks[r] = box{w: 2 * dpi.px(r), h: 2 * dpi.px(r)}
	}
	a.panelShadow = box{w: 256, h: 256}
	a.lights = map[lightProfile]box{{dpi.px(6), dpi.px(56)}: {w: 128, h: dpi.px(56)}}
	return a
}

func TestHistoryHintInteraction(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: "Fix scrolling", author: "Test Author", email: "Test@example.org",
		lane: 2, refs: []historyRef{{name: "main"}, {name: "other"}}}
	a := historyHintApp(c, 1.25)
	a.history.rows = append(a.history.rows, historyCommit{id: strings.Repeat("b", 40)})
	y := a.sidebarList().origin() + 10
	a.mouse(event{kind: evMouse, x: 100, y: y})
	a.drawButtonHint()
	h := a.commitHint
	if h == nil || h.rows != 3 || h.text != "Test Author "+localDateTime(c.when)+"\nFix scrolling\nmain other "+c.id {
		t.Fatal("expected a complete, selectable commit card")
	}
	if who := h.lines[0].avatar; who == nil || *who != (avatarAuthor{c.author, c.email}) || h.lines[0].indent <= avatarSize || a.avatars.ctx != nil {
		t.Fatal("expected the local author avatar beside the text")
	}
	footer := h.lines[2].cells
	if h.lines[1].cells[0].color != a.fg || h.lines[0].cells[0].color != a.dim {
		t.Fatal("the message should stand out below the muted name")
	}
	if footer[0].color != a.purple || footer[len("main ")].color != a.purple || footer[len(footer)-1].color != a.purple {
		t.Fatal("branch names and full ID should match the lane")
	}
	panel := h.panel
	a.mouse(event{kind: evMouse, x: 140, y: y + 18})
	a.mouse(event{kind: evMouse, x: a.Width + 2, y: y + 18})
	a.tickCommitHint(time.Now().Add(time.Second))
	b := h.copyButton()
	for i, want := range []string{authorLabel(c.author, c.email), c.subject, c.id} {
		cy := b.y + i*h.step + h.step/2
		button, _ := h.hoveredCopyButton(a.hoverList(&h.hoverCard), panel.x+hoverPadX, cy)
		if i == 2 && button.x != panel.x+hoverPadX+4*historyBadgePad+a.width(&a.files, "main other "+c.id)+4 {
			t.Fatal("hash button should follow the full ID including the width of both branch badges")
		}
		x := button.x + button.w/2
		a.mouse(event{kind: evMouse, x: x, y: cy})
		a.drawButtonHint()
		if a.commitHint != h || !h.leave.IsZero() || h.panel != panel {
			t.Fatal("card moved or disappeared while entering it")
		}
		a.mouse(event{kind: evDown, x: x, y: cy, button: 1})
		if h.copyDown != i+1 || h.copyValue(h.copyDown) != want || a.drag != "" {
			t.Fatalf("wrong copy target for %q", want)
		}
		a.mouse(event{kind: evUp, x: x, y: cy, button: 1})
	}
	left, top := panel.x+hoverPadX, b.y+h.step/2
	a.mouse(event{kind: evDown, button: 1, x: h.lines[2].field.buttonX - 1, y: top + 2*h.step})
	a.mouse(event{kind: evMouse, x: left, y: top})
	if got := h.text[h.selection.lo():h.selection.hi()]; got != h.text {
		t.Fatal("reverse selection included visual padding or controls", got)
	}
	a.mouse(event{kind: evUp, button: 1, x: left, y: top})
	if a.drag != "" || h.selection.empty() && h.copied != 1 {
		t.Fatal("reverse selection should finish on the header")
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 2, x: left + 8, y: top + h.step})
	a.mouse(event{kind: evUp, button: 1, x: left + 8, y: top + h.step})
	// A successful double-click leaves the word visible briefly, too.
	if got := h.text[h.selection.lo():h.selection.hi()]; got != "Fix" || a.doc().main() != point(0) {
		t.Fatal("double click should select only the word in the tooltip", got)
	}
	a.key(event{key: "Escape"})
	if a.commitHint != nil || a.history == nil || a.history.inspect != nil {
		t.Fatal("Escape should only close the card")
	}
}

func TestHistoryHintDateTime(t *testing.T) {
	when := time.Date(2026, time.August, 12, 14, 23, 12, 0, time.Local)
	c := historyCommit{id: strings.Repeat("a", 40), subject: strings.Repeat("Summary ", 9), author: "Test Author Long Surname", email: "test@example.org", when: when.Unix()}
	a := historyHintApp(c, 1)
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	s := a.hoverList(&h.hoverCard)
	line := h.lines[0]
	if h.rows != 3 || line.face != &a.files || line.cells[len(line.cells)-1].color != a.muted {
		t.Fatal("expected a muted timestamp beside the author")
	}
	y := s.top() + h.step/2
	button, id := h.hoveredCopyButton(s, h.panel.x+hoverPadX, y)
	if id != 1 || h.copyButtonAt(s, button.x+button.w/2, y) != 1 {
		t.Fatal("expected the author copy button between the author and date")
	}
	checkClock := func(x, y int) {
		t.Helper()
		if !slices.ContainsFunc(a.list, func(q quad) bool {
			return int(q.u) == a.icons[iconClock].x && q.color == a.muted &&
				int(q.x+q.w/2) == x-hintClockWidth+7 && int(q.y+q.h/2) == y
		}) {
			t.Fatal("expected a muted clock to the left of the timestamp")
		}
	}
	x := h.panel.x + h.panel.w - hoverPadX - a.width(&a.files, localDateTime(c.when))
	checkClock(x, y)
	if at, _ := a.hoverHit(&h.hoverCard, x, y); at != strings.Index(h.text, localDateTime(c.when)) || x-hintClockWidth <= button.x+button.w {
		t.Fatal("timestamp should align to the top right when the subject is wider")
	}
	if _, id := h.hoveredCopyButton(s, x, y); id != 0 || h.copyButtonAt(s, x, y) != 0 {
		t.Fatal("the timestamp should have no copy button")
	}
	a.mouse(event{kind: evDown, button: 1, x: x, y: y})
	a.mouse(event{kind: evMouse, x: h.panel.x + h.panel.w - 1, y: y})
	if got := h.text[h.selection.lo():h.selection.hi()]; got != localDateTime(c.when) || got == localDateTime(c.when+1) {
		t.Fatal("expected manually selectable local time with seconds", got)
	}
	for i, want := range []string{authorLabel(c.author, c.email), c.subject, c.id} {
		if got := h.copyValue(i + 1); got != want {
			t.Fatalf("field %d copied %q, want %q", i, got, want)
		}
	}

	// The date and author together need more than the space beside the log.
	c.subject = "Summary"
	a = historyHintApp(c, 1)
	a.w = 560
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h = a.commitHint
	if h.rows != 3 || h.panel.x >= a.Width || h.panel.x+h.panel.w > a.w || h.copyValue(2) != c.subject {
		t.Fatal("the card should overlap the sidebar to fit the author and date on one row")
	}
	s = a.hoverList(&h.hoverCard)
	x, y = h.panel.x+h.panel.w-hoverPadX-a.width(&a.files, localDateTime(c.when)), s.top()+h.step/2
	checkClock(x, y)
	if at, _ := a.hoverHit(&h.hoverCard, x, y); at != strings.Index(h.text, localDateTime(c.when)) {
		t.Fatal("timestamp should remain right-aligned on the author row")
	}
	h.copiedText(1, false)
	if check, id := h.hoveredCopyButton(s, x, y); id != 1 || check.x+check.w > x-hintClockWidth || h.copyButtonAt(s, x, y) != 0 {
		t.Fatal("selection check should sit before the clock without covering the timestamp")
	}
	h.copiedText(clockRow, false)
	a.mx, a.my, a.list = x+2, y, nil
	a.drawCommitHint(h)
	check := func(id symbol) bool {
		return slices.ContainsFunc(a.list, func(q quad) bool { return int(q.u) == a.icons[id].x })
	}
	if !check(iconCheck) || check(iconClock) || check(iconDuplicate) {
		t.Fatal("copying the date should turn its clock into the check")
	}
}

func TestHistoryHintBranchSelection(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: strings.Repeat("x", 40), author: "Test", refs: []historyRef{{name: "main"}, {name: "other"}}}
	a := historyHintApp(c, 1)
	a.history.branch, a.history.head = "main", c.id
	a.w = 570 // The badges and hash together need some of the sidebar.
	a.icons[iconCheck] = box{x: 1234, w: 20, h: 20}
	a.mouse(event{kind: evMouse, x: 90, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	if h == nil || h.rows != 3 || h.panel.x >= a.Width || h.copyValue(2) != c.subject || h.copyValue(3) != c.id {
		t.Fatal("expected branch badges and the full hash on one row")
	}
	s := a.hoverList(&h.hoverCard)
	x, y := h.panel.x+hoverPadX, s.origin()+2*h.step+h.step/2
	for i, ref := range c.refs {
		tint := a.active.mix(a.blue, 35)
		if i == 0 {
			tint = a.active.mix(a.blue, 65)
		}
		w := a.width(&a.files, ref.name)
		if !slices.ContainsFunc(a.list, func(q quad) bool {
			return q.color == tint && int(q.x) == x+4 && int(q.y) == y-9 && int(q.w) == w && q.h == 18
		}) {
			t.Fatal("missing log-style badge", ref.name)
		}
		lo, _ := a.hoverHit(&h.hoverCard, x+4, y)
		hi, _ := a.hoverHit(&h.hoverCard, x+4+w, y)
		if got := h.text[lo:hi]; got != ref.name {
			t.Fatal("branch padding shifted selection", got)
		}
		x += w + 8 + a.width(&a.files, " ")
	}
	a.mouse(event{kind: evMouse, x: x, y: y})
	start := h.lines[2].start
	h.selection = cursor{start, start + 4}
	h.copiedText(hoverRow(s, y)+1, false)
	a.list = nil
	a.drawButtonHint()
	if !h.selection.empty() || !slices.ContainsFunc(a.list, func(q quad) bool {
		return q.u == 1234 && int(q.y+q.h/2) == y && q.color == a.green
	}) {
		t.Fatal("successful selection copy should replace the highlight with a check on its row")
	}
	a.tickCommitHint(h.copiedUntil)
	if b, id := h.hoveredCopyButton(s, x, y); id != 3 || b.x != x+a.width(&a.files, c.id)+4 || !h.copiedUntil.IsZero() {
		t.Fatal("expected the hash copy button after the selection check expires")
	}
}

func TestHistoryHintInlineHashCopy(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), author: "Test", subject: "Summary", file: &fileVersion{path: "folder/file.txt"}}
	a := historyHintApp(c, 1)
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	s := a.hoverList(&h.hoverCard)
	left, y := h.panel.x+hoverPadX, s.origin()+2*h.step+h.step/2
	b, id := h.hoveredCopyButton(s, left, y)
	if id != 3 || b.x != left+a.width(&a.files, c.id)+4 || h.copyValue(id) != c.id || h.copyButtonAt(s, b.x+1, y) != id {
		t.Fatal("expected an inline hash button before the file path")
	}
	x := left + a.width(&a.files, c.id+"  ") + hoverCopyWidth
	at, _ := a.hoverHit(&h.hoverCard, x, y)
	if x < b.x+b.w || !strings.HasPrefix(h.text[at:], c.file.path) || h.copyButtonAt(s, x, y) != 0 {
		t.Fatal("the file path should remain selectable beside the button")
	}

	c.id, c.file = strings.Repeat("b", 64), nil
	a = historyHintApp(c, 1)
	a.w = 570
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h = a.commitHint
	s = a.hoverList(&h.hoverCard)
	left, y = h.panel.x+hoverPadX, s.origin()+2*h.step+h.step/2
	b, id = h.hoveredCopyButton(s, left, y)
	if h.rows != 3 || id != 3 || h.copyValue(id) != c.id || b.x != left+a.width(&a.files, c.id)+4 {
		t.Fatal("the button should follow the last digit of the unbroken hash")
	}
	if b.x+b.w > h.panel.x+h.panel.w || h.copyButtonAt(s, b.x+1, y) != id {
		t.Fatal("the hash copy button should fit inside the card and remain clickable")
	}
}

func TestHistoryHintCopyButtonFollowsHover(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: strings.Repeat("x", 160), author: "Test", email: "test@example.org"}
	a := historyHintApp(c, 1)
	a.icons[iconDuplicate] = box{x: 1234, w: 20, h: 20}
	check := func(x, y, wantY int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		a.list = nil
		a.drawButtonHint()
		gotY := -1
		for _, q := range a.list {
			if int(q.u) == a.icons[iconDuplicate].x {
				if gotY != -1 {
					t.Fatal("more than one copy button visible")
				}
				gotY = int(q.y + q.h/2)
			}
		}
		if gotY != wantY {
			t.Fatalf("pointer (%d, %d): copy icon center at %d, want %d", x, y, gotY, wantY)
		}
	}
	check(100, a.sidebarList().origin()+10, -1)
	h := a.commitHint
	if h.rows != 4 {
		t.Fatal("expected an author with time, two-line subject, and hash")
	}
	b := h.copyButton()
	s := a.hoverList(&h.hoverCard)
	middle := b.y + 2*h.step
	for i := 0; i < h.rows; i++ {
		y := b.y + i*h.step + h.step/2
		want := y
		if i == 1 || i == 2 {
			want = middle
		}
		check(h.panel.x+hoverPadX, y, want)
		if i == 0 || i == 3 {
			check(h.lines[i].field.buttonX+b.w/2, y, want)
			check(b.x+b.w/2, y, -1)
		} else {
			check(b.x+b.w/2, y, want)
		}
	}
	for y := b.y + h.step; y < b.y+3*h.step; y++ {
		hit := h.copyButtonAt(s, b.x+b.w/2, y)
		if (hit != 0) != (y >= middle-b.h/2 && y < middle+b.h/2) || hit != 0 && (hit != 2 || h.copyValue(hit) != c.subject) {
			t.Fatalf("wrong hit area or copy target at %d", y)
		}
	}
	check(b.x, h.panel.y+1, -1)
	check(h.panel.x-1, b.y+h.step, -1)
}

func TestHistoryHintWordHighlight(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: "Fix scrolling", author: "Test"}
	a := historyHintApp(c, 1)
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	left, top := h.panel.x+hoverPadX+h.lines[0].indent, h.panel.y+hoverPadY+h.step/2
	a.mouse(event{kind: evMouse, x: left + 7, y: top})
	h.selection = cursor{0, len(c.author)}
	h.copiedText(1, true)
	start := h.copiedUntil.Add(-time.Second)
	a.paint = false
	a.tickCommitHint(start.Add(199 * time.Millisecond))
	if h.selection != (cursor{0, len(c.author)}) || a.paint {
		t.Fatal("word should stay highlighted briefly after copying")
	}
	a.tickCommitHint(start.Add(200 * time.Millisecond))
	if !h.selection.empty() || !a.paint || h.copied != 1 || h.copiedUntil.IsZero() {
		t.Fatal("word highlight should clear while the checkmark stays")
	}
	h.selection = cursor{0, len(c.author)}
	h.copiedText(1, true)
	deadline := h.wordUntil
	a.mouse(event{kind: evDown, x: left, y: top, button: 1})
	a.mouse(event{kind: evMouse, x: left + 21, y: top})
	a.tickCommitHint(deadline)
	if h.selection != (cursor{0, 3}) || a.drag != "hoverSelect" {
		t.Fatal("an old highlight timer cleared a new drag")
	}
}

func TestHoverCopyShortcut(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: "Fix scrolling", author: "Test"}
	a := historyHintApp(c, 1)
	a.focus, a.prefs.EnableLSP = "code", true
	approveTestServers(a)
	a.current().Name = "file.go"
	a.doc().root = tiny("func greet() {}")
	client := a.languageClient()
	defer a.stopLSP()
	press := func(key string) {
		e := event{kind: evKey, key: key, ctrl: true}
		a.setSymbolModifier(e)
		a.key(e)
		a.tickHover(time.Now())
	}
	for _, git := range []bool{true, false} {
		show := func() *hoverCard {
			a.setSymbolModifier(event{kind: evKeyUp})
			a.drag, a.commitHint = "", nil
			if git {
				a.buttonHint = c.id
				a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
				a.drawButtonHint()
			} else {
				client.hover = hoverState{doc: a.doc(), version: a.doc().version, card: &hoverCard{text: "value",
					panel: box{a.codeX(), a.barHeight(), 120, 34}, step: 22, rows: 1, lines: []hoverLine{{}}}}
			}
			return a.activeHoverCard()
		}
		card := show()
		card.selection, a.drag = cursor{0, 3}, "hoverSelect"
		for _, key := range []string{"Left Ctrl", "Left Command", "Left Windows"} {
			press(key)
		}
		press("C")
		if a.activeHoverCard() != card || a.drag != "hoverSelect" || card.selection != (cursor{0, 3}) {
			t.Fatal("copy shortcut interrupted a selection", git)
		}
		a.drag = ""
		card.copiedText(1, false)
		a.setSymbolModifier(event{kind: evKeyUp})
		press("Left Ctrl")
		press("C")
		if a.activeHoverCard() != card {
			t.Fatal("copy shortcut reached the editor after copying", git)
		}
		if !git {
			card.panel.y = a.editorList().origin()
			if a.symbolLinkAt(card.panel.x+6*a.cw, card.panel.y+a.lh/2) != (cursor{}) {
				t.Fatal("linked a symbol behind the card")
			}
		}
		press("Right")
		if a.activeHoverCard() != nil {
			t.Fatal("other shortcuts should dismiss the card", git)
		}
		show()
		press("Left Ctrl")
		press("C")
		if a.activeHoverCard() != nil {
			t.Fatal("copying should reach the editor when the card has no copied text", git)
		}
	}
}

func TestHistoryHintFollowsCommits(t *testing.T) {
	for _, view := range []string{"graph", "timeline"} {
		t.Run(view, func(t *testing.T) {
			a := historyHintApp(historyCommit{id: strings.Repeat("a", 40)}, 1)
			h := a.history
			for _, id := range []string{"b", "c", "d"} {
				h.rows = append(h.rows, historyCommit{id: strings.Repeat(id, 40)})
			}
			if view == "timeline" {
				h.file = "main.go"
				for i := range h.rows {
					h.rows[i].file = &fileVersion{path: h.file}
				}
				h.layoutTimeline(time.Now())
			}
			s := a.commitPane().scrollList
			move := func(i int) {
				row := i
				if h.file != "" {
					row = h.entryRows[i]
				}
				a.mouse(event{kind: evMouse, x: 100, y: s.origin() + row*s.stride + 10})
			}
			for _, i := range []int{0, 1, 0, 3, 0} {
				// Several motion events can arrive before the next paint.
				if i == 3 {
					move(1)
					move(2)
				}
				move(i)
				a.drawButtonHint()
				if a.commitHint == nil || a.commitHint.commitID != h.rows[i].id {
					t.Fatalf("expected commit %d on the first frame", i)
				}
			}
			// A diagonal move may be heading into the card. If it stops
			// on another commit, switch as soon as the grace period ends.
			a.mouse(event{kind: evMouse, x: 140, y: a.my + s.stride})
			if a.commitHint == nil {
				t.Fatal("lost the card during diagonal movement")
			}
			a.tickCommitHint(time.Now().Add(time.Second))
			a.drawButtonHint()
			if a.commitHint == nil || a.commitHint.index != 1 {
				t.Fatal("expected the second commit after the grace period")
			}
		})
	}
}

func TestHistoryHintWheelAtTop(t *testing.T) {
	a := historyHintApp(historyCommit{id: strings.Repeat("a", 40), subject: "First"}, 1)
	a.history.rows = append(a.history.rows, make([]historyCommit, 60)...)
	a.prefs.OverscrollBounce = false
	e := event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10}
	a.mouse(e)
	a.drawButtonHint()
	h := a.commitHint
	if h == nil {
		t.Fatal("missing commit hint")
	}
	e.kind, e.dy = evWheel, 1
	for range 3 {
		a.mouse(e)
		if a.commitHint != h {
			t.Fatal("scrolling against the top dismissed the hint")
		}
		a.tickCommitHint(time.Now())
	}
	e.dy = -1
	a.mouse(e)
	if a.commitHint != nil || (a.history.row == 0 && !a.movingExcept(nil)) {
		t.Fatal("scrolling down should dismiss the hint and move history")
	}
}

func TestHistoryHintWrapAndScroll(t *testing.T) {
	c := historyCommit{id: strings.Repeat("b", 40), subject: strings.Repeat("word ", 160),
		author: "Test", file: &fileVersion{path: "folder/older-name.txt"}}
	a := historyHintApp(c, 1.5)
	a.w, a.prefs.GitAvatars, a.prefs.ScrollSpeed = 560, avatarOff, 0
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	if h == nil || h.track().w == 0 || h.panel.x+h.panel.w > a.w || h.copyValue(2) != c.subject {
		t.Fatal("wrapped subject should fit the window")
	}
	s := a.hoverList(&h.hoverCard)
	if who := h.lines[0]; who.avatar != nil || who.indent != 0 || h.copyValue(1) != "" || who.start != 0 {
		t.Fatal("disabled avatar or missing email left a redundant control")
	}
	a.mouse(event{kind: evWheel, x: h.panel.x + hoverPadX, y: s.top() + 2, dy: -1})
	if s.offset() != h.step || a.sidebarList().offset() != 0 || a.doc().row != 0 {
		t.Fatal("wheel escaped the card")
	}
	s.moveTo(2 * h.step)
	button, id := h.hoveredCopyButton(s, a.mx, a.my)
	if id != 2 || h.copyValue(id) != c.subject || button.y+button.h/2 != s.top()+s.height/2 {
		t.Fatal("expected one centered button when the message fills the viewport")
	}
	if _, id := h.hoveredCopyButton(s, h.track().x, a.my); id != 0 {
		t.Fatal("hovering a wrapped line should reveal its field's button, hovering the scrollbar should hide it")
	}
	s.moveTo(s.limit())
	a.drawButtonHint()
	y := s.top() + s.height - h.step/2
	b, _ := h.hoveredCopyButton(s, h.panel.x+hoverPadX, y)
	if id := h.copyButtonAt(s, b.x+1, y); id != len(h.lines) || h.copyValue(id) != c.id {
		t.Fatal("the footer button should copy only the full hash")
	}
	if got := h.text[h.lines[len(h.lines)-1].start:]; got != c.id+"  "+c.file.path {
		t.Fatal("the file path should follow the full hash on the same row", got)
	}
	a.mouse(event{kind: evMouse, x: a.w - 1, y: a.h - 1})
	a.tickCommitHint(time.Now().Add(time.Second))
	if a.commitHint != nil || a.activeHoverCard() != nil {
		t.Fatal("card stayed open after leaving")
	}
}

func TestHistoryHintWideMetadata(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: strings.Repeat("message ", 14),
		author: strings.Repeat("Name ", 14) + "End", email: "test@example.org",
		refs: []historyRef{{name: "main"}, {name: strings.Repeat("branch", 20)}},
		file: &fileVersion{path: strings.Repeat("folder/", 20) + "file.txt"}}
	a := historyHintApp(c, 1.75)
	a.w = 540
	y := a.sidebarList().origin() + 10
	a.mouse(event{kind: evMouse, x: 100, y: y})
	a.drawButtonHint()
	h := a.commitHint
	if h == nil || h.panel.x < 0 || h.panel.x+h.panel.w > a.w || h.rows < 4 {
		t.Fatal("expected a bounded card with a wrapped message")
	}
	panel := h.panel
	a.mouse(event{kind: evMouse, x: 120, y: y + 5})
	a.drawButtonHint()
	if h.panel != panel {
		t.Fatal("moving over the part covering the source row should leave the card in place")
	}
	want := c.author + " " + localDateTime(c.when) + "\n" + c.subject +
		"\nmain " + c.refs[1].name + " " + c.id + "  " + c.file.path
	if h.text != want || h.copyValue(1) != authorLabel(c.author, c.email) || h.copyValue(len(h.lines)) != c.id {
		t.Fatal("shortening metadata for display should preserve full text and copy targets")
	}
	for i, line := range h.lines {
		if i > 0 && i < len(h.lines)-1 {
			if line.field != h.lines[1].field || line.field.value != c.subject {
				t.Fatal("only the message should wrap")
			}
			continue
		}
		w := line.indent
		for j, cell := range line.cells {
			left, right := line.badgeInsets(j)
			w += left + cell.width + right
		}
		if w+2*hoverPadX > panel.w || line.field.buttonX+hoverCopyWidth > panel.x+panel.w {
			t.Fatalf("metadata or copy button extends outside the card on row %d", i)
		}
	}
	last := h.lines[len(h.lines)-1]
	x := last.field.buttonX - 4 - a.width(&a.files, c.id)
	at, _ := a.hoverHit(&h.hoverCard, x, panel.y+panel.h-hoverPadY-h.step/2)
	if !strings.HasPrefix(h.text[at:], c.id) {
		t.Fatal("full hash should remain selectable after shortened badges")
	}
}

func TestHistoryHintMovesAsOneSurface(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: "Fix scrolling", author: "Test", email: "test@example.org", refs: []historyRef{{name: "main"}}}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a := historyHintApp(c, dpi)
		// Start low enough that the window's edge can't hold the card back.
		const lower = 4
		a.history.rows = make([]historyCommit, lower+1)
		for i := range a.history.rows {
			a.history.rows[i] = c
		}
		row := a.sidebarList()
		top := row.origin() + lower*row.stride
		start := dpi.px(top + 1)
		var first []quad
		for px := start; px < dpi.px(top+row.stride-1); px++ {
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

// Every ring of a node shares its center with the lane at any scale.
func TestHistoryDotsStayConcentric(t *testing.T) {
	for _, dpi := range []scale{1, 1.1, 1.25, 1.5, 163.0 / 96, 1.75, 2, 2.25, 3} {
		p := painter{scale: dpi, w: 1000, h: 1000, sizedDisks: make(map[int]box)}
		p.clip = box{0, 0, 1000, 1000}
		for size := 1; size < 40; size++ {
			p.sizedDisks[size] = box{w: size, h: size}
		}
		for at := 20; at < 60; at++ {
			p.list = nil
			x, y := p.drawX(at), p.drawY(at)
			p.historyEdge(x, x, y, y+20, 0)
			for _, width := range []int{12, 8, 6} {
				p.historyDot(x, y, width, 0)
			}
			lane, outer := p.list[0], p.list[1]
			for _, q := range p.list[1:] {
				if q.w != q.h || 2*q.x+q.w != 2*lane.x+lane.w || 2*q.y+q.h != 2*outer.y+outer.h {
					t.Fatal("ring off center", dpi, at, q, lane, outer)
				}
			}
		}
	}
}

func TestHistoryOpensOnPress(t *testing.T) {
	root, run := gitFixture(t)
	run("commit", "--allow-empty", "-qm", "root")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	s := a.sidebarList()
	e := event{kind: evDown, button: 1, clicks: 1, x: a.Width - 20, y: s.origin() + s.stride/2}
	a.mouse(e)
	v := a.inspection()
	if v == nil {
		t.Fatal("press did not open the commit")
	}
	e.kind = evUp
	a.mouse(e)
	if a.inspection() != v {
		t.Fatal("release changed the selection")
	}
}

func TestHistoryLineHeight(t *testing.T) {
	a := scrollApp()
	a.Width, a.h = 480, 700
	a.graph = &gitHistory{columns: 1, rows: make([]historyCommit, 5)}
	a.git.branch = "main"
	a.prefs.GraphPanel = true
	a.prefs.FontSize = 24
	for _, tc := range []struct {
		size         float64
		height, want int
	}{{16, 120, 20}, {16, 150, 25}, {16, 200, 33}, {20, 150, 31}, {17.5, 180, 32}} {
		a.prefs.InterfaceSize, a.prefs.LineHeight = tc.size, tc.height
		s := a.graphPane()
		if s.stride != tc.want {
			t.Fatalf("interface %g at %d%%: stride %d, want %d", tc.size, tc.height, s.stride, tc.want)
		}
		y := s.origin() + 2*tc.want
		if a.historyAt(100, y-1) != 1 || a.historyAt(100, y) != 2 {
			t.Fatalf("hit targets do not follow %dpx rows", tc.want)
		}
	}
}

func TestHistoryTextFollowsInterfaceSize(t *testing.T) {
	a := scrollApp()
	a.win = &window{pixelScale: 1.7}
	a.Width, a.prefs.GitAvatars = 600, avatarOff
	c := historyCommit{id: strings.Repeat("d", 40), refs: []historyRef{{name: "main"}}}
	a.history = &gitHistory{columns: 1, rows: []historyCommit{c}}
	widths := map[float64]int{}
	for _, size := range []float64{10, 16, 24, 36} {
		a.prefs.InterfaceSize = size
		a.fonts()
		l, s := a.historyLayout(&c), a.sidebarList()
		hash := a.width(a.graphFont(), c.id[:7])
		if widths[size] = hash; l.hash+hash >= l.labels[0].x || l.labels[0].text != "main" {
			t.Fatal("the hash runs into the branch", size, hash, l)
		}
		if line, _ := a.lineMetrics(a.graphFont()); a.graphPx(20) > s.stride || line > a.graphPx(20) {
			t.Fatal("clipped text", size, line, s.stride)
		}
		if hit := a.historyTarget(0, l.hash+hash-1); !hit.hash || a.historyTarget(0, l.labels[0].x+1).ref != 0 {
			t.Fatal("wrong click target", size)
		}
	}
	// Something of each commit stays visible beside large text.
	for _, mode := range []string{avatarOff, avatarLocal} {
		for _, width := range []int{150, 200, 260, 400} {
			for _, size := range []float64{16.5, 17, 20, 24, 28, 36} {
				a.prefs.GitAvatars, a.Width, a.prefs.InterfaceSize = mode, width, size
				a.fonts()
				l := a.historyLayout(&c)
				if l.labels[0].text == "" && l.more.text == "" || l.labels[0].w > 0 && l.labels[0].text == "" || max(l.labels[0].x+l.labels[0].w, l.more.x+a.width(a.graphFont(), l.more.text)) > a.Width {
					t.Fatal("nothing visible", mode, width, size, l)
				}
				if l.hideHash && a.historyTarget(0, l.hash+1).hash {
					t.Fatal("clicked a hidden hash", mode, width, size)
				}
			}
		}
	}
	// Without room for the lane scrollbar, arrow keys still reveal the row.
	a.prefs.InterfaceSize, a.Width, a.focus = 36, 150, "tree"
	a.fonts()
	a.history.columns, a.history.rows = 40, make([]historyCommit, 6)
	for i := range a.history.rows {
		a.history.rows[i] = historyCommit{id: c.id, lane: 39}
	}
	s := a.sidebarList()
	a.h -= a.contentBottom() - a.searchFooterHeight() - s.top() - s.stride - 2
	for range a.history.rows[1:] {
		a.historyKey(event{key: "Down"})
		s = a.sidebarList()
		if top := s.rowTop(a.history.selected) + s.pad - int(math.Round(s.destination())); top < 0 || top+s.stride > s.height {
			t.Fatal("the selected row is hidden", a.history.selected, top, s.stride, s.height)
		}
	}
	if widths[10] >= widths[16] || widths[24] <= widths[16] || widths[36] <= widths[24] {
		t.Fatal("the text ignored the interface size", widths)
	}
}

func TestHistoryRecordBoundaries(t *testing.T) {
	fields := []string{"1234567", "123", "Author", "a@example.org", strings.Repeat("x", 8192)}
	record := strings.Join(fields, "\x00") + "\x00"
	r := gitReader{Reader: bufio.NewReader(strings.NewReader(record))}
	c, ok := r.commit()
	if !ok || c.subject != fields[4] || c.when != 123 {
		t.Fatal("lost record spanning a buffer")
	}
	if _, ok := r.commit(); ok || r.err != nil {
		t.Fatal("expected clean EOF", r.err)
	}
	for _, data := range []string{"123", record[:len(record)-1], "bad\x00" + record} {
		r := gitReader{Reader: bufio.NewReader(strings.NewReader(data))}
		if _, ok := r.commit(); ok || r.err == nil {
			t.Fatal("accepted malformed record")
		}
	}
}

func TestGitHistoryMailmap(t *testing.T) {
	root, run, git := rebaseFixture(t)
	const name, email = "Mapped Author", "mapped@example.org"
	mapping := name + " <" + email + "> Quack <test@example.com>\n"
	must(t, os.WriteFile(filepath.Join(root, ".mailmap"), []byte(mapping), 0644))
	run("config", "log.mailmap", "false")
	ctx := context.Background()
	s := snapshotFor(t, root)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	row := a.history.rows[historyIndex(t, a, "four")]
	if row.author != name || row.email != email {
		t.Errorf("history: %s <%s>", row.author, row.email)
	}
	details, err := readCommit(ctx, root, s.Head, 0)
	must(t, err)
	if details.byline != name || details.identity.email != email {
		t.Errorf("inspector: %v", details.identity)
	}
	list, err := readRebase(ctx, s, s.Pull.ID)
	must(t, err)
	if list[0].author != name || list[0].email != email {
		t.Errorf("rebase: %v", list[0])
	}
	resolver := avatarResolver{root: root, remote: "origin"}
	if got := resolver.publishedCommit(ctx, email); got != s.Pull.ID {
		t.Errorf("avatar commit: got %q, want %q", got, s.Pull.ID)
	}
	runRebase(t, s, rebaseGoal(t, s, s.Pull.ID, "pick one", "pick two", "pick three", "reword four:4"))
	if got := git("log", "-1", "--format=%an <%ae>"); got != "Quack <test@example.com>" {
		t.Fatalf("reword changed author to %q", got)
	}
}

func TestHistoryHintRightAlignedPath(t *testing.T) {
	c := historyCommit{id: strings.Repeat("a", 40), subject: strings.Repeat("message ", 12), author: "Name", file: &fileVersion{path: "cmd/quack/app.go"}}
	a := historyHintApp(c, 1.75)
	a.w = 1400
	a.mouse(event{kind: evMouse, x: 100, y: a.sidebarList().origin() + 10})
	a.drawButtonHint()
	h := a.commitHint
	if h == nil {
		t.Fatal("missing tooltip")
	}
	last := h.lines[len(h.lines)-1]
	width := 2 * hoverPadX
	for _, cell := range last.cells {
		width += cell.width
	}
	if width != h.panel.w || !strings.HasSuffix(h.text, c.id+"  "+c.file.path) {
		t.Fatalf("footer width %d, panel width %d, text %q", width, h.panel.w, h.text)
	}
}
