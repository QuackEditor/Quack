package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A repository with a pushed root and the local commits one to four, each
// in a file of its own.
func rebaseFixture(t *testing.T) (root string, run func(...string), git func(...string) string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, run = syncFixture(t)
	for _, name := range []string{"one", "two", "three", "four"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0644))
		run("add", name)
		run("commit", "-qm", name+"\n\n#"+name+" in the body")
	}
	return root, run, func(args ...string) string {
		t.Helper()
		out, err := gitRun(context.Background(), root, "", args...)
		must(t, err)
		return out
	}
}

// Build a goal from lines like "reword two:New message", named by subject.
func rebaseGoal(t *testing.T, s syncSnapshot, base string, lines ...string) gitGoal {
	t.Helper()
	list, err := readRebase(context.Background(), s, base)
	must(t, err)
	g := gitGoal{Kind: "interactive", ID: base, Base: base}
	var texts []string
	for _, line := range lines {
		action, rest, _ := strings.Cut(line, " ")
		name, msg, _ := strings.Cut(rest, ":")
		i := slices.IndexFunc(list, func(c rebaseCommit) bool { return c.subject() == name })
		if i < 0 {
			t.Fatal("no commit", name)
		}
		g.Steps = append(g.Steps, rebaseStep{action, list[i].id, msg})
		texts = append(texts, msg, list[i].message)
	}
	g.Comment = commentChar(texts)
	return g
}

func runRebase(t *testing.T, s syncSnapshot, g gitGoal) *syncRecord {
	t.Helper()
	ctx := context.Background()
	p, err := planWork(ctx, s, g, nil)
	must(t, err)
	if len(p.blocked) > 0 || p.strategy != "interactive" {
		t.Fatal(p.strategy, p.blocked)
	}
	r := &syncRecord{Root: s.Root, Project: s.Root, Branch: s.Branch, Head: s.Head, Target: g.ID, Strategy: p.strategy, Goal: g}
	must(t, integrate(ctx, s, r))
	return r
}

func TestSyncInteractiveRebase(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		want  string // subjects, newest first
		body  string // of HEAD
	}{
		{"reorder", []string{"pick two", "pick one", "pick four", "pick three"}, "three four one two root", "three\n\n#three in the body"},
		{"drop", []string{"pick one", "drop two", "pick three", "drop four"}, "three one root", "three\n\n#three in the body"},
		{"reword", []string{"pick one", "pick two", "pick three", "reword four:4\n\n#12 stays"}, "4 three two one root", "4\n\n#12 stays"},
		{"squash", []string{"pick one", "pick two", "squash three", "squash four:Both\n\n#1"}, "Both one root", "Both\n\n#1"},
		{"mixed group", []string{"pick one", "reword two:2", "fixup three", "squash four:All"}, "All one root", "All"},
		{"fixup", []string{"pick one", "pick two", "fixup four", "pick three"}, "three two one root", "three\n\n#three in the body"},
		{"two groups", []string{"pick one", "squash two:First", "pick three", "squash four:Second"}, "Second First root", "Second"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, _, git := rebaseFixture(t)
			s := snapshotFor(t, root)
			runRebase(t, s, rebaseGoal(t, s, s.Pull.ID, c.lines...))
			if got := strings.Join(strings.Fields(git("log", "--format=%s")), " "); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
			if body := git("log", "-1", "--format=%B"); body != c.body {
				t.Fatalf("got %q", body)
			}
			if now := snapshotFor(t, root); now.Operation != "" || now.Branch != s.Branch {
				t.Fatal(now.Operation, now.Branch)
			}
			if r, err := loadSyncRecord(root); r != nil || err != nil {
				t.Fatal(r, err)
			}
		})
	}
}

func TestSyncRebaseRoot(t *testing.T) {
	root, _, git := rebaseFixture(t)
	s := snapshotFor(t, root)
	runRebase(t, s, rebaseGoal(t, s, "", "reword root:first", "pick one", "pick two", "drop three", "pick four"))
	if got := strings.Join(strings.Fields(git("log", "--format=%s")), " "); got != "four two one first" {
		t.Fatal(got)
	}
}

// Move the commits to another branch while editing them.
func TestSyncRebaseOnto(t *testing.T) {
	root, run, git := rebaseFixture(t)
	s := snapshotFor(t, root)
	run("switch", "-qc", "other", s.Pull.ID)
	run("commit", "-q", "--allow-empty", "-m", "elsewhere")
	run("switch", "-q", s.Branch)
	s = snapshotFor(t, root)
	g := rebaseGoal(t, s, s.Pull.ID, "pick two", "squash one:Together", "drop three", "drop four")
	g.ID = s.Refs["refs/heads/other"]
	runRebase(t, s, g)
	if got := strings.Join(strings.Fields(git("log", "--format=%s")), " "); got != "Together elsewhere root" {
		t.Fatal(got)
	}
}

// A stop can last until after a restart. The messages have to survive it.
func TestSyncRebaseStopAndResume(t *testing.T) {
	ctx := context.Background()
	root, run, git := rebaseFixture(t)
	s := snapshotFor(t, root)
	r := runRebase(t, s, rebaseGoal(t, s, s.Pull.ID, "pick one", "edit two", "pick three", "reword four:Last one"))
	now := snapshotFor(t, root)
	if !r.editing || now.Operation != "Rebase" || git("log", "-1", "--format=%s") != "two" {
		t.Fatal(r.editing, now.Operation)
	}
	must(t, os.WriteFile(filepath.Join(root, "two"), []byte("edited\n"), 0644))
	run("add", "two")
	r, err := loadSyncRecord(root)
	must(t, err)
	must(t, advanceIntegration(ctx, now, r, stepContinue, "", gitStatus{}))
	if got := git("log", "--format=%s"); got != "Last one\nthree\ntwo\none\nroot" {
		t.Fatal(got)
	}
	if git("show", "HEAD~2:two") != "edited" {
		t.Fatal("the edit went into another commit")
	}
}

