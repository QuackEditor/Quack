package remotehost

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mergeFixture(t *testing.T) (string, func(...string) string, func(string, string)) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %s (%v)", args, b, e)
		}
		return strings.TrimSpace(string(b))
	}
	write := func(name, text string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	run("init", "-b", "main")
	run("config", "user.name", "Quack")
	run("config", "user.email", "test@example.org")
	run("config", "core.autocrlf", "false")
	write("file ü.txt", "base\n")
	run("add", ".")
	run("commit", "-m", "base")
	run("switch", "-c", "topic")
	write("file ü.txt", "incoming\n")
	run("commit", "-am", "incoming")
	run("switch", "main")
	return root, run, write
}
func mergeRequest(t *testing.T, root string, q GitRequest) GitReply {
	t.Helper()
	r, e := Git(root, q)
	if e != nil {
		t.Fatalf("%s %s: %v", q.Operation, q.Name, e)
	}
	return r
}
func TestMergeBranches(t *testing.T) {
	for _, mode := range []string{"", "commit", "review"} {
		t.Run("mode-"+mode, func(t *testing.T) {
			root, git, write := mergeFixture(t)
			q := GitRequest{Operation: "MergePlan", Tip: git("rev-parse", "topic"), Ref: "refs/heads/topic", Message: "Merge topic", Mode: mode}
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			p := mergeRequest(t, root, q).Plan
			if !p.FastForward || p.AlreadyMerged {
				t.Fatal(p)
			}
			q.Operation = "MergePatch"
			if r := mergeRequest(t, root, q); !bytes.Contains(r.Data, []byte("+incoming")) {
				t.Fatal(string(r.Data))
			}
			q.Operation = "Merge"
			git("branch", "-f", "topic", "main")
			if _, e := Git(root, q); e == nil {
				t.Fatal("merged moved ref")
			}
			git("branch", "-f", "topic", q.Tip)
			write("file ü.txt", "draft")
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			if _, e := Git(root, q); e == nil {
				t.Fatal("merged dirty tree")
			}
			git("restore", "file ü.txt")
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			result := mergeRequest(t, root, q)
			if mode == "review" {
				if result.MergeHead != q.Tip {
					t.Fatal("not stopped")
				}
				s := mergeRequest(t, root, GitRequest{})
				if s.MergeMessage != "Merge topic" {
					t.Fatal(s.MergeMessage)
				}
				mergeRequest(t, root, GitRequest{Operation: "ContinueMerge", Tip: q.Tip, Message: "Reviewed message", Expected: s.Revision})
				if git("log", "-1", "--format=%s") != "Reviewed message" {
					t.Fatal("wrong message")
				}
			}
			if (mode == "") != (git("rev-parse", "HEAD") == q.Tip) {
				t.Fatal("wrong merge strategy")
			}
			if _, e := Git(root, q); e == nil {
				t.Fatal("replayed merge")
			}
		})
	}
}
func TestMergeResolveAndAbort(t *testing.T) {
	for _, action := range []string{"ResolveConflict", "AbortMerge", "incoming"} {
		t.Run(action, func(t *testing.T) {
			root, git, write := mergeFixture(t)
			const file = "file ü.txt"
			write(file, "current\n")
			git("commit", "-am", "current")
			head := git("rev-parse", "HEAD")
			tip := git("rev-parse", "topic")
			q := GitRequest{Operation: "Merge", Expected: mergeRequest(t, root, GitRequest{}).Revision, Tip: tip, Message: "merge topic"}
			if mergeRequest(t, root, q).MergeHead != tip {
				t.Fatal("no conflict")
			}
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			q.Operation = "ContinueMerge"
			if _, e := Git(root, q); e == nil {
				t.Fatal("continued with conflicts")
			}
			q.Operation = "ReadConflict"
			for _, bad := range []string{"../outside", ".git/config", "--all", "unknown"} {
				q.Name = bad
				if _, e := Git(root, q); e == nil {
					t.Fatal("opened", bad)
				}
			}
			q.Name = file
			d := mergeRequest(t, root, q).Conflict
			if string(d.Base.Data) != "base\n" || string(d.Current.Data) != "current\n" || string(d.Incoming.Data) != "incoming\n" {
				t.Fatal("wrong sides")
			}
			q.Operation = "SaveConflict"
			q.Mode, q.Result, q.ConflictRevision = "result", []byte("both\n"), d.Revision
			write(file, "external\n")
			if _, e := Git(root, q); e == nil {
				t.Fatal("replaced external change")
			}
			write(file, string(d.Disk.Data))
			mergeRequest(t, root, q)
			if git("ls-files", "-u") == "" {
				t.Fatal("save staged")
			}
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			if action == "AbortMerge" {
				q.Operation = "ReviewAbort"
				q.ConflictRevision = mergeRequest(t, root, q).AbortRevision
				q.Operation = action
				write(file, "new edit\n")
				if _, e := Git(root, q); e == nil {
					t.Fatal("aborted over later edits")
				}
				write(file, "both\n")
				mergeRequest(t, root, q)
				if git("rev-parse", "HEAD") != head || git("status", "--porcelain") != "" {
					t.Fatal("abort failed")
				}
				return
			}
			q.Operation = "ReadConflict"
			q.ConflictRevision = mergeRequest(t, root, q).Conflict.Revision
			q.Operation = "ResolveConflict"
			want := "both"
			if action == "incoming" {
				q.Mode, want = "incoming", "incoming"
			}
			mergeRequest(t, root, q)
			if git("ls-files", "-u") != "" {
				t.Fatal("did not stage")
			}
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			q.Operation = "ContinueMerge"
			mergeRequest(t, root, q)
			if git("show", "HEAD:"+file) != want || git("rev-parse", "HEAD^2") != tip || git("rev-parse", "HEAD^1") != head {
				t.Fatal("wrong result")
			}
		})
	}
}

