package main

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSSHTransportPrivacy(t *testing.T) {
	root, raw := sshFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "note"), []byte("before"), 0600))
	s := sshOpen(t, strings.Replace(raw, "test.invalid", "dev@test.invalid:2200", 1))
	r := s.remote
	if r.controlDir == "" {
		t.Fatal("expected a private control directory")
	}
	st, err := os.Stat(r.controlDir)
	must(t, err)
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		t.Fatal("control directory accessible to other users", st.Mode())
	}
	socket := filepath.Join(r.controlDir, "c")
	must(t, os.WriteFile(socket, nil, 0600)) // stand in for the socket the shim doesn't create
	d, err := r.load("note", false)
	must(t, err)
	defer d.close()
	d.typeText("edit", false)
	must(t, d.save())

	// Inspect the command given to the transport, including the independent
	// upload connection. The project path belongs only in the JSON request.
	for _, tc := range []struct {
		conn   *sshConn
		socket string
	}{{r.conn, socket}, {r.saves.conn, "none"}} {
		args := tc.conn.cmd.Args[1:]
		if i := slices.Index(args, "-S"); i < 0 || i+1 == len(args) || args[i+1] != tc.socket {
			t.Fatal("unexpected SSH control socket", args)
		}
		if !slices.Contains(args, "-T") || strings.Contains(strings.Join(args, " "), filepath.Base(root)) {
			t.Fatal("unexpected terminal or project path in transport command", args)
		}
		checkSSHOptions(t, args[:len(args)-1])
	}
	if !slices.Contains(r.conn.cmd.Args, "-oControlPersist=no") {
		t.Fatal("control connection can survive the project")
	}
	a := &app{session: s}
	pane := a.terminalPane(1, root, false)
	args := pane.start.SSH
	if len(args) < 2 || args[0] != "-S" || args[1] != "none" || slices.Contains(args, "-T") {
		t.Fatal("terminal reused the file transport", args)
	}
	checkSSHOptions(t, args)
	if len(a.terminalPane(2, root, true).start.SSH) != 0 {
		t.Fatal("local terminal inherited SSH options")
	}
	a.term = &terminalPanel{sections: []*termSection{{tabs: []*termPane{pane}, active: pane}}}
	s.World = &world{Terminals: a.term.save()}
	must(t, s.persist())
	data, err := os.ReadFile(s.state)
	must(t, err)
	if !bytes.Contains(data, []byte("Terminals")) || bytes.Contains(data, []byte(r.controlDir)) || bytes.Contains(data, []byte("StrictHostKeyChecking")) {
		t.Fatal("expected saved terminal layout without SSH transport details")
	}
	s.close()
	s.lock = nil
	if _, err := os.Stat(r.controlDir); !errors.Is(err, os.ErrNotExist) || r.conn != nil || r.saves.conn != nil {
		t.Fatal("project close left SSH resources behind", err)
	}
}

func checkSSHOptions(t *testing.T, args []string) {
	t.Helper()
	for _, flag := range []string{"-a", "-x", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oClearAllForwardings=yes"} {
		if !slices.Contains(args, flag) {
			t.Fatalf("missing %s in %q", flag, args)
		}
	}
	end := []string{"-l", "dev", "-p", "2200", "--", "test.invalid"}
	if len(args) < len(end) || !slices.Equal(args[len(args)-len(end):], end) {
		t.Fatal("unexpected SSH destination", args)
	}
}

func TestSSHProjectFileScope(t *testing.T) {
	root, raw := sshFixture(t)
	r := sshOpen(t, raw).remote
	checkSSHFileScope(t, root, r)
	// The Python helper also refuses to rename the link itself.
	if _, err := r.call(sshRequest{Op: "rename", Name: "src/alias", To: "renamed"}, nil, nil); err == nil {
		t.Fatal("renamed a symlink")
	}
}

