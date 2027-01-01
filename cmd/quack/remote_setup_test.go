package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

func TestRemotePlatforms(t *testing.T) {
	for _, os := range []string{"Darwin", "Linux", "Windows", "FreeBSD", "OpenBSD", "NetBSD"} {
		for _, arch := range []string{"arm64", "amd64"} {
			p, e := parseHelperPlatform(os + " " + arch + "\n")
			must(t, e)
			if p.os != strings.ToLower(os) || p.arch != arch {
				t.Fatal(p)
			}
			check, install, run := p.scripts(helperHash([]byte("binary")))
			if check == "" || install == "" || run == "" {
				t.Fatal(p)
			}
		}
	}
	for _, raw := range []string{"Linux unknown", "Linux x86_64; rm", "foo amd64"} {
		if _, e := parseHelperPlatform(raw); e == nil {
			t.Fatal("unexpected target", raw)
		}
	}
}
func TestRemoteSetup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux SSH shim")
	}
	path := os.Getenv("QUACK_TEST_SERVER")
	if path == "" {
		t.Skip("set QUACK_TEST_SERVER to the matching quack-server build")
	}
	_, raw := sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	r, e := parseSSH(raw)
	must(t, e)
	p, e := r.platform(t.Context())
	must(t, e)
	data, e := os.ReadFile(path)
	must(t, e)
	s, e := r.installRemote(t.Context(), p, data)
	must(t, e)
	reply, e := s.request(t.Context(), remotehost.Request{Op: "resolve", Command: "go"})
	must(t, e)
	expected, e := exec.LookPath("go")
	must(t, e)
	if reply.Tool.Path != expected {
		t.Fatal(reply.Tool)
	}
	installed := filepath.Join(os.Getenv("HOME"), ".quack-servers", helperHash(data))
	info, e := os.Stat(installed)
	must(t, e)
	_, e = r.installRemote(t.Context(), p, data)
	must(t, e)
	next, e := os.Stat(installed)
	must(t, e)
	if !os.SameFile(info, next) {
		t.Fatal("replaced a matching helper")
	}
	must(t, os.WriteFile(installed, []byte("altered"), 0700))
	if _, e = s.request(t.Context(), remotehost.Request{Op: "hello"}); e == nil {
		t.Fatal("unchecked binary")
	}
}
func nativeFileFixture(t *testing.T) (string, *remoteServer) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("Linux SSH shim")
	}
	path := os.Getenv("QUACK_TEST_SERVER")
	if path == "" {
		t.Skip("set QUACK_TEST_SERVER to the matching quack-server build")
	}
	dir, raw := sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	r, e := parseSSH(raw)
	must(t, e)
	t.Cleanup(r.close)
	p, e := r.platform(t.Context())
	must(t, e)
	data, e := os.ReadFile(path)
	must(t, e)
	s, e := r.installRemote(t.Context(), p, data)
	must(t, e)
	r.nativeFiles.Store(s)
	return dir, s
}

