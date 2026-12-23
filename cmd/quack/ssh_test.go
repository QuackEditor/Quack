package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSSHURLs(t *testing.T) {
	for _, raw := range []string{"ssh:dev@host:/work/dir/", "ssh://dev@host/work/dir", "ssh:dev@host/work/./dir"} {
		r, err := parseSSH(raw)
		must(t, err)
		if r.url != "ssh://dev@host/work/dir" || r.root != "/work/dir" || r.title != "dir · SSH · dev@host" {
			t.Fatal(r)
		}
	}
	r, err := parseSSH("ssh://[::1]:2200/space%20and%20%23")
	must(t, err)
	if r.root != "/space and #" || !strings.HasSuffix(strings.Join(r.args, " "), "-p 2200 -- ::1") ||
		r.fileURL("x?#") != "ssh://[::1]:2200/space%20and%20%23/x%3F%23" {
		t.Fatal(r)
	}
	for _, raw := range []string{
		"ssh:", "ssh:///tmp", "ssh://host", "ssh://host:0/tmp", "ssh://host:65536/tmp",
		"ssh://-oProxyCommand=x/tmp", "ssh://-user@host/tmp", "ssh://a;cmd@host/tmp",
		"ssh://dev:secret@host/tmp", "ssh://host/tmp?secret", "ssh://host/tmp#secret",
		"ssh://host/a%00b", "ssh://host/a%0Ab", "ssh://host/%FF", "ssh://host:bad/tmp",
	} {
		if _, err := parseSSH(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(raw, err)
		}
	}
}

// Run the embedded helper against a real filesystem. The shim only replaces
// SSH transport, and executes the same remote shell command as OpenSSH.
func sshFixture(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX host for the remote end")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3 for the remote end")
	}
	bin := t.TempDir()
	shim := "#!/bin/sh\nfor last; do :; done\nexec /bin/sh -c \"$last\"\n"
	must(t, os.WriteFile(filepath.Join(bin, "ssh"), []byte(shim), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "project ' $HOME #1")
	must(t, os.Mkdir(root, 0700))
	return root, (&url.URL{Scheme: "ssh", Host: "test.invalid", Path: root}).String()
}

func sshOpen(t *testing.T, raw string) *session {
	t.Helper()
	s, _, err := openProject(raw)
	must(t, err)
	t.Cleanup(func() {
		if s.lock != nil {
			s.close()
		}
	})
	return s
}

func TestSSHProject(t *testing.T) {
	root, raw := sshFixture(t)
	alpha := filepath.Join(root, "alpha.go")
	must(t, os.WriteFile(alpha, []byte("package main\n"), 0700))
	must(t, os.Mkdir(filepath.Join(root, "src"), 0700))
	must(t, os.WriteFile(filepath.Join(root, "src/b.txt"), []byte("π needle\n"), 0600))
	must(t, os.Symlink(root, filepath.Join(root, "link")))
	s := sshOpen(t, raw)
	a := &app{session: s}
	a.rebuild()
	if len(a.entries) != 2 || a.entries[0] != (entry{name: "src", dir: true}) || a.entries[1].name != "alpha.go" {
		t.Fatal(a.entries)
	}
	s.Expanded["src"] = true
	a.rebuild()
	if len(a.entries) != 3 || a.entries[1] != (entry{name: "src/b.txt", depth: 1}) {
		t.Fatal(a.entries)
	}
	for _, path := range []string{"link/alpha.go", "../alpha.go", "/alpha.go", ".git/config"} {
		if d, err := s.remote.load(path, false, 0); err == nil {
			d.close()
			t.Fatal("opened unsafe path", path)
		}
	}
	s.Tabs = []*tab{{Name: "alpha.go"}, {Name: "src/b.txt"}}
	for _, tab := range s.Tabs {
		must(t, s.loadTab(tab))
	}
	d := s.doc()
	if !d.indent.Tabs || d.path != "alpha.go" || contents(d.root) != "package main\n" {
		t.Fatal(d.indent, d.path)
	}
	d.typeText("// saved\n", false)
	if !a.saveFiles(false) || !a.finishSave(true) || d.dirty() {
		t.Fatal(a.notice)
	}
	st, err := os.Stat(alpha)
	must(t, err)
	if st.Mode().Perm() != 0700 {
		t.Fatal(st.Mode())
	}
	d.set(point(0))
	d.typeText("// needle\n", false)
	out := make(chan result)
	go searchProject(context.Background(), raw, "needle", map[string]*tree{"alpha.go": d.root}, out, s.remote)
	var hits []result
	for v := range out {
		hits = append(hits, v)
	}
	if len(hits) != 2 || hits[0].path != "alpha.go" || hits[1].path != "src/b.txt" || hits[1].pos != 3 {
		t.Fatal(hits)
	}
	out = make(chan result)
	go quickSearch(context.Background(), raw, "sbt", out, s.remote)
	if v := <-out; v.path != "src/b.txt" {
		t.Fatal(v)
	}
	for range out {
		t.Error("extra result")
	}
	must(t, os.Remove(filepath.Join(root, "src/b.txt")))
	a.checkDisk()
	if !s.Tabs[1].missing || s.doc() != d {
		t.Fatal("tab refresh")
	}
	must(t, s.persist())
	s.close()
	s.lock = nil
	s = sshOpen(t, strings.Replace(raw, "ssh://test.invalid", "ssh:test.invalid:", 1)+"/")
	must(t, s.loadTab(s.current()))
	d = s.doc()
	if contents(d.root) != "// needle\n// saved\npackage main\n" || !d.dirty() {
		t.Fatal("missing draft", contents(d.root), d.dirty())
	}
	body, err := os.ReadFile(alpha)
	must(t, err)
	if string(body) != "// saved\npackage main\n" {
		t.Fatal("draft written without Save")
	}
	must(t, os.WriteFile(alpha, []byte("external\n"), 0600))
	if err := d.save(); err == nil || !strings.Contains(err.Error(), "changed") || !d.dirty() {
		t.Fatal("stale revision", err)
	}
	body, err = os.ReadFile(alpha)
	must(t, err)
	if string(body) != "external\n" {
		t.Fatal("external edit overwritten")
	}
}