func checkSSHFileScope(t *testing.T, root string, r *sshProject) {
	t.Helper()
	for _, folder := range []string{"src", "src-copy", "src/.git", "../sibling"} {
		dir := filepath.Join(root, folder)
		must(t, os.Mkdir(dir, 0700))
		must(t, os.WriteFile(filepath.Join(dir, "note"), []byte("marker "+folder), 0600))
	}
	outside := filepath.Join(filepath.Dir(root), "sibling")
	must(t, os.Symlink(outside, filepath.Join(root, "src", "link")))
	must(t, os.Symlink(filepath.Join(outside, "note"), filepath.Join(root, "src", "alias")))
	entries, err := r.list(map[string]bool{"src": true, "src/.git": true, "src/link": true})
	must(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.name)
	}
	if !slices.Equal(names, []string{"src", "src/note", "src-copy"}) {
		t.Fatalf("unexpected project listing %q", names)
	}
	for _, query := range []string{"", "marker"} {
		var results []string
		must(t, r.search(t.Context(), query, func(v sshReply) bool {
			results = append(results, v.Name)
			return true
		}, matchOptions{Folder: "src"}))
		if !slices.Equal(results, []string{"src/note"}) {
			t.Fatalf("unexpected results for %q: %q", query, results)
		}
	}

	blocked := []string{"src/alias", "src/link/note", "src/.git/note", "../sibling/note"}
	files := append([]string{"src/note"}, blocked...)
	stats, err := r.call(sshRequest{Op: "stats", Files: files}, nil, nil)
	must(t, err)
	if stats.Files["src/note"].Rev == "" {
		t.Fatal("missing in-project file metadata")
	}
	for _, name := range blocked {
		if v, ok := stats.Files[name]; !ok || v.problem() == nil || v.Rev != "" || v.Size != 0 || v.Mtime != 0 {
			t.Fatalf("expected only an error for %s", name)
		}
		var dst bytes.Buffer
		if _, err := r.call(sshRequest{Op: "read", Name: name, Limit: 128}, &dst, nil); err == nil || dst.Len() != 0 {
			t.Fatalf("read returned data or succeeded for %s", name)
		}
	}
	for _, name := range []string{"src/link/note", "src/.git/note", "../sibling/note"} {
		if _, err := r.call(sshRequest{Op: "rename", Name: name, To: "renamed"}, nil, nil); err == nil {
			t.Fatalf("renamed %s", name)
		}
	}
	for _, dir := range []string{"src/link", "src/.git", "../sibling"} {
		for _, op := range []string{"newFile", "newFolder", "newContent"} {
			name := dir + "/" + op
			if op == "newContent" {
				name = dir + "/nested/" + op
			}
			q := sshRequest{Op: op, Name: name, Parents: true, Size: 1}
			if _, err := r.call(q, nil, tiny("x")); err == nil {
				t.Fatalf("%s allowed in %s", op, dir)
			}
		}
	}
	for _, dir := range []string{outside, filepath.Join(root, "src/.git")} {
		items, err := os.ReadDir(dir)
		must(t, err)
		if len(items) != 1 || items[0].Name() != "note" {
			t.Fatal("denied operation changed a protected directory")
		}
	}
	d, err := r.load("src/note", false)
	must(t, err)
	defer d.close()
	if contents(d.root) != "marker src" {
		t.Fatal("connection did not recover after rejected requests")
	}

	// A tab can outlive the directory it was opened from. Check the
	// independent upload connection as well as the listing/reading one.
	d.typeText("private draft ", false)
	must(t, os.Rename(filepath.Join(root, "src"), filepath.Join(root, "original")))
	must(t, os.Symlink(outside, filepath.Join(root, "src")))
	if d.save() == nil || !d.dirty() {
		t.Fatal("accepted save through a replaced parent or lost the draft")
	}
	data, err := os.ReadFile(filepath.Join(outside, "note"))
	must(t, err)
	if string(data) != "marker ../sibling" {
		t.Fatal("save changed a file outside the project")
	}
	must(t, os.Remove(filepath.Join(root, "src")))
	must(t, os.Rename(filepath.Join(root, "original"), filepath.Join(root, "src")))
	must(t, d.save())
}

func TestSSHSessionIsolation(t *testing.T) {
	root, _ := sshFixture(t)
	must(t, os.WriteFile(filepath.Join(root, "note"), []byte("saved"), 0600))
	must(t, os.Mkdir(filepath.Join(root, "sub"), 0700))
	dest := url.URL{Scheme: "ssh", User: url.User("dev"), Host: "test.invalid:2200", Path: root}
	s := sshOpen(t, dest.String())
	s.TerminalClipboard = true
	s.Tabs = []*tab{{Name: "note"}}
	must(t, s.loadTab(s.current()))
	s.doc().typeText("private draft ", false)
	must(t, s.persist())
	for _, change := range []string{"user", "host", "port", "folder", "local"} {
		t.Run(change, func(t *testing.T) {
			other := dest
			switch change {
			case "user":
				other.User = url.User("other")
			case "host":
				other.Host = "another.invalid:2200"
			case "port":
				other.Host = "test.invalid:2201"
			case "folder":
				other.Path += "/sub"
			}
			var next *session
			if change == "local" {
				var err error
				next, err = openSession(root)
				must(t, err)
				defer next.close()
			} else {
				next = sshOpen(t, other.String())
				if next.remote.controlDir == s.remote.controlDir {
					t.Fatal("shared the SSH control directory")
				}
			}
			if next.state == s.state || next.TerminalClipboard || len(next.Tabs) != 0 {
				t.Fatal("inherited another project's clipboard permission or drafts")
			}
		})
	}
	s.close()
	s.lock = nil
	dest.Path += "/./"
	reopened := sshOpen(t, dest.String())
	if reopened.state != s.state || !reopened.TerminalClipboard || reopened.current() == nil {
		t.Fatal("equivalent URL did not recover its own session")
	}
	must(t, reopened.loadTab(reopened.current()))
	if !reopened.doc().dirty() || contents(reopened.doc().root) != "private draft saved" {
		t.Fatal("lost the original remote draft")
	}
}