func TestRemoteNativeFileScope(t *testing.T) {
	dir, s := nativeFileFixture(t)
	checkSSHFileScope(t, dir, s.project)

	// Task discovery and duplication use separate requests from file I/O.
	outside := filepath.Join(filepath.Dir(dir), "sibling")
	must(t, os.Symlink(filepath.Join(outside, "note"), filepath.Join(dir, "package.json")))
	must(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module sample"), 0600))
	reply, err := s.request(t.Context(), remotehost.Request{Op: "metadata"})
	must(t, err)
	if len(reply.Metadata) != 1 || string(reply.Metadata["go.mod"]) != "module sample" {
		t.Fatal("expected only the in-project task manifest")
	}
	for _, q := range []remotehost.Request{
		{Op: "duplicate", Target: "src/alias", To: "src/copy"},
		{Op: "duplicate", Target: "src/link/note", To: "src/link/copy"},
		{Op: "duplicate", Target: "src/note", To: "src-copy/copy"},
		{Op: "trash-review", Target: "src/alias"},
		{Op: "trash-review", Target: "src/link/note"},
	} {
		if _, err := s.request(t.Context(), q); err == nil {
			t.Fatalf("allowed %s from %s to %s", q.Op, q.Target, q.To)
		}
	}
	for _, folder := range []string{outside, filepath.Join(dir, "src"), filepath.Join(dir, "src-copy")} {
		if _, err := os.Lstat(filepath.Join(folder, "copy")); !os.IsNotExist(err) {
			t.Fatalf("unexpected copy in %s: %v", folder, err)
		}
	}
}

func TestRemoteNativeFiles(t *testing.T) {
	dir, s := nativeFileFixture(t)
	r := s.project
	name := "新 folder/α.go"
	text := "package sample\n"
	src := (*tree)(nil).replace(0, 0, text)
	_, e := r.call(sshRequest{Op: "newContent", Name: name, Size: src.len(), Parents: true}, nil, src)
	must(t, e)
	rows, e := r.list(map[string]bool{"新 folder": true})
	must(t, e)
	if len(rows) != 2 || rows[1].name != name {
		t.Fatal(rows)
	}
	must(t, os.WriteFile(filepath.Join(dir, ".editorconfig"), []byte("root = true"), 0600))
	d, e := r.load(name, false)
	must(t, e)
	defer d.close()
	if string(d.remoteSettings[".editorconfig"]) != "root = true" {
		t.Fatal("missing native project metadata")
	}
	d.typeText("// test\n", false)
	must(t, d.save())
	got, e := os.ReadFile(filepath.Join(dir, name))
	must(t, e)
	if string(got) != "// test\n"+text {
		t.Fatal(string(got))
	}
	found := 0
	must(t, r.search(t.Context(), "sample", func(row sshReply) bool { found++; return row.Name == name }))
	if found != 1 {
		t.Fatal(found)
	}
	if _, e = r.call(sshRequest{Op: "newFile", Name: "../outside"}, nil, nil); e == nil {
		t.Fatal("accepted parent path")
	}
}
func TestRemoteWorkspaceGit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux SSH shim")
	}
	path := os.Getenv("QUACK_TEST_SERVER")
	if path == "" {
		t.Skip("set QUACK_TEST_SERVER to the matching quack-server build")
	}
	sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	dir, run := syncFixture(t)
	r, e := parseSSH("ssh://test.invalid" + dir)
	must(t, e)
	defer r.close()
	p, e := r.platform(t.Context())
	must(t, e)
	data, e := os.ReadFile(path)
	must(t, e)
	server, e := r.installRemote(t.Context(), p, data)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0600))
	metadata, e := server.request(t.Context(), remotehost.Request{Op: "metadata"})
	must(t, e)
	if string(metadata.Metadata["go.mod"]) != "module example\n" {
		t.Fatal("missing remote task manifest")
	}
	run("add", "go.mod")
	repo := folderRepo{key: "repo", root: r.url, server: server}
	must(t, repo.readRemote(t.Context()))
	staged, e := repo.patch(t.Context(), "StagedPatch", "go.mod")
	must(t, e)
	if staged.count != 1 || staged.files[0].name != "go.mod" || staged.added != 1 {
		t.Fatal("wrong staged preview", staged)
	}
	if len(repo.status.staged) != 1 {
		t.Fatal("remote status", repo.status)
	}
	op := repositoryAction{op: "Commit", repo: repo, message: "remote commit"}
	must(t, op.run(t.Context()))
	if op.run(t.Context()) == nil {
		t.Fatal("replayed a stale commit")
	}
	must(t, repo.readRemote(t.Context()))
	o, e := repo.patch(t.Context(), "CommitPatch", repo.status.head)
	must(t, e)
	if o.count != 1 || o.files[0].name != "go.mod" || o.added != 1 || !o.external {
		t.Fatal("bad remote commit diff", o)
	}
	t.Run("paging", func(t *testing.T) {
		dir, _ := gitFixture(t)
		project, e := parseSSH("ssh://test.invalid" + dir)
		must(t, e)
		defer project.close()
		helper, e := project.installRemote(t.Context(), p, data)
		must(t, e)
		testWorkspaceGraphPaging(t, dir, helper)
	})
	t.Run("repository selector", func(t *testing.T) {
		local, _ := syncFixture(t)
		a := historyApp(t, t.TempDir())
		must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: r.url, Name: "Remote"}, {Path: local, Name: "Desktop"}}}))
		f := a.workspace.folders[0]
		f.ssh.server = server
		a.prefs.GraphPanel, a.git.requested = true, true
		waitRepoPanel(t, a)
		if len(a.git.panel.repos) != 1 || a.selectedRepo().root != local {
			t.Fatal("unapproved SSH folder in selector")
		}
		// Only the approved helper can report ignored files. They must
		// not change the revision previously reviewed for the push.
		must(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("cache/\n*.tmp\n"), 0600))
		must(t, os.Mkdir(filepath.Join(dir, "cache"), 0700))
		must(t, os.WriteFile(filepath.Join(dir, "cache", "data"), []byte("cached"), 0600))
		must(t, os.WriteFile(filepath.Join(dir, "extra.tmp"), nil, 0600))
		a.WorkspaceSSH = map[string]bool{f.Path: true}
		a.git.requested = true
		waitRepoPanel(t, a)
		for _, name := range []string{"cache", "cache/data", "extra.tmp"} {
			if a.treeKind(entry{name: filepath.Join(f.key, name), dir: name == "cache"}) != gitIgnored {
				t.Fatal("missing SSH ignore", name)
			}
		}
		if r := a.git.panel.byKey[f.key]; r.revision != repo.revision || r.status.dirty {
			t.Fatal("ignored files changed SSH Git state")
		}
		a.selectRepo(f.key)
		waitRepoPanel(t, a)
		if len(a.git.panel.repos) != 2 || a.selectedRepo().server != server || a.graph == nil || len(a.graph.rows) != 2 || a.graph.rows[0].subject != "remote commit" || len(a.graph.rows[0].refs) == 0 {
			t.Fatal("wrong SSH selection or missing branch labels")
		}
		a.pickStatusBranch()
		waitBranchPicker(t, a)
		if got := strings.Join(menuNames(a), "|"); !strings.Contains(got, "test/main · Current") || !strings.Contains(got, "origin/test/main · now") {
			t.Fatal("SSH checkout refs", got)
		}
		press(a, "Escape", 0)
	})
	log, e := server.gitData(t.Context(), "Timeline", "go.mod")
	must(t, e)
	history, e := parseRepoTimeline(log)
	must(t, e)
	if len(history.rows) != 1 || history.rows[0].subject != "remote commit" {
		t.Fatal("remote Timeline", history.rows)
	}
	blob, e := server.revisionData(t.Context(), dir, history.rows[0].file.blob)
	must(t, e)
	if string(blob) != "module example\n" {
		t.Fatal("wrong remote revision", string(blob))
	}
	if _, e := server.gitData(t.Context(), "Blob", "--filters"); e == nil {
		t.Fatal("accepted invalid object")
	}
	if repo.snapshot.Push.Remote != "origin" {
		t.Fatal(repo.snapshot)
	}
	op = repositoryAction{op: "Push", repo: repo}
	if e := repo.checkRemotePush(t.Context()); e == nil {
		t.Fatal("unpublished commit reported as pushed")
	}
	must(t, op.run(t.Context()))
	must(t, repo.checkRemotePush(t.Context()))
	msg, e := gitRun(t.Context(), dir, "", "log", "-1", "--format=%s", "@{upstream}")
	must(t, e)
	if msg != "remote commit" {
		t.Fatal(msg)
	}
	run("remote", "add", "hub", "https://ada:secret@example.com/org/tool.git?key=hidden")
	info, e := repo.gitRequest(t.Context(), remotehost.GitRequest{Operation: "ExtensionStatus"})
	must(t, e)
	s := info.Extension
	if s == nil || s.Subject != "remote commit" || s.Pushed == nil || !s.Pushed.UpToDate || len(s.Remotes) != 1 || s.Remotes[0].Server != "example.com" || s.Remotes[0].Path != "org/tool" {
		t.Fatalf("wrong remote Git details: %+v", s)
	}
	testRepoSwitch(t, repo, dir, run)
}

