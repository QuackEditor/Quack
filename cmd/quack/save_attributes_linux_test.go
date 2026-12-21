package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSaveMetadata(t *testing.T) {
	for _, name := range []string{"local", "ssh"} {
		t.Run(name, func(t *testing.T) {
			dir, url := t.TempDir(), ""
			if name == "ssh" {
				dir, url = sshFixture(t)
			}
			path := filepath.Join(dir, "file")
			must(t, os.WriteFile(path, []byte("hello"), 0751))
			if err := unix.Setxattr(path, "user.quack", []byte{0, 1, 2, 255}, 0); err == unix.ENOTSUP {
				t.Skip("no xattr support")
			} else {
				must(t, err)
			}
			must(t, unix.Setxattr(path, "user.empty", nil, 0))
			must(t, os.Chmod(path, 0750|os.ModeSticky))
			if _, err := exec.LookPath("setfacl"); err == nil {
				if err := exec.Command("setfacl", "-m", "u:65534:r", path).Run(); err != nil {
					t.Log(err)
				}
			}
			before, err := os.Stat(path)
			must(t, err)
			attrs := func() map[string]string {
				out := map[string]string{}
				for _, key := range []string{"user.quack", "user.empty", "system.posix_acl_access"} {
					var buf [1024]byte
					n, err := unix.Getxattr(path, key, buf[:])
					if err == unix.ENODATA && key == "system.posix_acl_access" {
						continue
					}
					must(t, err)
					out[key] = string(buf[:n])
				}
				return out
			}
			want := attrs()
			var d *document
			if url != "" {
				s := sshOpen(t, url)
				d, err = s.remote.load("file", false)
			} else {
				d, err = loadDoc(path)
			}
			must(t, err)
			defer d.close()
			d.typeText("edit", false)
			must(t, d.save())
			after, err := os.Stat(path)
			must(t, err)
			if before.Mode() != after.Mode() || os.SameFile(before, after) || !maps.Equal(want, attrs()) {
				t.Fatal("save changed metadata or skipped atomic replacement", before.Mode(), after.Mode())
			}
		})
	}
}
