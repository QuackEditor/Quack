package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func recordActivations(t *testing.T, s *session) <-chan string {
	t.Helper()
	requests := make(chan string, 8)
	stop, err := s.listenForRaise(func(name string) bool {
		requests <- name
		return true
	})
	must(t, err)
	t.Cleanup(stop)
	return requests
}

func TestRaiseOpenFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	file := filepath.Join(root, "example.txt")
	must(t, os.WriteFile(file, []byte("example"), 0600))
	s, _, err := openProject(file)
	must(t, err)
	t.Cleanup(s.close)
	requests := recordActivations(t, s)

	ctx := context.Background()
	if result := openWelcomeFolder(ctx, file); result.err == nil || len(requests) != 0 {
		t.Fatal("a recent folder replaced by a file should stay on welcome", result)
	}
	if result := launchProject(ctx, file); result != (projectResult{raised: true}) || <-requests != "example.txt" {
		t.Fatal("command line did not forward the file argument", result)
	}
	if result := launchProject(ctx, root); result != (projectResult{raised: true}) || <-requests != "" {
		t.Fatal("command line did not raise the existing window", result)
	}
	must(t, rememberProject(root))
	a := &app{welcome: newWelcome()}
	a.chooseProject(ctx, firstRecent)
	result := <-a.welcome.pending
	if a.finishWelcomeOpen(result) != nil || !a.quit || a.welcome.message != "" || <-requests != "" {
		t.Fatal("recent project did not dismiss the welcome screen", result)
	}
	if other, err := openSession(s.root); err == nil {
		other.close()
		t.Fatal("activation released the session lock")
	}
}

func TestRaiseOpenRemote(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := openSession("ssh://dev@host/work/app")
	must(t, err)
	defer s.close()
	stop, err := s.listenForRaise(func(file string) bool { return file == "" })
	must(t, err)
	defer stop()

	a := &app{welcome: newWelcome(), painter: &painter{}}
	ctx := context.Background()
	a.chooseProject(ctx, welcomeRemote)
	a.field.text = "ssh:dev@host:/work/app/"
	a.chooseProject(ctx, welcomeRemote)
	result := <-a.welcome.pending
	if a.finishWelcomeOpen(result) != nil || !a.quit || a.dialog != "" || a.welcome.message != "" {
		t.Fatal("expected to reuse the normalized SSH destination", result)
	}
}

func TestRaiseRejected(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	s, _, err := openProject(root)
	must(t, err)
	defer s.close()
	stop, err := s.listenForRaise(func(string) bool { return false })
	must(t, err)
	owner := windowOwner(s.lock)
	result := openWelcomeFolder(context.Background(), root)
	stop()
	a := &app{welcome: newWelcome()}
	if a.finishWelcomeOpen(result) != nil || a.quit || a.welcome.message == "" {
		t.Fatal("an unacknowledged request closed the welcome screen", result)
	}
	if owner == "" || windowOwner(s.lock) != "" || owner.raise(context.Background(), "") == nil {
		t.Fatal("stale activation endpoint")
	}
}

func TestForwardFileToClosestOpenFolder(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	s, _, err := openProject(t.TempDir())
	must(t, err)
	t.Cleanup(s.close)
	outer := recordActivations(t, s)
	sub := filepath.Join(s.root, "app")
	dir := filepath.Join(sub, "src")
	must(t, os.MkdirAll(dir, 0700))
	file := filepath.Join(dir, "hello 世界.go")
	must(t, os.WriteFile(file, []byte("example"), 0600))
	ctx := context.Background()
	if result := launchProject(ctx, file); !result.raised || <-outer != filepath.Join("app", "src", "hello 世界.go") {
		t.Fatal("nested file did not reach the project", result)
	}
	if _, err := os.Stat(sessionDir(base, dir)); !os.IsNotExist(err) {
		t.Fatal("created a session for a nested directory")
	}
	child, _, err := openProject(sub)
	must(t, err)
	t.Cleanup(child.close)
	inner := recordActivations(t, child)
	if result := launchProject(ctx, file); !result.raised || len(outer) != 0 || <-inner != filepath.Join("src", "hello 世界.go") {
		t.Fatal("did not prefer the deepest open folder", result)
	}
	for _, invalid := range []string{file, ".", "src", "../outside", "missing"} {
		if windowOwner(child.lock).raise(ctx, invalid) == nil || len(inner) != 0 {
			t.Fatal("accepted invalid file request", invalid)
		}
	}
}