func TestSSHCreateRenameAndBinary(t *testing.T) {
	root, raw := sshFixture(t)
	s := sshOpen(t, raw)
	for _, q := range []sshRequest{{Op: "newFolder", Name: "src"}, {Op: "newFile", Name: "src/empty"}} {
		_, err := s.remote.call(q, nil, nil)
		must(t, err)
		if _, err = s.remote.call(q, nil, nil); err == nil {
			t.Fatal("overwrote", q.Name)
		}
	}
	data := bytes.Repeat([]byte{0, '\n', 0xff, '{', '}'}, 90000)
	name := "src/data"
	must(t, os.WriteFile(filepath.Join(root, name), data, 0600))
	s.Tabs = []*tab{{Name: name}}
	must(t, s.loadTab(s.current()))
	d := s.doc()
	if !d.binary() || contents(d.root) != string(data) {
		t.Fatal("binary transfer")
	}
	if runtime.GOOS == "linux" {
		if err := s.rename(name, "empty"); err == nil {
			t.Fatal("rename replaced destination")
		}
		must(t, s.rename(name, "other"))
		must(t, s.rename("src", "dir"))
		name = "dir/other"
	}
	d.apply([]change{{0, 1, "X"}}, false)
	must(t, d.save())
	data[0] = 'X'
	got, err := os.ReadFile(filepath.Join(root, name))
	must(t, err)
	if !bytes.Equal(data, got) || d.dirty() {
		t.Fatal("binary save")
	}
	if _, err = s.stat("absent"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSSHInterruptedSave(t *testing.T) {
	root, raw := sshFixture(t)
	file := filepath.Join(root, "safe")
	must(t, os.WriteFile(file, []byte("original"), 0600))
	s := sshOpen(t, raw)
	st, err := s.stat("safe")
	must(t, err)
	// Send only part of the promised payload, then disconnect.
	c := s.remote.conn
	q := sshRequest{Op: "save", Root: root, Name: "safe", Rev: st.(*sshFile).rev, Size: 100}
	must(t, json.NewEncoder(c.in).Encode(q))
	v, err := c.reply()
	must(t, err)
	must(t, v.problem())
	_, err = c.in.Write([]byte("partial"))
	must(t, err)
	c.close()
	s.remote.conn = nil
	entries, err := os.ReadDir(root)
	must(t, err)
	if len(entries) != 1 {
		t.Fatal("abandoned temporary file", entries)
	}
	d, err := s.remote.load("safe", false, 0)
	must(t, err)
	defer d.close()
	if contents(d.root) != "original" {
		t.Fatal("interrupted upload replaced file")
	}
}

func TestSSHUnreadableFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read every folder")
	}
	root, raw := sshFixture(t)
	private := filepath.Join(root, "private")
	must(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0600))
	must(t, os.Mkdir(private, 0))
	t.Cleanup(func() { os.Chmod(private, 0700) })
	s := sshOpen(t, raw)
	a := &app{session: s}
	a.rebuild()
	a.openEntry(0)
	if !a.Expanded["private"] || len(a.entries) != 2 {
		t.Fatal(a.Expanded, a.entries)
	}
	must(t, a.persist())
	s.close()
	s.lock = nil
	if s = sshOpen(t, raw); !s.Expanded["private"] {
		t.Fatal("expanded folder was not restored")
	}
}

