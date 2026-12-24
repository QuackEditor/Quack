package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestKeepDiffTab(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, s string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(s), 0644)) }
	write("a.go", "package a\n")
	write("b.go", "package b\n")
	run("add", ".")
	run("commit", "-qm", "base")
	write("a.go", "package a\n\nvar x int\n")
	write("b.go", "package b\n\nvar y int\n")
	run("commit", "-qam", "change")
	a := historyApp(t, root)
	a.palette = &themes[0]
	a.open("a.go")
	open := len(a.Tabs)
	file := a.current()
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "change"), -1, false)
	waitHistory(t, a)
	v := a.inspection()
	s := a.sidebarList()
	click := func(i, clicks int) {
		a.inspectorPress(event{kind: evDown, button: 1, clicks: clicks, x: 60, y: s.origin() + v.fileRow(i)*s.stride + 4}, s, v)
	}
	// The second click can arrive before the comparison does.
	click(1, 1)
	click(1, 2)
	if len(a.Tabs) != open || !v.keep {
		t.Fatal("expected to keep the comparison once it loads")
	}
	waitHistory(t, a)
	if len(a.Tabs) != open+1 || !a.showingKept() || a.inspection() != v || a.guestFile() != "" || a.comparedFile() != "b.go" {
		t.Fatal("the comparison did not become a tab beside its commit")
	}
	kept, p := a.current(), a.revision
	if kept.title() != "b.go ("+v.id[:7]+")" {
		t.Fatal(kept.title())
	}
	// Another file is temporary again. Its tab can be kept too.
	click(0, 1)
	waitHistory(t, a)
	if a.showingKept() || a.guestFile() != "a.go" {
		t.Fatal("another file reused the kept tab")
	}
	click(1, 1)
	if a.revision != p || len(a.Tabs) != open+1 || !a.showingKept() {
		t.Fatal("expected the tab that is already open")
	}
	click(0, 1)
	waitHistory(t, a)
	a.guestPress(event{kind: evDown, button: 1, clicks: 2})
	if len(a.Tabs) != open+2 || a.comparedFile() != "a.go" {
		t.Fatal("double-clicking the tab did not keep it")
	}
	a.leaveInspection()
	a.tick()
	if a.inspection() != nil || !a.showingKept() || a.doc() == nil || !a.doc().readOnly {
		t.Fatal("going back closed the comparison")
	}
	a.switchTab(0)
	if a.revision != nil || a.current() != file || a.doc() != file.doc {
		t.Fatal("expected the file")
	}
	a.switchTab(open)
	a.tick()
	if a.current() != kept || a.revision != p {
		t.Fatal("expected the first comparison")
	}
	press(a, "S", ctrl)
	if a.dialog != "" || a.saving != nil {
		t.Fatal("saved a comparison")
	}
	// A comparison never opens as an ordinary file in the next session.
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	var saved session
	must(t, json.Unmarshal(data, &saved))
	if len(saved.Tabs) != open || saved.Active != open-1 || saved.Tabs[0].Name != "a.go" {
		t.Fatal("wrong tabs in the session", len(saved.Tabs), saved.Active)
	}
	press(a, "W", ctrl)
	if len(a.Tabs) != open+1 || a.revision == p {
		t.Fatal("the comparison did not close")
	}
}
