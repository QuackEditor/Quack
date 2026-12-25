package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveSelectionToFile(t *testing.T) {
	for _, remote := range []bool{false, true} {
		a := previewApp(t)
		root := a.root
		if remote {
			r, url := sshFixture(t)
			root = r
			must(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("hello world\n"), 0600))
			b := scrollApp()
			b.session = sshOpen(t, url)
			a = b
			a.rebuild()
		}
		a.open("a.go")
		d := a.doc()
		d.set(cursor{5, 0})
		a.selectionToFile(true)
		a.field.set("a.go")
		if a.finishCreate() == nil || contents(d.root) != "hello world\n" {
			t.Fatal("overwritten")
		}
		a.field.set("new.go")
		must(t, a.finishCreate())
		if contents(a.doc().root) != "hello" || contents(d.root) != " world\n" {
			t.Fatal("transfer")
		}
		a.typed("!")
		a.switchTab(0)
		press(a, "Z", ctrl)
		if contents(d.root) != "hello world\n" || contents(a.Tabs[1].doc.root) != "!hello" {
			t.Fatal("undo")
		}
		a.selectionToFile(false)
		a.field.set("copy.go")
		must(t, a.finishCreate())
		if contents(d.root) != "hello world\n" || contents(a.doc().root) != "hello" {
			t.Fatal("copy")
		}
		// Any other new file shows which permissions the umask leaves.
		must(t, os.WriteFile(filepath.Join(root, "plain"), nil, 0666))
		plain, err := os.Stat(filepath.Join(root, "plain"))
		must(t, err)
		for _, name := range []string{"new.go", "copy.go"} {
			info, err := os.Stat(filepath.Join(root, name))
			must(t, err)
			if info.Mode() != plain.Mode() {
				t.Errorf("remote %v: %s has mode %v, want %v", remote, name, info.Mode(), plain.Mode())
			}
		}
	}
}
