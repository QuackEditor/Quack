//go:build netbsd || openbsd || (linux && bsdrename)

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func requireBytes(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != want {
		t.Fatalf("%s: got %q, want %q", path, data, want)
	}
}

func TestRenameExclusiveTree(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "lib")
	must(t, os.MkdirAll(src+"/.git/empty", 0750))
	must(t, os.WriteFile(src+"/.env", []byte("value"), 0600))
	must(t, os.Link(src+"/.env", src+"/other"))
	must(t, os.Symlink("../missing", src+"/link"))
	before, err := os.Stat(src + "/.env")
	must(t, err)
	must(t, renameExclusive(src, dst))
	requireBytes(t, dst+"/.env", "value")
	after, err := os.Stat(dst + "/other")
	must(t, err)
	empty, err := os.Stat(dst + "/.git/empty")
	must(t, err)
	link, err := os.Readlink(dst + "/link")
	must(t, err)
	left, err := os.ReadDir(root)
	must(t, err)
	if len(left) != 1 || link != "../missing" || !os.SameFile(before, after) ||
		!empty.IsDir() || empty.Mode().Perm() != 0750 {
		t.Fatal(left, link, empty, after)
	}
}

func TestRenameCollisions(t *testing.T) {
	for _, a := range []string{"file", "dir", "symlink"} {
		for _, b := range []string{"file", "dir", "symlink"} {
			t.Run(a+"-"+b, func(t *testing.T) {
				root := t.TempDir()
				makeEntry := func(name, kind string) os.FileInfo {
					switch kind {
					case "dir":
						must(t, os.Mkdir(name, 0700))
					case "file":
						must(t, os.WriteFile(name, []byte(name), 0600))
					case "symlink":
						must(t, os.Symlink("missing", name))
					}
					s, err := os.Lstat(name)
					must(t, err)
					return s
				}
				src, dst := root+"/src", root+"/dst"
				old, existing := makeEntry(src, a), makeEntry(dst, b)
				if err := renameExclusive(src, dst); !errors.Is(err, os.ErrExist) {
					t.Fatal(err)
				}
				for name, want := range map[string]os.FileInfo{src: old, dst: existing} {
					info, err := os.Lstat(name)
					must(t, err)
					if !os.SameFile(want, info) {
						t.Fatal("replaced", name)
					}
				}
			})
		}
	}
}

func TestRenameConcurrent(t *testing.T) {
	for _, dir := range []bool{false, true} {
		root := t.TempDir()
		path := func(name string) string { return filepath.Join(root, name) }
		start := make(chan struct{})
		out := make(chan string, 2)
		suffix := ""
		if dir {
			suffix = "/data"
		}
		for _, name := range []string{"one", "two"} {
			if dir {
				must(t, os.Mkdir(path(name), 0700))
			}
			must(t, os.WriteFile(path(name)+suffix, []byte(name), 0600))
			go func(name string) {
				<-start
				if renameExclusive(path(name), path("final")) == nil {
					out <- name
				} else {
					out <- ""
				}
			}(name)
		}
		close(start)
		winner := <-out + <-out
		loser := map[string]string{"one": "two", "two": "one"}[winner]
		if loser == "" {
			t.Fatal("expected a single winner", winner)
		}
		requireBytes(t, path("final")+suffix, winner)
		requireBytes(t, path(loser)+suffix, loser)
		if _, err := os.Lstat(path(winner)); !os.IsNotExist(err) {
			t.Fatal("old name survived", err)
		}
	}
}

func TestMovePreflightAndRecovery(t *testing.T) {
	root := t.TempDir()
	src, dst := root+"/src", root+"/lib"
	must(t, os.Mkdir(src, 0700))
	must(t, os.WriteFile(src+"/a", []byte("original"), 0600))
	must(t, unix.Mkfifo(src+"/pipe", 0600))
	if err := renameExclusive(src, dst); err == nil || !strings.Contains(err.Error(), "pipe") {
		t.Fatal("special file not identified", err)
	}
	items, err := os.ReadDir(root)
	must(t, err)
	if len(items) != 1 {
		t.Fatal("preflight changed the tree")
	}
	must(t, os.Remove(src+"/pipe"))
	handle, err := os.Open(root)
	must(t, err)
	defer handle.Close()
	fd := int(handle.Fd())
	parent, err := statEntry(fd, ".")
	must(t, err)
	plan, err := scanMove(fd, "src", parent)
	must(t, err)
	// Replace a child after preflight. Keep its old inode alive.
	must(t, os.Rename(src+"/a", root+"/old"))
	must(t, os.WriteFile(src+"/a", []byte("replacement"), 0600))
	err = plan.publish(fd, fd, src, dst)
	if err == nil || !strings.Contains(err.Error(), "RECOVER.txt") {
		t.Fatal("missing recovery details", err)
	}
	dirs, err := filepath.Glob(root + "/.quack-move-*")
	must(t, err)
	if len(dirs) != 1 {
		t.Fatal(dirs)
	}
	requireBytes(t, root+"/old", "original")
	requireBytes(t, dirs[0]+"/original/a", "replacement")
	note, err := os.ReadFile(dirs[0] + "/RECOVER.txt")
	must(t, err)
	if !strings.Contains(string(note), src) || !strings.Contains(string(note), dst) {
		t.Fatal("missing recovery paths")
	}
	// A later attempt must not clean up the interrupted move.
	must(t, os.WriteFile(src, []byte("new"), 0600))
	if err := renameExclusive(src, dst); !os.IsExist(err) {
		t.Fatal(err)
	}
	requireBytes(t, dirs[0]+"/original/a", "replacement")
}

func TestMoveChildCollision(t *testing.T) {
	root := t.TempDir()
	must(t, os.Mkdir(root+"/src", 0700))
	must(t, os.WriteFile(root+"/src/main.go", []byte("original"), 0600))
	handle, err := os.Open(root)
	must(t, err)
	defer handle.Close()
	fd := int(handle.Fd())
	parent, err := statEntry(fd, ".")
	must(t, err)
	e, err := scanMove(fd, "src", parent)
	must(t, err)
	must(t, e.claim(fd, "src", fd, "lib"))
	must(t, os.WriteFile(root+"/lib/main.go", []byte("competitor"), 0600))
	if err := e.populate(fd, "src", fd, "lib"); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	requireBytes(t, root+"/src/main.go", "original")
	requireBytes(t, root+"/lib/main.go", "competitor")
}
