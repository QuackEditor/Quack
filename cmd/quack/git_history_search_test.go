package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitHistoryFullSearch(t *testing.T) {
	root, _ := gitFixture(t)
	var data strings.Builder
	for i := 0; i < historyPage+4; i++ {
		message := fmt.Sprintf("commit %d", i)
		if i == 0 {
			message += "\n\nUnique body needle"
		}
		fmt.Fprintf(&data, "commit refs/heads/test/main\ncommitter Quack <test@example.org> %d +0000\ndata %d\n%s\n\n", 1700000000+i, len(message), message)
	}
	_, err := gitRun(context.Background(), root, data.String(), "fast-import", "--quiet")
	must(t, err)
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	graph := a.history
	graph.row = 6
	graph.selected = 9
	press(a, "F", ctrl)
	if a.focus != "historyQuery" {
		t.Fatal(a.focus)
	}
	a.typed("stale")
	press(a, "A", ctrl)
	a.typed("author:Quack unique body")
	waitHistory(t, a)
	if h := a.history; h.graph != graph || len(h.rows) != 1 || h.rows[0].subject != "commit 0" {
		t.Fatal("failed search", h.query.text, h.err, len(h.rows))
	}
	id := a.history.rows[0].id
	press(a, "Return", 0)
	waitHistory(t, a)
	if v := a.inspection(); v == nil || v.id != id {
		t.Fatal(v)
	}
	press(a, "Escape", 0)
	if a.history.query.text != "author:Quack unique body" {
		t.Fatal("lost query")
	}
	press(a, "Escape", 0)
	if a.history != graph || a.history.row != 6 || a.history.selected != 9 {
		t.Fatal("lost graph")
	}
	press(a, "F", ctrl)
	a.typed(id[:9])
	waitHistory(t, a)
	if len(a.history.rows) != 1 || a.history.rows[0].id != id {
		t.Fatal("hash")
	}
	press(a, "A", ctrl)
	a.typed("canceled query")
	a.closeHistory()
	a.pollHistory()
	if a.history != nil || a.focus == "historyQuery" {
		t.Fatal("closing a pending query left history active")
	}
}