// The second of three squashed commits conflicts. Git writes a message for
// the unfinished group too, which must not get the final one.
func TestSyncRebaseConflictInSquash(t *testing.T) {
	ctx := context.Background()
	root, run, git := rebaseFixture(t)
	for _, text := range []string{"five", "six", "seven"} {
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte(text+"\n"), 0644))
		run("commit", "-qam", text)
	}
	s := snapshotFor(t, root)
	base := git("rev-parse", "HEAD~3")
	r := runRebase(t, s, rebaseGoal(t, s, base, "pick five", "squash seven", "squash six:Final\n\n# kept"))
	for i := 0; snapshotFor(t, root).Operation != ""; i++ {
		if i > 3 {
			t.Fatal("the rebase doesn't end")
		}
		now := snapshotFor(t, root)
		files, err := indexEntries(ctx, root, true)
		must(t, err)
		d, err := readConflict(ctx, now, "a", files["a"])
		must(t, err)
		d.Result = syncFile{"100644", []byte("resolved " + now.RebaseStep + "\n")}
		must(t, stagedConflict(ctx, root, d, true))
		r, err = loadSyncRecord(root)
		must(t, err)
		must(t, advanceIntegration(ctx, now, r, stepContinue, "", gitStatus{}))
	}
	if got := git("log", "-1", "--format=%B|%P"); got != "Final\n\n# kept\n|"+base {
		t.Fatalf("got %q", got)
	}
}

func TestSyncRebaseLimits(t *testing.T) {
	root, run, git := rebaseFixture(t)
	s := snapshotFor(t, root)
	for want, lines := range map[string][]string{
		"No earlier commit to fixup into": {"drop one", "fixup two", "pick three", "pick four"},
		"Keep at least one commit":        {"drop one", "drop two", "drop three", "drop four"},
	} {
		if _, err := planWork(context.Background(), s, rebaseGoal(t, s, s.Pull.ID, lines...), nil); err == nil || err.Error() != want {
			t.Fatal(err)
		}
	}
	list, err := readRebase(context.Background(), s, "")
	must(t, err)
	if len(list) != 5 || !list[0].published || list[1].published || list[4].subject() != "four" {
		t.Fatal(list)
	}
	run("switch", "-qc", "side", "HEAD~1")
	run("commit", "-q", "--allow-empty", "-m", "side")
	run("switch", "-q", s.Branch)
	run("merge", "-q", "--no-edit", "side")
	if _, err := readRebase(context.Background(), snapshotFor(t, root), s.Pull.ID); err == nil || !strings.Contains(err.Error(), git("rev-parse", "HEAD")[:7]) {
		t.Fatal(err)
	}
}

// Linked worktrees keep the state of a rebase in a folder of their own.
func TestSyncRebaseWorktree(t *testing.T) {
	root, run, _ := rebaseFixture(t)
	tree := filepath.Join(t.TempDir(), "it's linked")
	run("worktree", "add", "-q", "-b", "linked", tree)
	s := snapshotFor(t, tree)
	base := snapshotFor(t, root).Pull.ID
	runRebase(t, s, rebaseGoal(t, s, base, "pick one", "squash two:In the worktree", "pick three", "pick four"))
	out, err := gitRun(context.Background(), tree, "", "log", "-1", "--format=%s", "HEAD~2")
	must(t, err)
	if out != "In the worktree" {
		t.Fatal(out)
	}
}

// A rebase aborted in a terminal leaves its record behind. The next one must
// not get its messages.
func TestSyncRebaseAbortedElsewhere(t *testing.T) {
	root, run, git := rebaseFixture(t)
	for _, text := range []string{"five", "six"} {
		must(t, os.WriteFile(filepath.Join(root, "a"), []byte(text+"\n"), 0644))
		run("commit", "-qam", text)
	}
	s := snapshotFor(t, root)
	runRebase(t, s, rebaseGoal(t, s, git("rev-parse", "HEAD~2"), "reword six:Old words", "pick five"))
	run("rebase", "--abort")
	if _, err := gitRun(context.Background(), root, "", "rebase", "--onto", "HEAD~2", "HEAD~1"); err == nil {
		t.Fatal("expected a conflict")
	}
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("resolved\n"), 0644))
	run("add", "a")
	r, err := loadSyncRecord(root)
	must(t, err)
	if r == nil {
		t.Fatal("no record")
	}
	must(t, advanceIntegration(context.Background(), snapshotFor(t, root), r, stepContinue, "", gitStatus{}))
	if got := git("log", "-1", "--format=%s"); got != "six" {
		t.Fatalf("got %q", got)
	}
}

func TestSyncRebaseWindow(t *testing.T) {
	root, _ := gitFixture(t)
	const entry = "commit refs/heads/test/main\ncommitter Quack <test@example.com> 1700000000 +0000\ndata 1\nx\n\n"
	ctx := t.Context()
	_, err := gitRun(ctx, root, strings.Repeat(entry, maxRebase+1), "fast-import", "--quiet")
	must(t, err)
	s := snapshotFor(t, root)
	if _, err := readRebase(ctx, s, ""); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatal("expected a limit error", err)
	}
	first, err := gitRun(ctx, root, "", "rev-list", "--max-parents=0", "HEAD")
	must(t, err)
	list, err := readRebase(ctx, s, first)
	must(t, err)
	if len(list) != maxRebase || list[0].published || list[maxRebase-1].id != s.Head {
		t.Fatal("lost the boundary commit", len(list))
	}
}
