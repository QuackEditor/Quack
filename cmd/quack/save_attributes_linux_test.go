package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
				d, err = s.remote.load("file", false, 0)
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

func TestSaveSharedFile(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root to create another user's file")
	}
	for _, name := range []string{"local", "ssh"} {
		t.Run(name, func(t *testing.T) {
			dir, url := t.TempDir(), ""
			if name == "ssh" {
				dir, url = sshFixture(t)
				patchHelper(t, "import os\ndef fchown(*_): raise PermissionError(1, 'chown')\nos.fchown = fchown\n")
			}
			path := filepath.Join(dir, "file")
			must(t, os.WriteFile(path, []byte("hello"), 0664))
			must(t, os.Chown(path, 1, 1))
			before, err := os.Stat(path)
			must(t, err)
			var d *document
			if url != "" {
				d, err = sshOpen(t, url).remote.load("file", false, 0)
			} else {
				d, err = loadDoc(path)
			}
			must(t, err)
			defer d.close()
			if url == "" {
				// Capabilities belong to the thread. It ends with this test.
				runtime.LockOSThread()
				head := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
				var caps [2]unix.CapUserData
				must(t, unix.Capget(&head, &caps[0]))
				caps[0].Effective &^= 1 << unix.CAP_CHOWN
				must(t, unix.Capset(&head, &caps[0]))
			}
			for _, want := range []string{"1hello", "12hello"} {
				d.typeText(want[len(want)-6:len(want)-5], false)
				must(t, d.save())
				got, err := os.ReadFile(path)
				must(t, err)
				if string(got) != want || contents(d.root) != want {
					t.Fatalf("%q %q", got, contents(d.root))
				}
			}
			after, err := os.Stat(path)
			must(t, err)
			if !os.SameFile(before, after) || before.Mode() != after.Mode() {
				t.Fatal("replaced the shared file")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatal("left temporary files", files, err)
			}
		})
	}
}
