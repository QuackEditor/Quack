package remotehost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/gitguard"
)

// Only expose the operations the workspace review can submit. The project
// cannot supply Git flags, environment, commands or credentials.
type GitRequest struct {
	IncludeIgnored                     bool   `json:",omitempty"`
	Mode, ConflictRevision             string `json:",omitempty"`
	Result                             []byte `json:"-"`
	Operation, Expected, Name, Message string
	Remote, Ref, Tip                   string `json:",omitempty"`
}

// StreamGraph runs only the fixed graph and count commands. The client
// sends full object IDs on stdin so a ref change cannot reorder later pages.
func StreamGraph(root string, q GitRequest, tips string, out io.Writer) error {
	if q.Operation != "Graph" && q.Operation != "GraphCount" {
		return os.ErrInvalid
	}
	for id := range strings.SplitSeq(strings.TrimSuffix(tips, "\n"), "\n") {
		if !objectID(id) {
			return os.ErrInvalid
		}
	}
	_, err := gitContext(context.Background(), root, q, tips, out)
	return err
}

func patchOptions() []string {
	return []string{"--raw", "-z", "--patch", "--unified=3", "--inter-hunk-context=0", "--no-textconv", "--no-color", "--submodule=short"}
}

type GitReply struct {
	Ignored                                []byte               `json:",omitempty"`
	MergeHead, MergeMessage, AbortRevision string               `json:",omitempty"`
	Plan                                   *MergePlan           `json:",omitempty"`
	Conflict                               *MergeConflict       `json:",omitempty"`
	Diverged                               bool                 `json:",omitempty"`
	Extension                              *extbridge.GitStatus `json:",omitempty"`
	Data                                   []byte               `json:",omitempty"`
	Status                                 []byte
	Revision, Remote, Branch               string
	Uncertain                              bool
}

func Git(root string, q GitRequest) (GitReply, error) {
	return GitContext(context.Background(), root, q)
}

func GitContext(ctx context.Context, root string, q GitRequest) (GitReply, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return gitContext(ctx, root, q, "", nil)
}

