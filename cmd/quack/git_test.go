package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitFixture(t *testing.T) (string, func(...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable")
	}
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Quack", "-c", "user.email=test@example.com", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
	}
	run("init", "-q", "-b", "test/main")
	return root, run
}

// Exercise user-installed hooks and filters in an isolated global config.
func fixtureHooks(t *testing.T, run func(...string)) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	run("config", "--global", "core.hooksPath", dir)
	return dir
}

func TestGitStatus(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, data string) {
		path := filepath.Join(root, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte(data), 0600))
	}
	read := func(dir string) gitStatus {
		g := readGitStatus(context.Background(), filepath.Join(root, dir), gitStatus{})
		if g.branch != "test/main" {
			t.Fatalf("branch in %q: %q", dir, g.branch)
		}
		return g
	}
	if read("").dirty {
		t.Fatal("empty repository should be clean")
	}
	write(".gitignore", "build/\n*.tmp\n")
	write("app/lib/a file.go", "original")
	write("app/lib/clean.go", "unchanged")
	write("app/lib/old\nname.go", "old name")
	write("app/removed/old.txt", "going away")
	write("outside.go", "other project")
	run("add", ".")
	run("commit", "-qm", "fixture")
	write("app/build/out.txt", "ignored")
	write("app/deps/log.tmp", "ignored")
	if g := read("app"); g.dirty || g.folders["deps"] != gitClean || g.mark("build/out.txt").kind != gitIgnored {
		t.Fatal("ignored files must not mark the project or their ancestors as changed")
	}
	write("app/lib/other.go", "new")
	write("app/extra files/nested/π.txt", "new")
	g := read("app")
	if g.folders["lib"] != gitUntracked || g.untrackedDir("lib") || !g.untrackedDir("extra files") || !g.untrackedDir(filepath.Join("extra files", "nested")) {
		t.Fatal("only entirely untracked folders should have green names", g.untrackedDirs)
	}
	write("outside.go", "changed")
	write("app/lib/a file.go", "staged")
	write("app/new file.txt", "new")
	run("add", "app/lib/a file.go", "app/new file.txt")
	write("app/lib/a file.go", "more")
	run("mv", "app/lib/old\nname.go", "app/lib/new name.go")
	must(t, os.Remove(filepath.Join(root, "app/removed/old.txt")))
	write("app/extra files/second.txt", "another")
	write("app/extra files/e.tmp", "ignored")
	before, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	must(t, err)
	g = read("app")
	if g.count != 7 || g.paths[filepath.Join("extra files", "nested", "π.txt")].kind != gitUntracked || g.paths[filepath.Join("extra files", "second.txt")].kind != gitUntracked {
		t.Fatal("expected one change per file, including both untracked files and one rename", g.count, g.paths)
	}
	after, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("status refresh changed the Git index")
	}
	for name, kind := range map[string]gitKind{
		"lib/a file.go": gitModified, "lib/clean.go": gitClean, "lib/other.go": gitUntracked,
		"lib/new name.go": gitRenamed, "removed/old.txt": gitDeleted, "new file.txt": gitAdded,
		"extra files/nested/π.txt": gitUntracked, "extra files/e.tmp": gitIgnored, "build/out.txt": gitIgnored,
	} {
		if got := g.mark(name); got.kind != kind {
			t.Errorf("%q: got %+v, want %v", name, got, kind)
		}
	}
	if !g.dirty || g.folders["lib"] != gitModified || g.folders["removed"] != gitDeleted || g.mark("lib/a file.go").label() != "Partly staged" || !g.mark("new file.txt").staged {
		t.Fatal("missing staged status or folder propagation", g)
	}
	if _, ok := g.paths["outside.go"]; ok {
		t.Fatal("included paths outside the open folder")
	}
	newDir, ignoredDir := read("app/extra files"), read("app/build")
	if !newDir.untrackedDir("nested") || newDir.mark("nested/π.txt").kind != gitUntracked || ignoredDir.mark("out.txt").kind != gitIgnored {
		t.Fatal("Git collapsed the project root and lost its status")
	}
}