func TestActivationResolvedFiles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	base := t.TempDir()
	root, sibling := filepath.Join(base, "project"), filepath.Join(base, "project-copy")
	for _, dir := range []string{root, sibling} {
		must(t, os.Mkdir(dir, 0700))
		must(t, os.WriteFile(filepath.Join(dir, "note"), []byte("fixture"), 0600))
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink("note", alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	s, err := openSession(root)
	must(t, err)
	t.Cleanup(s.close)
	requests := recordActivations(t, s)
	owner := windowOwner(s.lock)
	must(t, owner.raise(t.Context(), "alias"))
	if len(requests) != 1 || <-requests != "alias" {
		t.Fatal("in-project alias not delivered")
	}
	// Recheck the target on every request, even for an already accepted name.
	must(t, os.Remove(alias))
	must(t, os.Symlink(filepath.Join(sibling, "note"), alias))
	must(t, os.Symlink(sibling, filepath.Join(root, "linked")))
	for _, file := range []string{"alias", filepath.Join("linked", "note"), "." + string(filepath.Separator) + "note", filepath.Join(sibling, "note")} {
		if owner.raise(t.Context(), file) == nil || len(requests) != 0 {
			t.Fatalf("forwarded invalid project file %q", file)
		}
	}
	must(t, owner.raise(t.Context(), "note"))
	if len(requests) != 1 || <-requests != "note" {
		t.Fatal("rejected requests disrupted the next valid activation")
	}
}

func TestActivationInstallRouting(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	open := func(root string) (*session, <-chan string) {
		t.Helper()
		s, err := openSession(root)
		must(t, err)
		t.Cleanup(s.close)
		if strings.HasPrefix(root, "ssh:") {
			s.remote, err = parseSSH(root)
			must(t, err)
		}
		must(t, rememberProject(root))
		return s, recordActivations(t, s)
	}
	_, older := open(t.TempDir())
	local, current := open(t.TempDir())
	remote, ssh := open("ssh://dev@test.invalid/project")
	closed := t.TempDir()
	must(t, rememberProject(closed))

	link := pondListing().InstallURL()
	for _, invalid := range []string{link + "&approved=true", link + "&url=other", "quack://extensions/install?url=file:///local"} {
		if windowOwner(local.lock).raise(t.Context(), invalid) == nil || len(current) != 0 {
			t.Fatal("window accepted an invalid installation request")
		}
	}
	if windowOwner(remote.lock).raise(t.Context(), link) == nil || len(ssh) != 0 {
		t.Fatal("SSH window accepted an installation request")
	}
	must(t, forwardInstall(t.Context(), link))
	if len(current) != 1 || <-current != link || len(older) != 0 || len(ssh) != 0 {
		t.Fatal("expected only the most recent open local window to receive the link")
	}
	if _, err := os.Stat(sessionDir(base, closed)); !os.IsNotExist(err) {
		t.Fatal("created a session for a closed project")
	}
}

func TestDesktopFileURLPrivacy(t *testing.T) {
	for _, raw := range []string{
		"file://server.invalid/share/note", "file://user:private@localhost/note", "file:relative",
		"file:////server/share", "file:///%2Fserver/share", "file:///note?private", "file:///note#private",
	} {
		if name, err := desktopPath(raw); err == nil || name != "" || strings.Contains(err.Error(), "private") {
			t.Fatal("expected a generic rejection without a filename")
		}
	}
	for _, raw := range []string{"file://localhost/tmp/a%20b%23c", "file:///tmp/a%20b%23c"} {
		if name, err := desktopPath(raw); err != nil || name != "/tmp/a b#c" {
			t.Fatal(name, err)
		}
	}
}

func TestRequestedFileTab(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	preview := a.current()
	a.openCommands()
	a.openRequestedFile("b.go")
	if a.picker != nil || a.focus != "code" || len(a.Tabs) != 2 || a.Tabs[0] != preview || !preview.Preview ||
		a.activeName() != "b.go" || a.current().Preview {
		t.Fatal("command line should open a permanent tab without replacing the preview")
	}
	a.typed("draft")
	d := a.doc()
	caret := d.main()
	a.openRequestedFile("c.go")
	a.focus = "search"
	a.openRequestedFile("b.go")
	if len(a.Tabs) != 3 || a.doc() != d || d.main() != caret || !d.dirty() || a.focus != "code" {
		t.Fatal("lost the original tab, caret or draft")
	}
	a.openRequestedFile("a.go")
	if len(a.Tabs) != 3 || a.current() != preview || preview.Preview {
		t.Fatal("an existing preview should be kept in place")
	}
}
