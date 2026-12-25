package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func awaitScan(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.scanning != nil {
		if time.Now().After(deadline) {
			a.cancelScan()
			t.Fatal("scan timeout")
		}
		a.pollScan()
		time.Sleep(time.Millisecond)
	}
}
func TestInlineCompare(t *testing.T) {
	a := previewApp(t)
	a.openMode("b.go", false)
	a.typed("tab ")
	other := a.doc()
	a.openMode("a.go", false)
	a.typed("mine ")
	d := a.doc()
	for _, tc := range []struct {
		kind           commandID
		name, expected string
	}{
		{compareTab, "b.go", "tab hello world\n"},
		{compareFile, "b.go", "hello world\n"},
		{compareSave, "", "hello world\n"},
	} {
		a.startCompare(compareSpec{tc.kind, tc.name})
		awaitScan(t, a)
		if a.comparison == nil || a.originalLines() != tc.expected {
			t.Fatal(tc, a.notice, a.originalLines())
		}
		if contents(d.root) != "mine hello world\n" || contents(other.root) != "tab hello world\n" {
			t.Fatal("comparison edited a draft")
		}
		press(a, "Escape", 0)
		if a.comparison != nil || len(a.changes.hunks) != 0 {
			t.Fatal("close")
		}
	}
	a.startCompare(compareSpec{compareTab, "b.go"})
	awaitScan(t, a)
	other.typeText("changed", false)
	a.pollDiff(time.Now())
	if a.comparison != nil || !strings.Contains(a.notice, "Refresh") {
		t.Fatal("stale comparison")
	}
}

func TestCompareFileWithoutTab(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.runCommand(command{id: compareFile})
	press(a, "W", ctrl)
	if len(a.Tabs) != 0 || !a.quickCompare {
		t.Fatal("tab or file list", len(a.Tabs), a.quickCompare)
	}
	a.stopSearch()
	a.results = []result{{path: "b.go"}}
	s := a.sidebarList()
	clickAt(a, 65, s.origin()+s.stride/2)
	if a.comparison != nil || a.scanning != nil || a.quickCompare || a.notice != "Open a text file" {
		t.Fatal("compared without a file", a.quickCompare, a.notice)
	}
}

func TestTextHunks(t *testing.T) {
	ref := "first\r\nkeep\r\nold"
	g, err := compareText(context.Background(), []byte(ref), tiny("new\r\nkeep\r\nlast\n"))
	must(t, err)
	if len(g.hunks) != 2 || g.hunks[1].old != 2 || contents(g.before) != ref {
		t.Fatal(g.hunks)
	}
}
