package main

import (
	"context"
	"os"
	"path/filepath"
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

func TestCompareFileWithBOM(t *testing.T) {
	for _, remote := range []bool{false, true} {
		a := previewApp(t)
		root := a.root
		if remote {
			r, url := sshFixture(t)
			root = r
			a = scrollApp()
			a.session = sshOpen(t, url)
		}
		for _, tc := range []struct{ draft, disk, notice, original string }{
			{"id\nx\n", utf8BOM + "id\nx\n", "Files are identical", ""},
			{utf8BOM + "id\nx\n", utf8BOM + "id\nx\n", "Files are identical", ""},
			{"id\nx\n", utf8BOM + "id\ny\n", "", "y\n"},
			{"id\nx\n", utf8BOM + "key\nx\n", "", "key\n"},
			{"id\n", utf8BOM + utf8BOM + "id\n", "", utf8BOM + "id\n"},
			{"", utf8BOM, "Files are identical", ""},
		} {
			must(t, os.WriteFile(filepath.Join(root, "draft.csv"), []byte(tc.draft), 0600))
			must(t, os.WriteFile(filepath.Join(root, "disk.csv"), []byte(tc.disk), 0600))
			a.open("draft.csv")
			a.startCompare(compareSpec{compareFile, "disk.csv"})
			awaitScan(t, a)
			if a.notice != tc.notice || a.originalLines() != tc.original {
				t.Errorf("remote %v, %q with %q: %q %q", remote, tc.draft, tc.disk, a.notice, a.originalLines())
			}
			a.endComparison()
			a.removeTab(a.Active, true)
		}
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