// Run Python code before the remote helper to imitate another system.
func patchHelper(t *testing.T, code string) {
	old := sshHelper
	sshHelper = code + old
	t.Cleanup(func() { sshHelper = old })
}

func TestSSHSaveWithoutAttributes(t *testing.T) {
	root, raw := sshFixture(t)
	patchHelper(t, "import errno, os\ndef listxattr(*_): raise OSError(errno.ENOTSUP, 'xattr')\nos.listxattr = listxattr\n")
	path := filepath.Join(root, "file")
	must(t, os.WriteFile(path, []byte("hello"), 0640))
	d, err := sshOpen(t, raw).remote.load("file", false, 0)
	must(t, err)
	defer d.close()
	d.typeText("1", false)
	must(t, d.save())
	got, err := os.ReadFile(path)
	must(t, err)
	info, err := os.Stat(path)
	must(t, err)
	if string(got) != "1hello" || info.Mode().Perm() != 0640 {
		t.Fatalf("%q %v", got, info.Mode())
	}
}

func TestSSHWindowDuringSave(t *testing.T) {
	root, raw := sshFixture(t)
	gate := filepath.Join(t.TempDir(), "finish")
	t.Setenv("QUACK_TEST_GATE", gate)
	// Hold every save just before it is flushed.
	patchHelper(t, "import os, time\ndef fsync(fd):\n    while not os.path.exists(os.environ['QUACK_TEST_GATE']): time.sleep(0.01)\nos.fsync = fsync\n")
	for _, name := range []string{"saved.txt", "other.txt"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("old\n"), 0600))
	}
	a := scrollApp()
	a.session = sshOpen(t, raw)
	a.rebuild()
	a.open("saved.txt")
	a.keepPreview()
	d := a.doc()
	d.typeText("new ", false)
	if !a.saveFiles(false) {
		t.Fatal("no save started")
	}
	finish := func() { must(t, os.WriteFile(gate, nil, 0600)) }
	defer finish()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if files, err := os.ReadDir(root); err == nil && len(files) == 3 {
			break
		}
		if time.Now().After(end) {
			finish()
			t.Fatal("upload did not start")
		}
	}
	used := make(chan struct{})
	go func() {
		defer close(used)
		a.checkDisk()
		a.rebuild()
		a.open("other.txt")
	}()
	select {
	case <-used:
	case <-time.After(10 * time.Second):
		finish()
		<-used
		a.finishSave(true)
		t.Fatal("window waited for the save")
	}
	if a.saving == nil || a.activeName() != "other.txt" || contents(a.doc().root) != "old\n" {
		t.Fatal("could not open a file during the save", a.activeName(), a.notice)
	}
	if len(a.entries) != 2 {
		t.Fatal("listed the temporary file", a.entries)
	}
	finish()
	if !a.finishSave(true) || d.dirty() {
		t.Fatal(a.notice)
	}
	got, err := os.ReadFile(filepath.Join(root, "saved.txt"))
	must(t, err)
	if string(got) != "new old\n" {
		t.Fatalf("%q", got)
	}
}

func TestSSHSaveAfterLostConnection(t *testing.T) {
	root, raw := sshFixture(t)
	path := filepath.Join(root, "file")
	must(t, os.WriteFile(path, []byte("old"), 0600))
	s := sshOpen(t, raw)
	d, err := s.remote.load("file", false, 0)
	must(t, err)
	defer d.close()
	d.typeText("1", false)
	must(t, d.save())
	must(t, s.remote.saves.conn.in.Close())
	d.typeText("2", false)
	must(t, d.save())
	got, err := os.ReadFile(path)
	must(t, err)
	if string(got) != "12old" {
		t.Fatalf("%q", got)
	}
}

func TestSSHBoundedErrors(t *testing.T) {
	c := &sshConn{}
	data := bytes.Repeat([]byte("connection failed\n"), 4096)
	for i := 0; i < 10; i++ {
		n, err := c.stderr.Write(data)
		must(t, err)
		if n != len(data) || len(c.stderr) > 4096 {
			t.Fatal("stderr should be drained with bounded storage", n, len(c.stderr))
		}
	}
	if !strings.HasPrefix(c.failure(errors.New("EOF")).Error(), "SSH: connection failed") {
		t.Fatal("lost SSH diagnostic")
	}
}