func TestRemoteExtensionTools(t *testing.T) {
	path := os.Getenv("QUACK_TEST_SERVER")
	if runtime.GOOS != "linux" || path == "" {
		t.Skip("Linux SSH shim needs a matching helper")
	}
	dir, raw := sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	r, err := parseSSH(raw)
	must(t, err)
	defer r.close()
	p, err := r.platform(t.Context())
	must(t, err)
	data, err := os.ReadFile(path)
	must(t, err)
	s, err := r.installRemote(t.Context(), p, data)
	must(t, err)
	r.server = s
	name := "remote project.txt"
	must(t, os.WriteFile(filepath.Join(dir, name), []byte("hello"), 0600))
	copyRequest := remotehost.Request{Op: "duplicate", Target: name, To: "duplicate.txt"}
	_, err = s.request(t.Context(), copyRequest)
	must(t, err)
	if _, err = s.request(t.Context(), copyRequest); err == nil {
		t.Fatal("overwrote a duplicate")
	}
	if _, err = s.request(t.Context(), remotehost.Request{Op: "trash", Target: name, Revision: "stale"}); err == nil {
		t.Fatal("trashed an unreviewed item")
	}
	got, err := extensionFileText(t.Context(), r.url, name, r)
	must(t, err)
	if got != "hello" {
		t.Fatal(got)
	}
	out, err := s.request(t.Context(), remotehost.Request{Op: "resolve", Command: "cat"})
	must(t, err)
	req := toolRequest{root: r.url, name: "cat", server: s, approved: out.Tool}
	run := func(input string, args ...string) (string, error) {
		cmd, send, err := req.remoteCommand(t.Context(), args, input, "", false)
		if err != nil {
			return "", err
		}
		var stdout strings.Builder
		cmd.Stdout = &stdout
		if err = cmd.Start(); err != nil {
			return "", err
		}
		send()
		returnResult := cmd.Wait()
		return stdout.String(), returnResult
	}
	got, err = run("", name)
	must(t, err)
	if got != "hello" {
		t.Fatal("remote tool ran outside owning root")
	}
	large := strings.Repeat("x\n", 1<<17)
	got, err = run(large)
	must(t, err)
	if got != large {
		t.Fatal("truncated formatter input")
	}
	req.approved.Target += ".replaced"
	if _, err = run("unsaved"); err == nil {
		t.Fatal("accepted changed executable")
	}
}

