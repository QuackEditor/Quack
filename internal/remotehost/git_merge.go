package remotehost

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/localfile"
)

type MergePlan struct {
	Base, Counts               string
	FastForward, AlreadyMerged bool
}

func objectID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	_, e := hex.DecodeString(id)
	return e == nil
}

// A branch name is only a condition on an already reviewed object. It
// never becomes the argument to merge, even when it still has the same tip.
func mergePlan(git gitRunner, q GitRequest) (*MergePlan, error) {
	if !objectID(q.Tip) {
		return nil, errors.New("Expected a complete commit ID")
	}
	if q.Ref != "" {
		if !(strings.HasPrefix(q.Ref, "refs/heads/") || strings.HasPrefix(q.Ref, "refs/remotes/") || strings.HasPrefix(q.Ref, "refs/tags/")) {
			return nil, os.ErrInvalid
		}
		if _, e := git("", "check-ref-format", q.Ref); e != nil {
			return nil, os.ErrInvalid
		}
		tip, e := git("", "rev-parse", "--verify", q.Ref+"^{commit}")
		if e != nil || strings.TrimSpace(tip) != q.Tip {
			return nil, errors.New("Merge source changed · review again")
		}
	}
	head, e := git("", "rev-parse", "--verify", "HEAD")
	if e != nil {
		return nil, errors.New("Commit on the current branch first")
	}
	if _, e = git("", "symbolic-ref", "-q", "HEAD"); e != nil {
		return nil, errors.New("Switch to a branch before merging")
	}
	base, e := git("", "merge-base", "HEAD", q.Tip)
	if e != nil {
		return nil, errors.New("No common ancestor to merge")
	}
	base = strings.TrimSpace(base)
	counts, e := git("", "rev-list", "--left-right", "--count", "HEAD..."+q.Tip, "--")
	if e != nil {
		return nil, e
	}
	return &MergePlan{Base: base, Counts: strings.TrimSpace(counts), FastForward: base == strings.TrimSpace(head), AlreadyMerged: base == q.Tip}, nil
}

func mergeState(dir string) (head, msg string, err error) {
	data, e := localfile.ReadIn(dir, "MERGE_HEAD", 1024)
	if errors.Is(e, os.ErrNotExist) {
		return "", "", nil
	}
	if e != nil {
		return "", "", e
	}
	head = strings.TrimSpace(string(data))
	if !objectID(head) {
		return "", "", errors.New("Finish this multi-head merge with Git")
	}
	if data, e = localfile.ReadIn(dir, "MERGE_MSG", 1<<20); e == nil {
		msg, _, _ = strings.Cut(string(data), "\n# Conflicts:")
		msg = strings.TrimSpace(msg)
	}
	return head, msg, nil
}

func startMerge(git gitRunner, dir string, q GitRequest) (string, error) {
	plan, e := mergePlan(git, q)
	if e != nil {
		return "", e
	}
	if plan.AlreadyMerged {
		return "", errors.New("Already merged")
	}
	if dirty, e := git("", "status", "--porcelain", "--untracked-files=no", "--ignore-submodules=dirty"); e != nil || dirty != "" {
		return "", errors.New("Commit or stash tracked changes before merging")
	}
	if strings.TrimSpace(q.Message) == "" {
		return "", errors.New("Enter a merge message")
	}
	args := []string{"-c", "rerere.enabled=false", "merge", "--no-autostash", "--no-edit", "--no-overwrite-ignore"}
	switch q.Mode {
	case "":
		args = append(args, "--ff", "--commit")
	case "commit":
		args = append(args, "--no-ff", "--commit")
	case "review":
		args = append(args, "--no-ff", "--no-commit")
	default:
		return "", os.ErrInvalid
	}
	_, e = git("", append(args, "-m", q.Message, "--", q.Tip)...)
	head, _, check := mergeState(dir)
	if check != nil {
		return "", check
	}
	// A merge that paused on conflicts is a successful transition into
	// review, including if commit creation stopped after a clean merge.
	if head == q.Tip {
		return head, nil
	}
	if e != nil {
		return "", errors.New("Merge stopped · check the working tree and untracked paths")
	}
	return "", nil
}

// Bind an abort confirmation to the actual conflict results on disk.
// Porcelain status alone does not change while editing a conflicted file.
func abortRevision(git gitRunner, root string) (string, error) {
	raw, e := git("", "diff", "--name-only", "--no-renames", "--no-ext-diff", "--no-textconv", "-z", "--")
	if e != nil {
		return "", e
	}
	hash := sha256.New()
	for name := range strings.SplitSeq(raw, "\x00") {
		if name == "" {
			continue
		}
		path, e := nativeName(name)
		if e != nil {
			return "", e
		}
		f, e := mergeDisk(root, path)
		if e != nil {
			return "", e
		}
		fmt.Fprintf(hash, "%s\x00%s\x00%x", name, f.Mode, sha256.Sum256(f.Data))
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func finishMerge(git gitRunner, root, dir string, q GitRequest) error {
	if _, e := os.Lstat(filepath.Join(dir, "MERGE_AUTOSTASH")); !os.IsNotExist(e) {
		return errors.New("Finish this autostash merge with Git")
	}
	if q.Operation == "AbortMerge" {
		rev, e := abortRevision(git, root)
		if e != nil {
			return e
		}
		if rev != q.ConflictRevision {
			return errors.New("Merge files changed · review again")
		}
		if _, e = git("", "merge", "--abort"); e != nil {
			return errors.New("Git could not abort safely · check local changes")
		}
		return nil
	}
	if left, e := git("", "ls-files", "-u", "-z"); e != nil || left != "" {
		return errors.New("Resolve every conflict before continuing")
	}
	if strings.TrimSpace(q.Message) == "" {
		return errors.New("Enter a merge message")
	}
	_, e := git(q.Message, "commit", "-F", "-")
	if e != nil {
		return errors.New("Could not create the merge commit · check the repository and author settings")
	}
	return nil
}