func TestGitHistoryFileSearch(t *testing.T) {
	root, run := gitFixture(t)
	name := "outside [a].go"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("text\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "add")
	run("switch", "-qc", "other")
	run("mv", name, "new.go")
	run("commit", "-qm", "rename")
	run("switch", "-q", "test/main")
	dir := filepath.Join(root, "nested")
	must(t, os.Mkdir(dir, 0755))
	a := historyApp(t, dir)
	a.toggleHistory()
	waitHistory(t, a)
	press(a, "F", ctrl)
	a.typed("file:\"outside [a].go\"")
	waitHistory(t, a)
	if len(a.history.rows) != 2 || a.history.rows[0].subject != "rename" {
		t.Fatal(a.history.rows, a.history.err)
	}
	press(a, "Return", 0)
	waitHistory(t, a)
	if v := a.inspection(); v == nil || len(v.paths) != 1 || v.paths[0] != "new.go" || a.overview() == nil {
		t.Fatal(v)
	}
}

// checkDisk runs each time the window regains focus.
func TestGitHistoryRefreshKeepsPlace(t *testing.T) {
	root, run := gitFixture(t)
	for i := 0; i < 6; i++ {
		run("commit", "--allow-empty", "-qm", fmt.Sprintf("topic %d", i))
	}
	a := historyApp(t, root)
	refocus := func() {
		t.Helper()
		a.checkDisk()
		waitHistory(t, a)
		a.pollGit(time.Now()) // nothing else may be queued
	}
	selected := func() string {
		t.Helper()
		if i := a.history.selected; i >= 0 && i < len(a.history.rows) {
			return a.history.rows[i].subject
		}
		return ""
	}
	a.toggleHistory()
	waitHistory(t, a)
	press(a, "Down", 0)
	press(a, "Down", 0)
	if selected() != "topic 3" {
		t.Fatal(selected())
	}
	a.history.row = 2
	refocus()
	if a.focus != "tree" || selected() != "topic 3" || a.history.row != 2 {
		t.Fatal("lost the selected commit", a.focus, selected(), a.history.row)
	}
	run("commit", "--allow-empty", "-qm", "outside")
	refocus()
	if a.history.rows[0].subject != "outside" || selected() != "topic 3" {
		t.Fatal("selection moved to another commit", selected())
	}

	press(a, "F", ctrl)
	refocus()
	if a.focus != "historyQuery" || a.form() == nil {
		t.Fatal("lost empty search", a.focus)
	}
	a.typed("topic")
	a.history.query.at, a.history.query.anchor = 2, 2
	waitHistory(t, a)
	press(a, "Down", 0)
	if selected() != "topic 4" {
		t.Fatal(selected())
	}
	refocus()
	if f := a.form(); a.focus != "historyQuery" || f == nil || f.text != "topic" || f.at != 2 {
		t.Fatal("lost search text or caret", a.focus, f)
	}
	if len(a.history.rows) != 6 || selected() != "topic 4" {
		t.Fatal("lost results", len(a.history.rows), selected())
	}
	// A second return can arrive before the first page has loaded.
	a.checkDisk()
	for a.git.requested || a.git.result != nil {
		a.pollGit(time.Now())
	}
	refocus()
	if a.focus != "historyQuery" || selected() != "topic 4" {
		t.Fatal("lost an unfinished refresh", a.focus, selected())
	}
	press(a, "Escape", 0)
	waitHistory(t, a)
	if a.focus != "tree" || a.history.graph != nil || selected() != "topic 3" {
		t.Fatal("lost the graph behind the search", a.focus, selected())
	}

	press(a, "Return", 0)
	waitHistory(t, a)
	v := a.inspection()
	run("commit", "--allow-empty", "-qm", "later")
	refocus()
	if v == nil || a.inspection() != v || v.cancel == nil || !strings.HasPrefix(v.message, "topic 3") {
		t.Fatal("closed the open commit", v, a.inspection())
	}
	press(a, "Escape", 0)
	waitHistory(t, a)
	if a.history.refresh || a.history.rows[0].subject != "later" || selected() != "topic 3" {
		t.Fatal("list is out of date after leaving the commit", a.history.rows[0].subject, selected())
	}

	run("reset", "-q", "--hard", "HEAD~5")
	refocus()
	if selected() == "" || a.history.rows[a.history.selected].id != a.git.head {
		t.Fatal("no selection after the commit disappeared", selected())
	}
}

func TestReviewRefreshKeepsFocus(t *testing.T) {
	root, run := gitFixture(t)
	name := filepath.Join(root, "staged.txt")
	must(t, os.WriteFile(name, []byte("one\n"), 0644))
	run("add", ".")
	run("commit", "-qm", "add")
	must(t, os.WriteFile(name, []byte("two\n"), 0644))
	run("add", ".")
	for _, unified := range []bool{true, false} {
		a := historyApp(t, root)
		a.prefs.GitGutter = unified
		wait := func() {
			t.Helper()
			for end := time.Now().Add(10 * time.Second); a.git.requested || a.git.result != nil || a.review != nil && a.review.loading != nil; {
				a.pollGit(time.Now())
				a.pollReview()
				if time.Now().After(end) {
					t.Fatal("review timed out")
				}
				time.Sleep(time.Millisecond)
			}
		}
		a.toggleGitView()
		a.openReview(entry{name: "staged.txt", staged: true})
		wait()
		a.focus = a.reviewFocus()
		want := a.focus
		old := a.review
		must(t, os.WriteFile(name, []byte(fmt.Sprint("three ", unified, "\n")), 0644))
		run("add", ".")
		a.checkDisk()
		wait()
		if a.review == nil || a.review == old || a.focus != want {
			t.Fatal("lost review focus", unified, a.focus, want)
		}
		a.closeReview()
	}
}

func TestGitHistoryHoldsRows(t *testing.T) {
	root, run := gitFixture(t)
	for _, s := range []string{"apple", "banana", "apple banana"} {
		run("commit", "--allow-empty", "-qm", s)
	}
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	graph := a.history
	press(a, "F", ctrl)
	a.typed("apple")
	if a.history != graph || len(a.history.rows) == 0 {
		t.Fatal("cleared the graph before the results arrived")
	}
	a.chooseHistory(0, -1, false)
	if a.inspection() != nil {
		t.Fatal("opened a stale row")
	}
	waitHistory(t, a)
	first := a.history
	if first.graph != graph || len(first.rows) != 2 {
		t.Fatal(first.rows)
	}

	// Each keystroke restarts the pause and replaces the waiting search.
	a.typed("x")
	waiting := a.history.pending
	deadline := waiting.labelAt
	a.typed("y")
	next := a.history.pending
	if a.history != first || len(a.history.rows) != 2 || next == waiting || next.labelAt.Before(deadline) {
		t.Fatal("lost results between keystrokes")
	}
	a.pollGitProgress(next.labelAt.Add(-time.Millisecond))
	if a.history != first {
		t.Fatal("cleared results too early")
	}
	a.pollGitProgress(next.labelAt)
	if a.history != next || len(a.history.rows) != 0 || a.history.pending != nil {
		t.Fatal("old results stayed after the pause")
	}
	waitHistory(t, a)
	if len(a.history.rows) != 0 {
		t.Fatal(a.history.rows)
	}

	press(a, "A", ctrl)
	a.typed("banana")
	waitHistory(t, a)
	shown := a.history
	a.checkDisk()
	for a.git.requested || a.git.result != nil {
		a.pollGit(time.Now())
	}
	if a.history != shown || a.history.pending == nil || len(a.history.rows) != 2 {
		t.Fatal("refresh cleared the results")
	}
	// Leave the search while the refreshed graph is still loading.
	press(a, "Escape", 0)
	press(a, "Escape", 0)
	waitHistory(t, a)
	if a.history.graph != nil || a.history == graph || len(a.history.rows) < 3 {
		t.Fatal("didn't return to the refreshed graph", len(a.history.rows))
	}
}

func TestGitHistoryHighlights(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.clip = box{0, 0, 1000, 100}
	a.small.glyphs = map[rune]glyph{}
	for r := rune(' '); r < 127; r++ {
		a.small.glyphs[r] = glyph{advance: 6, at: box{x: 1000 + int(r), w: 1, h: 1}}
	}
	a.small.glyphs['…'] = glyph{advance: 6, at: box{x: 1000 + '…', w: 1, h: 1}}
	// Put brackets around the characters painted in the match color.
	painted := func(subject, query string, width int) string {
		a.list, a.clip.w = a.list[:0], width
		q := parseHistoryQuery(query)
		a.historySubject(&a.small, 0, 20, subject, matchOptions{IgnoreCase: true}.compile(q.text))
		var s strings.Builder
		gold := false
		for _, q := range a.list {
			if on := q.color == a.searchHit; on != gold {
				gold = on
				s.WriteByte("]["[map[bool]int{true: 1}[on]])
			}
			s.WriteRune(rune(q.u - 1000))
		}
		if gold {
			s.WriteByte(']')
		}
		return s.String()
	}
	a.palette = &palette{gold: 1, fg: 2, dim: 3}
	for _, tc := range []struct {
		subject, query, want string
		width                int
	}{
		{"Fix fixture", "fix", "[Fix] [fix]ture", 1000},
		{"Fix fixture", "author:me fixture", "Fix [fixture]", 1000},
		{"Fix fixture", "author:fix", "Fix fixture", 1000},
		{"Fix fixture", "body only", "Fix fixture", 1000},
		{"Fix fixture", "fixture", "Fix [fi]…", 6 * 8},
	} {
		if got := painted(tc.subject, tc.query, tc.width); got != tc.want {
			t.Errorf("%q in %q: got %q, want %q", tc.query, tc.subject, got, tc.want)
		}
	}
	id := strings.Repeat("abc123", 7)
	for query, want := range map[string]int{"": 0, "ABC": 3, "bc": 0, id[:20]: 7} {
		h := &gitHistory{match: matchOptions{IgnoreCase: true}.compile(query)}
		if got := h.matchedHash(id); got != want {
			t.Errorf("%q matched %d hash digits, want %d", query, got, want)
		}
	}
}

func TestGitHistorySearchClose(t *testing.T) {
	root, run := gitFixture(t)
	run("commit", "--allow-empty", "-qm", "topic")
	a := historyApp(t, root)
	clickX := func() {
		t.Helper()
		b := a.clearBox()
		if b.w == 0 {
			t.Fatal("no close button")
		}
		clickAt(a, b.x+b.w/2, b.y+b.h/2)
	}
	for _, view := range []string{"files", "panel", "changes"} {
		switch view {
		case "panel":
			a.toggleGraphPanel()
			waitGraph(t, a)
		case "changes":
			a.toggleGitView()
		}
		a.openHistorySearch()
		waitHistory(t, a)
		a.typed("topic")
		waitHistory(t, a)
		clickX()
		waitHistory(t, a)
		if a.history == nil || a.history.query.text != "" || a.focus != "historyQuery" {
			t.Fatal(view, "the first click did not just clear the text", a.focus)
		}
		a.checkDisk() // a refresh keeps the way back
		waitHistory(t, a)
		clickX()
		if a.history != nil || (a.gitView != nil) != (view == "changes") || a.graphPanelOpen() != (view == "panel") {
			t.Fatal(view, "the second click did not return to the previous view", a.focus)
		}
		if want := map[string]string{"files": "code", "panel": "graph", "changes": "tree"}[view]; a.focus != want {
			t.Fatal(view, a.focus)
		}
	}
}