func TestRemoteTrashRecovery(t *testing.T) {
	path := os.Getenv("QUACK_TEST_SERVER")
	if runtime.GOOS != "linux" || path == "" {
		t.Skip("Linux SSH shim needs a matching helper")
	}
	if _, err := os.Stat("/usr/bin/gio"); err != nil {
		t.Skip("needs a system Trash")
	}
	dir, url := sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	r, err := parseSSH(url)
	must(t, err)
	defer r.close()
	p, err := r.platform(t.Context())
	must(t, err)
	data, err := os.ReadFile(path)
	must(t, err)
	server, err := r.installRemote(t.Context(), p, data)
	must(t, err)
	r.server = server
	a := &app{session: &session{root: r.url, remote: r, state: filepath.Join(t.TempDir(), "state", "session")}}
	writer := a.timelineWriter()
	defer func() { close(writer.queue); <-writer.done }()
	a.prefs.TimelineExclude = ".env"
	a.prefs.TimelineVersions = 1 // a deletion and its recovery share the same snapshot
	target := "folder"
	must(t, os.Mkdir(filepath.Join(dir, target), 0700))
	for name, content := range map[string]string{"code ü.go": "text\n", ".env": "secret", "binary": "\x00\x00\x00\x00"} {
		must(t, os.WriteFile(filepath.Join(dir, target, name), []byte(content), 0600))
	}
	request := remotehost.Request{Op: "trash-review", Target: target, Directory: true}
	reply, err := server.request(t.Context(), request)
	must(t, err)
	request.Op, request.Revision = "trash", reply.Revision
	tr := &trashRequest{remote: server, request: request, name: target}
	must(t, tr.backupSSH(t.Context(), a.state, a.prefs, writer))
	history := filepath.Dir(a.timelineDir(""))
	if _, e := os.Stat(history); !os.IsNotExist(e) {
		t.Fatal("captured without opt-in")
	}
	a.prefs.TimelineSSH = true
	must(t, tr.move(a.session, a.prefs, writer))
	files, _, err := deletedHistory(t.Context(), r.url, history, "", a.prefs, r)
	must(t, err)
	if len(files) != 1 || files[0].name != "folder/code ü.go" {
		t.Fatalf("wrong captures: %+v", files)
	}
	f := files[0]
	capture := timelineCapture{writer, a.timelineJob(f.name, a.prefs)}
	must(t, capture.recoverDeleted(r.url, f.name, r, f.versions[0].path))
	got, err := os.ReadFile(filepath.Join(dir, f.name))
	must(t, err)
	if string(got) != "text\n" {
		t.Fatal("wrong recovery contents")
	}
	if err = capture.recoverDeleted(r.url, f.name, r, f.versions[0].path); err == nil {
		t.Fatal("overwrote an existing file")
	}
	rows, err := localTimeline(a.timelineDir(f.name), f.name)
	must(t, err)
	if len(rows) != 3 || rows[0].subject != "Restored" || rows[1].subject != "Deleted" {
		t.Fatal("wrong events after recovery and failed overwrite", rows)
	}
	files, _, err = deletedHistory(t.Context(), r.url, history, "", a.prefs, r)
	must(t, err)
	if len(files) != 0 {
		t.Fatal("found file already restored")
	}
}