// A hostile server can ignore the request and never stop answering.
func TestSSHEndlessSearch(t *testing.T) {
	old := sshSearchTotal
	sshSearchTotal = 1 << 20
	t.Cleanup(func() { sshSearchTotal = old })
	for name, chunk := range map[string]string{
		"line":    `b"x" * 4096`,
		"skipped": `b'{"Name":"../x"}\n' * 256`,
		"drafts":  `b'{"Name":"draft"}\n' * 256`,
	} {
		t.Run(name, func(t *testing.T) {
			_, raw := sshFixture(t)
			patchHelper(t, "import sys\nwhile True: sys.stdout.buffer.write("+chunk+")\n")
			r, err := parseSSH(raw)
			must(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			out := make(chan result, 8)
			go searchProject(ctx, raw, "needle", map[string]*tree{"draft": tiny("")}, out, r)
			var got []result
			for v := range out {
				got = append(got, v)
			}
			if len(got) != 1 || !strings.Contains(got[0].problem, "too much data") {
				t.Fatalf("%+v", got)
			}
		})
	}
}

// The longest path the server can open still fits when JSON escapes it.
func TestSSHSearchLongPath(t *testing.T) {
	root, raw := sshFixture(t)
	name := strings.Repeat(strings.Repeat("é", 120)+"/", 14) + "file"
	must(t, os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0700))
	must(t, os.WriteFile(filepath.Join(root, name), []byte("needle"+strings.Repeat("\xff", 200)), 0600))
	r, err := parseSSH(raw)
	must(t, err)
	var got []string
	must(t, r.search(context.Background(), "needle", func(v sshReply) bool {
		got = append(got, v.Name)
		return true
	}))
	if len(got) != 1 || got[0] != name {
		t.Fatalf("%q", got)
	}
}

func TestSSHEndlessReply(t *testing.T) {
	_, raw := sshFixture(t)
	patchHelper(t, "import sys\nwhile True: sys.stdout.buffer.write(b'x' * 65536)\n")
	r, err := parseSSH(raw)
	must(t, err)
	t.Cleanup(r.close)
	if _, err = r.list(nil); !errors.Is(err, errSSHTooMuch) {
		t.Fatal(err)
	}
	if r.conn != nil {
		t.Fatal("kept a connection with an unread reply")
	}
}

func TestSSHLargeDownload(t *testing.T) {
	root, raw := sshFixture(t)
	old := askDownloadSize
	askDownloadSize = 8
	t.Cleanup(func() { askDownloadSize = old })
	path := filepath.Join(root, "big")
	must(t, os.WriteFile(path, []byte("0123456789"), 0600))
	must(t, os.WriteFile(filepath.Join(root, "small"), []byte("12345678"), 0600))
	s := sshOpen(t, raw)
	a := scrollApp()
	a.session, a.w, a.h = s, 900, 500
	asked := func(size int64) {
		t.Helper()
		if a.dialog != "download" || a.download == nil || a.download.size != size || a.closeFocus != closeCancel {
			t.Fatal("expected a confirmation", a.dialog, a.download, a.notice)
		}
	}

	a.open("small")
	if a.dialog != "" || a.doc() == nil {
		t.Fatal("asked about a small file", a.notice)
	}
	conn := s.remote.conn
	a.open("big")
	asked(10)
	a.key(event{key: "Escape"})
	if a.dialog != "" || a.activeName() != "small" || len(a.Tabs) != 1 {
		t.Fatal("cancel opened the file")
	}
	a.open("big")
	asked(10)
	a.key(event{key: "Tab"})
	a.key(event{key: "Return"})
	if a.dialog != "" || a.activeName() != "big" || contents(a.doc().root) != "0123456789" {
		t.Fatal("download failed", a.notice)
	}
	if s.remote.conn != conn {
		t.Fatal("asking dropped the connection")
	}

	// A little growth is fine. A much larger file asks again, but only after
	// an explicit refresh, and keeps the open contents until then.
	must(t, os.WriteFile(path, []byte("0123456789abc"), 0600))
	a.checkDisk()
	if contents(a.doc().root) != "0123456789abc" {
		t.Fatal("did not reload", a.notice)
	}
	must(t, os.WriteFile(path, bytes.Repeat([]byte("x"), 30), 0600))
	a.checkDisk()
	if a.dialog != "" || contents(a.doc().root) != "0123456789abc" {
		t.Fatal("focus should not ask or download")
	}
	a.key(event{ctrl: true, key: "R"})
	asked(30)
	clickPart(a, closeSave)
	if a.dialog != "" || a.doc().root.len() != 30 || a.current().problem != "" {
		t.Fatal("refresh failed", a.notice)
	}

	// Consent survives a restart. Without it, the restored tab asks.
	must(t, s.persist())
	for _, accepted := range []int64{30, 0} {
		tab := a.current()
		tab.doc.close()
		tab.doc, tab.Accepted = nil, accepted
		a.loadProject("")
		if accepted > 0 {
			if a.dialog != "" || a.doc() == nil {
				t.Fatal("asked twice", a.notice)
			}
			continue
		}
		asked(30)
		if a.focus != "dialog" {
			t.Fatal("lost dialog focus")
		}
	}
	a.dialogAction(closeSave)
	if a.doc() == nil || a.doc().root.len() != 30 {
		t.Fatal("restored tab did not load", a.notice)
	}
}