func gitContext(ctx context.Context, root string, q GitRequest, tips string, stream io.Writer) (GitReply, error) {
	var reply GitReply
	// Read-only history requests have a separate, bounded reply. Never run
	// them through the mutation lock or let an oversized blob fill memory.
	var history bool
	run := func(input string, args ...string) (string, error) {
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = root
		c.WaitDelay = time.Second
		c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		c.Stdin = strings.NewReader(input)
		if history && stream != nil {
			c.Stdout = stream
			return "", c.Run()
		}
		if history {
			pipe, err := c.StdoutPipe()
			if err != nil {
				return "", err
			}
			if err = c.Start(); err != nil {
				return "", err
			}
			const limit = 32 << 20
			b, e := io.ReadAll(io.LimitReader(pipe, limit+1))
			pipe.Close()
			err = c.Wait()
			if e != nil {
				return "", e
			}
			if len(b) > limit {
				return "", errors.New("Git preview too large")
			}
			reply.Data = b
			return "", err
		}
		out, err := c.Output()
		return string(out), err
	}
	config, err := run("", "--no-pager", "-c", "safe.bareRepository=explicit", "config", "--no-includes", "--show-scope", "--null", "--list")
	if err != nil {
		return reply, err
	}
	hooks, err := gitguard.Hooks([]byte(config))
	if err != nil {
		return reply, err
	}
	git := func(input string, args ...string) (string, error) {
		flags := []string{"--no-optional-locks", "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + hooks, "-c", "submodule.recurse=false", "-c", "diff.ignoreSubmodules=dirty", "-c", "protocol.ext.allow=never"}
		return run(input, append(flags, args...)...)
	}
	prefix, err := git("", "rev-parse", "--show-prefix")
	if err != nil || strings.TrimSpace(prefix) != "" {
		return reply, errors.New("Open the top-level Git folder")
	}
	switch q.Operation {
	case "ExtensionStatus":
		reply.Extension, err = extensionStatus(git)
		return reply, err
	case "MergeRefs":
		history = true
		_, err = git("", "for-each-ref", "--sort=-committerdate", "--format=%(objectname)%00%(refname)%00%(symref)%00%(*objectname)", "refs/heads", "refs/remotes", "refs/tags")
		return reply, err
	case "MergePatch":
		plan, e := mergePlan(git, q)
		if e != nil {
			return reply, e
		}
		args := append([]string{"diff", "--no-abbrev", "--no-ext-diff", "--no-relative", "--find-renames", "--ignore-submodules=dirty"}, patchOptions()...)
		history = true
		_, err = git("", append(args, plan.Base, q.Tip, "--")...)
		return reply, err
	case "CheckoutRefs":
		history = true
		_, err = git("", CheckoutRefsArgs()...)
		return reply, err
	case "Branches":
		history = true
		_, err = git("", "for-each-ref", "--sort=-committerdate", "--format=%(objectname)%00%(refname:strip=2)", "refs/heads")
		return reply, err
	case "Graph", "GraphCount":
		if stream == nil {
			return reply, os.ErrInvalid
		}
		history = true
		if q.Operation == "GraphCount" {
			_, err = git(tips, "rev-list", "--count", "--stdin")
			return reply, err
		}
		format := "--format=%H%x00%ct%x00%aN%x00%aE%x00%s%x00%P"
		if q.Mode == "message" {
			format += "%x00%B"
		}
		args := []string{"log", "--no-show-signature", "--no-notes", "--no-decorate", "--no-color", "-z", "--date-order", format, "--stdin"}
		if q.Name != "" {
			name, e := nativeName(q.Name)
			if e != nil {
				return reply, e
			}
			args = append(args, "--full-history", "--", ":(top,literal)"+filepath.ToSlash(name))
		}
		_, err = git(tips, args...)
		return reply, err
	case "Timeline":
		name, e := nativeName(q.Name)
		if e != nil {
			return reply, e
		}
		if _, e = git("", "rev-parse", "--verify", "HEAD"); e != nil {
			return reply, nil
		}
		history = true
		_, err = git("", "log", "--no-show-signature", "--no-notes", "--no-decorate", "--no-color", "-z", "--max-count=500", "--follow", "--raw", "--numstat", "--no-abbrev", "--no-relative", "--format=%H%x00%ct%x00%aN%x00%aE%x00%s", "HEAD", "--", ":(top,literal)"+filepath.ToSlash(name))
		return reply, err
	case "StagedPatch", "WorkingPatch":
		args := []string{"diff", "--no-abbrev", "--no-ext-diff", "--no-relative", "--ignore-submodules=dirty"}
		if q.Operation == "StagedPatch" {
			args = append(args, "--cached")
		}
		args = append(args, patchOptions()...)
		history = true
		args = append(args, "--")
		if q.Name != "" {
			name, e := nativeName(q.Name)
			if e != nil {
				return reply, e
			}
			args = append(args, ":(top,literal)"+filepath.ToSlash(name))
		}
		_, err = git("", args...)
		return reply, err
	case "RangePatch":
		base, tip, ok := strings.Cut(q.Name, "..")
		if !ok || !objectID(base) || !objectID(tip) {
			return reply, errors.New("Expected two complete Git object IDs")
		}
		args := append([]string{"diff", "--no-abbrev", "--no-ext-diff", "--no-relative", "--find-renames", "--ignore-submodules=dirty"}, patchOptions()...)
		history = true
		_, err = git("", append(args, base, tip, "--")...)
		return reply, err
	case "CommitMessage", "FormatPatch", "CommitPatch", "Blob":
		if len(q.Name) != 40 && len(q.Name) != 64 {
			return reply, errors.New("Expected a complete Git object ID")
		}
		if _, e := hex.DecodeString(q.Name); e != nil {
			return reply, e
		}
		if q.Operation == "CommitMessage" {
			history = true
			_, err = git("", "log", "-1", "--no-show-signature", "--format=%B", q.Name, "--")
			return reply, err
		}
		if q.Operation == "FormatPatch" {
			history = true
			_, err = git("", "format-patch", "-1", "--stdout", "--no-cover-letter", "--signature=Quack", "--src-prefix=a/", "--dst-prefix=b/", "--binary", "--no-color", "--no-ext-diff", q.Name, "--")
			return reply, err
		}
		if q.Operation == "CommitPatch" {
			// A merge is compared with its actual first parent, not a lane from
			// the graph or a commit inferred from display order.
			raw, e := git("", "rev-list", "--parents", "-1", q.Name, "--")
			ids := strings.Fields(raw)
			if e != nil || len(ids) == 0 || ids[0] != q.Name {
				return reply, errors.New("Invalid Git commit")
			}
			args := append([]string{"diff-tree", "--root", "--no-commit-id", "-r", "--no-abbrev", "--no-relative", "--find-renames", "--no-ext-diff", "--ignore-submodules=dirty"}, patchOptions()...)
			if len(ids) > 1 {
				args = append(args, ids[1])
			}
			history = true
			_, err = git("", append(args, q.Name, "--")...)
			return reply, err
		}
		history = true
		_, err = git("", "cat-file", "blob", q.Name)
		return reply, err
	}
	dir, err := git("", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return reply, err
	}
	dir = strings.TrimSuffix(dir, "\n")
	readOnly := q.Operation == "" || q.Operation == "ReadConflict" || q.Operation == "MergePlan" || q.Operation == "ReviewAbort"
	if !readOnly {
		lock := filepath.Join(dir, "quack-workspace.lock")
		f, e := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return reply, errors.New("Another Git operation is running")
		}
		f.Close()
		defer os.Remove(lock)
	}
	merge, message, mergeErr := mergeState(dir)
	if mergeErr != nil && q.Operation != "" {
		return reply, mergeErr
	}
	reply.MergeHead, reply.MergeMessage = merge, message
	if q.Operation != "" {
		for _, operation := range []string{"CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
			if _, e := os.Stat(filepath.Join(dir, operation)); !os.IsNotExist(e) {
				return reply, errors.New("Finish pending Git work first")
			}
		}
		switch q.Operation {
		case "ReadConflict", "ResolveConflict", "SaveConflict", "ReviewAbort", "ContinueMerge", "AbortMerge":
			if merge == "" || q.Tip != merge {
				return reply, errors.New("Merge changed · review again")
			}
		default:
			if merge != "" {
				return reply, errors.New("Finish the merge first")
			}
		}
	}
	status, err := git("", "status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind", "--renames", "--ignore-submodules=dirty", "--untracked-files=all")
	if err != nil {
		return reply, err
	}
	reply.Status = []byte(status)
	upstream, _ := git("", "for-each-ref", "--points-at=HEAD", "--format=%(HEAD)%00%(upstream:remotename)%00%(upstream:remoteref)", "refs/heads")
	for line := range strings.SplitSeq(upstream, "\n") {
		f := strings.Split(line, "\x00")
		if len(f) == 3 && f[0] == "*" && strings.HasPrefix(f[2], "refs/heads/") {
			reply.Remote, reply.Branch = f[1], strings.TrimPrefix(f[2], "refs/heads/")
			break
		}
	}
	// Even with --no-ahead-behind, a successful push changes branch.ab
	// from "+? -?" to "+0 -0". It is a display hint, not part of the
	// reviewed HEAD, index, working tree or destination. Only normalize
	// headers, so a similarly named file never disappears from the review.
	var reviewed strings.Builder
	for strings.HasPrefix(status, "# ") {
		field, rest, _ := strings.Cut(status, "\x00")
		status = rest
		if !strings.HasPrefix(field, "# branch.ab ") {
			reviewed.WriteString(field)
			reviewed.WriteByte(0)
		}
	}
	reviewed.WriteString(status)
	reply.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(reviewed.String()+"\x00"+config+"\x00"+upstream+"\x00"+merge+"\x00"+message)))
	if q.Operation == "" {
		// Ignored names are for display only. Keep them out of the
		// worktree revision and the clean checks used by Git operations.
		if q.IncludeIgnored {
			ignored, err := git("", "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
			if err != nil {
				return reply, err
			}
			reply.Ignored = []byte(ignored)
		}
		return reply, nil
	}
	reply.Status = nil
	if q.Expected != reply.Revision {
		return reply, errors.New("Repository changed · review again")
	}
	switch q.Operation {
	case "MergePlan":
		reply.Plan, err = mergePlan(git, q)
		return reply, err
	case "Merge":
		reply.MergeHead, err = startMerge(git, dir, q)
		return reply, err
	case "ReviewAbort":
		reply.AbortRevision, err = abortRevision(git, root)
		return reply, err
	case "AbortMerge", "ContinueMerge":
		return reply, finishMerge(git, root, dir, q)
	case "ReadConflict", "SaveConflict", "ResolveConflict":
		name, e := nativeName(q.Name)
		if e != nil {
			return reply, e
		}
		d, e := readMergeConflict(git, root, name)
		if e != nil {
			return reply, e
		}
		if q.Operation == "ReadConflict" {
			reply.Conflict = d
			return reply, nil
		}
		return reply, resolveMergeFile(git, root, name, d, q)
	case "Switch", "Checkout":
		err = switchBranch(git, q, status)
	case "Stage", "Unstage":
		name, e := nativeName(q.Name)
		if e != nil {
			return reply, e
		}
		if q.Operation == "Stage" {
			_, err = git("", "--literal-pathspecs", "add", "--", name)
		} else {
			_, err = git("", "--literal-pathspecs", "restore", "--staged", "--", name)
		}
	case "Commit":
		if strings.TrimSpace(q.Message) == "" {
			return reply, errors.New("Enter a commit message")
		}
		_, err = git(q.Message, "commit", "-F", "-")
	case "Push", "CheckPush", "Pull", "Fetch":
		r := reply.Remote
		if r == "" || strings.HasPrefix(r, "-") || r == "." {
			return reply, errors.New("Configure an upstream remote first")
		}
		dest, e := checkedRemote(git, r, q.Operation == "Push" || q.Operation == "CheckPush")
		if e != nil {
			return reply, e
		}
		ref := "refs/heads/" + reply.Branch
		if _, e = git("", "check-ref-format", ref); e != nil {
			return reply, errors.New("Invalid upstream branch")
		}
		if q.Operation == "Push" || q.Operation == "CheckPush" {
			head, e := git("", "rev-parse", "--verify", "HEAD")
			if e != nil {
				return reply, e
			}
			head = strings.TrimSpace(head)
			// A lost SSH reply may hide a successful push. Check the same
			// reviewed destination under the operation lock without writing.
			if q.Operation == "CheckPush" {
				if q.Name != head {
					return reply, errors.New("Local branch changed during verification")
				}
				err = errors.New("The destination does not have this commit")
			} else {
				_, err = git("", "push", "--no-follow-tags", "--recurse-submodules=no", "--", r, head+":"+ref)
			}
			if err != nil {
				actual, e := git("", "ls-remote", "--refs", "--", dest, ref)
				if e != nil {
					reply.Uncertain = true
				} else if strings.HasPrefix(actual, head+"\t") {
					err = nil
				}
			}
		} else {
			if q.Operation == "Pull" {
				dirty, e := git("", "status", "--porcelain", "--ignored", "--untracked-files=normal")
				if e != nil || dirty != "" {
					return reply, errors.New("Review working and ignored files before pulling")
				}
			}
			_, err = git("", "fetch", "--no-recurse-submodules", "--", r, ref)
			if q.Operation == "Pull" && err == nil {
				tip, e := git("", "rev-parse", "--verify", "FETCH_HEAD^{commit}")
				if e != nil {
					return reply, e
				}
				tip = strings.TrimSpace(tip)
				if plan, e := mergePlan(git, GitRequest{Tip: tip}); e == nil && !plan.AlreadyMerged && !plan.FastForward {
					reply.Diverged = true
					reply.Data = []byte(tip)
					return reply, errors.New("Branches diverged · review a merge")
				}
				_, err = git("", "merge", "--ff-only", "--no-edit", "--no-overwrite-ignore", tip)
			}
		}
	default:
		return reply, os.ErrInvalid
	}
	if err != nil {
		return reply, fmt.Errorf("%s failed on the remote host · %w", q.Operation, err)
	}
	return reply, nil
}
