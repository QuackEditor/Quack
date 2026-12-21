package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreGitChange(t *testing.T) {
	root, run := gitFixture(t)
	name := "timeout.go"
	path := filepath.Join(root, name)
	write := func(text string) { must(t, os.WriteFile(path, []byte(text), 0600)) }
	write("timeout = 30\r\nunchanged\r\nend")
	run("add", name)
	run("commit", "-qm", "init")
	write("timeout = 60\r\nunchanged\r\nend")
	run("add", name)
	disk := "timeout = 80\r\nunchanged\r\nend"
	write(disk)
	a := scrollApp()
	a.session = &session{root: root, Width: 200}
	a.open(name)
	d := a.doc()
	defer d.close()
	defer a.changes.stop()
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	d.apply([]change{{10, 12, "90"}, {d.root.len() - 3, d.root.len(), "changed\n"}}, false)
	d.set(point(0))
	stagedBefore, err := gitObject(context.Background(), root, ":./"+name)
	must(t, err)
	original := contents(d.root)
	for _, staged := range []bool{false, true} {
		waitDiff(t, a)
		a.toggleChange()
		a.restoreChange(staged)
		awaitScan(t, a)
		want := "timeout = 30\r\nunchanged\r\nchanged\n"
		if staged {
			want = "timeout = 60\r\nunchanged\r\nchanged\n"
		}
		if got := contents(d.root); got != want {
			t.Fatalf("staged=%v %q %s", staged, got, a.notice)
		}
		press(a, "Z", ctrl)
		if contents(d.root) != original {
			t.Fatal("undo")
		}
	}
	d.set(point(d.root.start(2)))
	a.restoreChange(false)
	awaitScan(t, a)
	if contents(d.root) != "timeout = 90\r\nunchanged\r\nend" {
		t.Fatal("unterminated", contents(d.root), a.notice)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != disk {
		t.Fatal("changed disk")
	}
	stagedAfter, err := gitObject(context.Background(), root, ":./"+name)
	must(t, err)
	if stagedBefore != stagedAfter {
		t.Fatal("changed index")
	}
	d.set(point(0))
	write("external")
	a.restoreChange(true)
	awaitScan(t, a)
	if contents(d.root) != "timeout = 90\r\nunchanged\r\nend" {
		t.Fatal("stale edit")
	}
}