func TestMergeWholeSides(t *testing.T) {
	for _, mode := range []string{"current", "incoming"} {
		t.Run(mode, func(t *testing.T) {
			root, git, write := mergeFixture(t)
			const file = "file ü.txt"
			git("switch", "topic")
			const binary = "raw\x00data\xff\n"
			write(file, binary)
			git("commit", "-am", "binary")
			git("switch", "main")
			git("rm", file)
			git("commit", "-m", "delete")
			tip := git("rev-parse", "topic")
			q := GitRequest{Operation: "Merge", Expected: mergeRequest(t, root, GitRequest{}).Revision, Tip: tip, Message: "merge topic"}
			mergeRequest(t, root, q)
			q.Expected = mergeRequest(t, root, GitRequest{}).Revision
			q.Operation, q.Name = "ReadConflict", file
			d := mergeRequest(t, root, q).Conflict
			if d.Current.Mode != "" || string(d.Incoming.Data) != binary {
				t.Fatal("wrong file sides")
			}
			q.Operation, q.Mode, q.ConflictRevision = "ResolveConflict", mode, d.Revision
			mergeRequest(t, root, q)
			if git("ls-files", "-u") != "" {
				t.Fatal("unmerged file")
			}
			data, err := os.ReadFile(filepath.Join(root, file))
			if mode == "current" && !os.IsNotExist(err) || mode == "incoming" && (err != nil || string(data) != binary) {
				t.Fatal("did not preserve selected side", err)
			}
		})
	}
}

func TestMergeLocalStrategy(t *testing.T) {
	root, git, _ := mergeFixture(t)
	q := GitRequest{Operation: "Merge", Expected: mergeRequest(t, root, GitRequest{}).Revision, Tip: git("rev-parse", "topic"), Message: "merge topic"}
	git("config", "branch.main.mergeOptions", "--squash")
	if _, e := Git(root, q); e == nil || !strings.Contains(e.Error(), "unsafe repository settings") {
		t.Fatal("accepted unreviewed local merge options", e)
	}
}
