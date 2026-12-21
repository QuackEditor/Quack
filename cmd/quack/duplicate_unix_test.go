//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDuplicateFolderAndLinks(t *testing.T) {
	a := previewApp(t)
	p := func(name string) string { return filepath.Join(a.root, name) }
	must(t, os.MkdirAll(p("src.v1/sub/.git"), 0755))
	must(t, os.WriteFile(p("src.v1/sub/.hidden"), []byte("hello"), 0755))
	must(t, os.Symlink("../missing", p("src.v1/link")))
	a.rebuild()
	treeContext(t, a, "src.v1")
	clickTreeAction(t, a, 4)
	if a.field.at != len("src.v1 copy") || a.Expanded["src.v1"] {
		t.Fatal("folder treated as file")
	}
	a.typed("backup")
	press(a, "Return", 0)
	waitForCopy(t, a)
	if a.entries[a.treeSelect].name != "backup" {
		t.Fatal("did not select new folder", a.notice)
	}
	link, err := os.Readlink(p("backup/link"))
	must(t, err)
	info, err := os.Stat(p("backup/sub/.hidden"))
	must(t, err)
	if link != "../missing" || info.Size() != 5 || info.Mode()&0100 == 0 {
		t.Fatal("link or hidden executable not preserved")
	}
	if _, err := os.Stat(p("backup/sub/.git")); !os.IsNotExist(err) {
		t.Fatal("copied git metadata", err)
	}
	must(t, unix.Mkfifo(p("src.v1/pipe"), 0600))
	treeContext(t, a, "src.v1")
	clickTreeAction(t, a, 4)
	press(a, "Return", 0)
	waitForCopy(t, a)
	if !strings.Contains(a.notice, "special file") {
		t.Fatal(a.notice)
	}
	for _, e := range a.entries {
		if strings.HasPrefix(e.name, ".quack-copy-") || e.name == "src.v1 copy" {
			t.Fatal("partial copy left behind")
		}
	}
}