func TestGitIgnoreRulesPreserveTrackedEntries(t *testing.T) {
	root, run := gitFixture(t)
	dir := filepath.Join("after", "plugin")
	tracked := filepath.Join(dir, "toggleterm.lua")
	ignored := filepath.Join(dir, "local.lua")
	must(t, os.MkdirAll(filepath.Join(root, dir), 0700))
	must(t, os.WriteFile(filepath.Join(root, tracked), []byte("return {}"), 0600))
	run("add", "after")
	run("commit", "-qm", "track plugin")
	must(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte("plugin/\n"), 0600))
	must(t, os.WriteFile(filepath.Join(root, ignored), []byte("return {}"), 0600))
	g := readGitStatus(context.Background(), root, gitStatus{})
	if g.mark(tracked).kind != gitClean || g.mark(dir).kind != gitClean || g.mark(ignored).kind != gitIgnored {
		t.Fatal("only the untracked plugin should be ignored", g.paths)
	}
	must(t, os.WriteFile(filepath.Join(root, tracked), []byte("return true"), 0600))
	g = readGitStatus(context.Background(), root, g)
	if g.mark(tracked).kind != gitModified || g.mark(ignored).kind != gitIgnored {
		t.Fatal("ignore rule hid a tracked change", g.paths)
	}
}

func TestGitConflictAndDetachedHead(t *testing.T) {
	status := strings.Join([]string{
		"# branch.oid 1234567890ab", "# branch.head (detached)",
		"u UU N... 1 1 1 1 a b c top/sub/merge.go",
		"1 .M N... 1 1 1 h i top/sub/changed.go",
		"2 C. N... 1 1 1 h i C100 copy.go", "top/source.go",
		"? new\nfile", "",
	}, "\x00")
	g := parseGitStatus(status, "")
	if g.branch != "HEAD 1234567" || g.mark("top/sub/merge.go").kind != gitConflict || g.folders["top"] != gitConflict || g.folders["top/sub"] != gitConflict {
		t.Fatal(g)
	}
	if g.mark("copy.go").kind != gitCopied || g.mark("top/source.go").kind != gitClean || g.mark("new\nfile").kind != gitUntracked {
		t.Fatal("copy consumed the wrong path", g.paths)
	}
}

func TestGitRefresh(t *testing.T) {
	root, _ := gitFixture(t)
	a := &app{session: &session{root: root}, focused: true}
	g := &a.git
	defer g.stop()
	// A save requested while a scan was running supersedes that result.
	g.result = make(chan gitStatus, 1)
	g.result <- gitStatus{branch: "stale", digest: [32]byte{1}}
	g.requested = true
	refresh := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			a.pollGit(time.Now())
			if g.branch == "stale" {
				t.Fatal("stale result reached the UI")
			}
			if g.result == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("status refresh timeout")
			}
			time.Sleep(time.Millisecond)
		}
	}
	refresh()
	if g.branch != "test/main" || g.dirty || !a.paint {
		t.Fatal("missing initial status")
	}
	a.paint = false
	g.requested = true
	refresh()
	if a.paint {
		t.Fatal("identical status triggered a repaint")
	}
	must(t, os.WriteFile(filepath.Join(root, "new.txt"), nil, 0600))
	g.next = time.Now().Add(-time.Second)
	refresh()
	if g.mark("new.txt").kind != gitUntracked || len(a.entries) != 1 || a.entries[0].name != "new.txt" {
		t.Fatal("periodic refresh missed externally created file")
	}
	t.Setenv("PATH", t.TempDir())
	g.requested = true
	refresh()
	if g.branch != "" || g.mark("new.txt").kind != gitClean || !g.next.IsZero() {
		t.Fatal("unavailable Git should clear the indicators and stop polling")
	}
}

func TestReadStagedRecords(t *testing.T) {
	var g gitStatus
	const rename = ":100644 100755 abc def R100\x00old name\x00new\nname\x00"
	if !g.readStaged(rename) || g.staged["new\nname"].from != "old name" {
		t.Fatal(g.staged)
	}
	for _, bad := range []string{rename[:len(rename)-1], ":100644 100644 a b R100\x00old\x00", ":100644 a b M\x00file\x00"} {
		if g.readStaged(bad) {
			t.Fatalf("accepted %q", bad)
		}
	}
}