func TestSSHDownloadPrivacy(t *testing.T) {
	_, raw := sshFixture(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	old := askDownloadSize
	askDownloadSize = 4
	t.Cleanup(func() { askDownloadSize = old })
	patchHelper(t, `import os, sys
sys.stdin.buffer.readline()
sys.stdout.write(os.environ["QUACK_TEST_SSH_RESPONSE"])
sys.exit()
`)
	const header = "{\"Size\":4}\n"
	for _, tc := range []struct {
		name     string
		response string
		size     int64
		wantErr  error
		complete bool
	}{
		{"negative size", "{\"Size\":-1}\n", 0, os.ErrInvalid, false},
		{"over consent limit", "{\"Size\":5}\n", 0, largeDownload(5), false},
		{"short body", header + "ab", 2, nil, false},
		{"missing confirmation", header + "abcd", 4, nil, false},
		{"changed during transfer", header + "abcd{\"Error\":\"changed\"}\n", 4, nil, false},
		{"confirmed", header + "abcd{\"Size\":4,\"Rev\":\"ok\"}\n", 4, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("QUACK_TEST_SSH_RESPONSE", tc.response)
			r, err := parseSSH(raw)
			must(t, err)
			t.Cleanup(r.close)
			var got atomic.Int64
			f, err := r.fetch(t.Context(), "note", 4, &got)
			if got.Load() != tc.size {
				t.Fatalf("received %d bytes, want %d", got.Load(), tc.size)
			}
			if tc.complete {
				must(t, err)
				st, err := os.Stat(f.path)
				must(t, err)
				if st.Mode().Perm()&0077 != 0 {
					t.Fatal("download accessible to other users")
				}
				d, err := r.loadDownload(f, "note", false)
				must(t, err)
				defer d.close()
				if contents(d.root) != "abcd" {
					t.Fatal("lost confirmed data")
				}
			} else if err == nil || f != nil || tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected download to be rejected, got file %v, error %v", f != nil, err)
			}
			// Small files follow a separate path over the window's connection.
			d, err := r.load("note", false)
			if d != nil {
				defer d.close()
			}
			if tc.complete {
				must(t, err)
				if contents(d.root) != "abcd" {
					t.Fatal("lost confirmed small file")
				}
			} else if err == nil || d != nil || tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected small file to be rejected, got document %v, error %v", d != nil, err)
			}
			files, err := os.ReadDir(tmp)
			must(t, err)
			if len(files) != 0 {
				t.Fatal("download left temporary files", files)
			}
		})
	}
}

func TestSSHProjectTools(t *testing.T) {
	a := manifestApp(t, `{"id":"test.pond","name":"Pond","version":"1.0.0","api":7,"main":"main.ts",
		"commands":{"open":{"title":"Open Pond"}},
		"webviews":{"panel":{"entry":"panel.html","title":"Panel"}},
		"languageServers":{"ls":{"title":"Pond Server","command":["pondls","--stdio"],"languages":{"pond":[".txt"]}}}}`)
	x := &a.extensions
	ext := x.installed[0]
	a.allowExtension(ext)
	a.prefs.EnableLSP = true
	if !a.extensionAllowed(ext) || !a.canGrantExtension(ext) || a.serverFor("a.txt") == nil || !a.lspSupported() || len(a.extensionPalette()) == 0 {
		t.Fatal("expected a local project with an approved extension and language support")
	}
	// Even a cached approval and a ready host cannot reopen local tools over SSH.
	old := webHelper
	webHelper = func() string { return "quack-ext" }
	t.Cleanup(func() { webHelper = old })
	x.client = newExtensionClient()
	x.runs = make(map[uint64]*extensionRun)
	r, err := parseSSH("ssh://dev@test.invalid/project")
	must(t, err)
	a.remote, a.root = r, r.url
	if a.canGrantExtension(ext) || a.serverFor("a.txt") != nil || a.lspSupported() || len(a.extensionPalette()) != 0 {
		t.Fatal("offered local project tools for a remote document")
	}
	panel := savedWebView{Extension: ext.ID, View: "panel"}
	a.queueWebViews(&world{WebTabs: []savedWebView{panel}, WebSide: &panel})
	a.reopenWebViews()
	if len(x.reopen) != 0 || len(x.runs) != 0 || len(x.client.out) != 0 || a.pendingWebSide() {
		t.Fatal("restored a local WebView in an SSH project")
	}
}
