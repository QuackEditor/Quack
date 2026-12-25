package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGitHistoryComparisons(t *testing.T) {
	root, run := gitFixture(t)
	add := func(name string) {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0644))
		run("add", ".")
		run("commit", "-qm", name)
	}
	add("start")
	run("branch", "topic")
	add("base.txt")
	run("switch", "-q", "topic")
	add("feature.txt")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	selectTarget := func(name, label string) {
		t.Helper()
		i := historyIndex(t, a, name)
		a.historyMenu(event{}, i, historyHit{ref: 0})
		for n := 0; n < a.treeMenu.count(); n++ {
			if a.treeMenu.action(n).label == label {
				a.chooseTreeAction(n)
				return
			}
		}
		t.Fatal("missing menu", label)
	}
	selectTarget("base.txt", "Select for Comparison")
	selectTarget("feature.txt", "Compare with Selected")
	waitHistory(t, a)
	v := a.inspection()
	if v == nil || v.comparison == nil || !v.comparison.branches() || !slices.Equal(v.paths, []string{"feature.txt"}) || a.overview() == nil {
		t.Fatal("merge base diff", v)
	}
	r := *v.comparison
	r.tips = true
	a.compareHistory(r, "feature.txt")
	waitHistory(t, a)
	v = a.inspection()
	if !slices.Equal(v.paths, []string{"base.txt", "feature.txt"}) || v.selected != 1 {
		t.Fatal("tip diff", v)
	}
	r.tips = false
	r.base.branch, r.target.branch = "", ""
	c, err := r.load(context.Background(), root)
	must(t, err)
	if !slices.Equal(c.paths, v.paths) {
		t.Fatal("two commits should compare directly")
	}
	run("switch", "--orphan", "unrelated")
	add("root2")
	r.base.branch, r.target.branch = "test/main", "unrelated"
	r.target.id, err = gitObject(context.Background(), root, "HEAD")
	must(t, err)
	if _, err = r.load(context.Background(), root); err == nil {
		t.Fatal("missing ancestor")
	}
	r.tips = true
	if _, err = r.load(context.Background(), root); err != nil {
		t.Fatal(err)
	}
}
func TestGitCompareFileAcrossRename(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	write("old.go", "a long line\nb\nc\nd\n")
	run("add", ".")
	run("commit", "-qm", "first")
	run("mv", "old.go", "new.go")
	write("new.go", "a long line\nchanged\nc\nd\n")
	run("commit", "-qam", "move")
	a := historyApp(t, root)
	a.loadHistory("new.go")
	waitHistory(t, a)
	if len(a.history.rows) != 2 {
		t.Fatal("rename fixture", a.history.rows)
	}
	a.revisionMenu(event{}, 1)
	a.chooseTreeAction(2)
	a.revisionMenu(event{}, 0)
	a.chooseTreeAction(3)
	waitHistory(t, a)
	p := a.revision
	if p == nil || p.leftPath != "old.go" || p.rightPath != "new.go" || !p.draft.readOnly || len(p.hunks) != 1 || len(a.Tabs) != 0 {
		t.Fatal("rename diff", p)
	}
}
