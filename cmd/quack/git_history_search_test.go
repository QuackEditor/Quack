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
	if v := a.inspection(); v == nil || len(v.paths) != 1 || v.paths[0] != "new.go" || a.revision == nil {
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
