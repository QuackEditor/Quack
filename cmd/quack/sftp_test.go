package main

import (
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
)

type testSFTPPipe struct {
	io.Reader
	io.WriteCloser
}

func TestSFTPSubsystem(t *testing.T) {
	if os.Getenv("QUACK_SFTP_SERVER") == "" {
		return
	}
	server, err := sftp.NewServer(testSFTPPipe{os.Stdin, os.Stdout})
	must(t, err)
	if err = server.Serve(); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	server.Close()
}

func sftpFixture(t *testing.T, scheme string) (string, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX SSH shim")
	}
	bin, root := t.TempDir(), filepath.Join(t.TempDir(), "project #1 ' $HOME")
	must(t, os.Mkdir(root, 0700))
	exe, err := os.Executable()
	must(t, err)
	log := filepath.Join(bin, "log")
	t.Setenv("QUACK_SFTP_LOG", log)
	t.Setenv("QUACK_SFTP_EXE", exe)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	must(t, os.WriteFile(filepath.Join(bin, "ssh"), []byte(`#!/bin/sh
for last; do :; done
case "$last" in
 sftp)
 echo sftp >>"$QUACK_SFTP_LOG"
 export QUACK_SFTP_SERVER=1
 unset QUACK_TEST_JOBS
 exec "$QUACK_SFTP_EXE" -test.run '^TestSFTPSubsystem$'
 ;;
 *)
 echo shell >>"$QUACK_SFTP_LOG"
 if [ "$QUACK_DENY" ]; then echo "Permission denied" >&2; exit 255; fi
 PATH=/nonexistent exec /bin/sh -c "$last"
 ;;
esac
`), 0700))
	return root, (&url.URL{Scheme: scheme, Host: "test.invalid:2200", User: url.User("dev"), Path: root}).String(), log
}

func TestSFTPEdit(t *testing.T) {
	for _, scheme := range []string{"sftp", "ssh"} {
		t.Run(scheme, func(t *testing.T) {
			root, raw, log := sftpFixture(t, scheme)
			file := filepath.Join(root, "note")
			must(t, os.WriteFile(file, []byte("hello"), 0750))
			must(t, os.Mkdir(filepath.Join(root, "src"), 0700))
			must(t, os.Symlink(root, filepath.Join(root, "link")))
			s := sshOpen(t, raw)
			r := s.remote
			if !r.sftp.Load() || !strings.Contains(s.title(), " · SFTP · ") || len(r.initial) != 2 || r.initial[0].name != "src" {
				t.Fatal(s.title(), r.initial)
			}
			args := r.conn.cmd.Args
			if !slices.Contains(args, "-s") || args[len(args)-1] != "sftp" || strings.Contains(strings.Join(args, " "), root) {
				t.Fatal(args)
			}
			checkSSHOptions(t, args[:len(args)-1])
			if recent, ok := recentLocation(raw); !ok || recent.root != raw || !recent.remote {
				t.Fatal(recent)
			}
			if timelineRelative(raw, r.fileURL("a #b")) != "a #b" {
				t.Fatal(raw)
			}
			for _, bad := range []string{"link/note", "../note", ".git/config", "/note", "src/../note"} {
				if _, e := r.call(sshRequest{Op: "stat", Name: bad}, nil, nil); e == nil {
					t.Fatal(bad)
				}
			}
			s.Tabs = []*tab{{Name: "note"}}
			must(t, s.loadTab(s.Tabs[0]))
			d := s.doc()
			d.typeText("my ", false)
			must(t, d.save())
			stat, err := r.tabStats(s.Tabs)
			must(t, err)
			info, err := stat("note")
			must(t, err)
			if !sameFile(d.disk, info) {
				t.Fatal("save appeared stale")
			}
			st, err := os.Stat(file)
			must(t, err)
			if st.Mode().Perm() != 0750 {
				t.Fatal(st.Mode())
			}
			data, err := os.ReadFile(file)
			must(t, err)
			if string(data) != "my hello" {
				t.Fatal(string(data))
			}
			must(t, os.WriteFile(file, []byte("external"), 0600))
			must(t, os.Chtimes(file, st.ModTime(), st.ModTime()))
			d.typeText("!", false)
			if err = d.save(); !errors.Is(err, errSFTPChanged) {
				t.Fatal(err)
			}
			info, err = s.stat("note")
			must(t, err)
			if sameFile(d.disk, info) {
				t.Fatal("refresh missed a conflicting save")
			}
			data, err = os.ReadFile(file)
			must(t, err)
			if string(data) != "external" {
				t.Fatal(string(data))
			}
			var got atomic.Int64
			if _, e := r.fetch(t.Context(), "note", 2, &got); e == nil || got.Load() != 0 {
				t.Fatal(e)
			}
			f, e := r.fetch(t.Context(), "note", 8, &got)
			must(t, e)
			defer os.Remove(f.path)
			if got.Load() != 8 {
				t.Fatal(got.Load())
			}
			_, err = r.call(sshRequest{Op: "newContent", Name: "src/sub/file", Parents: true, Size: d.root.len()}, nil, d.root)
			must(t, err)
			for _, q := range []sshRequest{
				{Op: "newFolder", Name: "dir"},
				{Op: "newFile", Name: "dir/empty"},
				{Op: "rename", Name: "dir/empty", To: "α.go"},
			} {
				_, err = r.call(q, nil, nil)
				must(t, err)
			}
			rows, err := r.list(map[string]bool{"dir": true})
			must(t, err)
			if len(rows) != 4 || rows[1].name != "dir/α.go" {
				t.Fatal(rows)
			}
			if _, err = r.call(sshRequest{Op: "newFile", Name: "note"}, nil, nil); !errors.Is(err, os.ErrExist) {
				t.Fatal(err)
			}
			a := &app{session: s}
			if !a.searchOffline() {
				t.Fatal("expected local search")
			}
			approval := remoteApproval(r)
			must(t, os.MkdirAll(filepath.Dir(approval), 0700))
			must(t, os.WriteFile(approval, []byte(r.authority()), 0600))
			a.autoRemote()
			if a.setups[r] != nil {
				t.Fatal("SFTP started remote setup")
			}
			a.promptTrash(entry{name: "dir", dir: true})
			if a.trash == nil || a.trash.sftp != r {
				t.Fatal("missing SFTP confirmation")
			}
			must(t, a.trash.move(s, preferences{}, nil))
			matches, err := filepath.Glob(filepath.Join(root, ".quack-trash", "*", "dir", "α.go"))
			must(t, err)
			if len(matches) != 1 {
				t.Fatal(matches)
			}
			calls, err := os.ReadFile(log)
			must(t, err)
			if strings.Count(string(calls), "shell") != map[string]int{"ssh": 1, "sftp": 0}[scheme] {
				t.Fatal(string(calls))
			}
		})
	}
}

func TestSFTPNoAuthFallback(t *testing.T) {
	_, raw, log := sftpFixture(t, "ssh")
	t.Setenv("QUACK_DENY", "1")
	if _, _, err := openProject(raw); err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(log)
	must(t, err)
	if string(calls) != "shell\n" {
		t.Fatal(string(calls))
	}
}
