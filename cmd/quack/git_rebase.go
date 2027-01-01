package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// One line of an interactive rebase. The message replaces the one Git
// would use for a reworded commit or a group of squashed ones.
type rebaseStep struct {
	Action, ID string
	Message    string `json:",omitempty"`
}

type rebaseCommit struct {
	id, message, author, email string
	when                       int64
	published                  bool
}

func (c rebaseCommit) subject() string {
	line, _, _ := strings.Cut(c.message, "\n")
	return line
}

// A longer list is of no use to anyone, and Git would replay all of it.
const maxRebase = 500

// The picker can only use the first maxRebase commits. In a repository
// without a remote the full list could be the entire history.
func unpublishedCommits(ctx context.Context, root string, span ...string) (map[string]bool, error) {
	args := append([]string{"rev-list", "-n" + strconv.Itoa(maxRebase)}, span...)
	local, err := gitRun(ctx, root, "", append(args, "--not", "--remotes")...)
	if err != nil {
		return nil, err
	}
	unpublished := map[string]bool{}
	for id := range strings.FieldsSeq(local) {
		unpublished[id] = true
	}
	return unpublished, nil
}

// List the commits after base, oldest first. Without a base, start at the
// first commit of the history.
func readRebase(ctx context.Context, s syncSnapshot, base string) ([]rebaseCommit, error) {
	span := []string{s.Head}
	if base != "" {
		span = append(span, "^"+base)
	}
	// Ask for one extra commit to distinguish the limit from an exact fit.
	args := []string{"log", "-z", "-n" + strconv.Itoa(maxRebase+1), "--reverse", "--topo-order", "--no-show-signature", "--no-notes", "--no-color", "--format=%H%x00%P%x00%aN%x00%aE%x00%ct%x00%B"}
	out, err := gitCommand(ctx, s.Root, append(append(args, span...), "--")...).Output()
	if err != nil {
		return nil, err
	}
	unpublished, err := unpublishedCommits(ctx, s.Root, span...)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	var list []rebaseCommit
	for ; len(fields) >= 6; fields = fields[6:] {
		id := fields[0]
		if strings.Contains(fields[1], " ") {
			return nil, fmt.Errorf("Start after merge %.7s · its commits can't be reordered", id)
		}
		if len(list) == maxRebase {
			return nil, fmt.Errorf("Choose a later commit · the limit is %d", maxRebase)
		}
		c := rebaseCommit{id: id, author: fields[2], email: fields[3], message: strings.TrimSpace(fields[5]), published: !unpublished[id]}
		c.when, _ = strconv.ParseInt(fields[4], 10, 64)
		list = append(list, c)
	}
	if len(list) == 0 {
		return nil, errors.New("No commits to rebase")
	}
	return list, nil
}

func folds(action string) bool { return action == "squash" || action == "fixup" }

func checkSteps(steps []rebaseStep) error {
	kept := false
	for _, v := range steps {
		if v.Action == "drop" {
			continue
		}
		if !kept && folds(v.Action) {
			return errors.New("No earlier commit to " + v.Action + " into")
		}
		kept = true
	}
	if !kept {
		return errors.New("Keep at least one commit")
	}
	return nil
}

// Git removes lines that start with its comment character from edited
// messages. Pick one that none of them use, so that "#12" stays.
func commentChar(messages []string) string {
	for _, c := range "#;@!$%^&|:~=" {
		if !slices.ContainsFunc(messages, func(m string) bool {
			return strings.HasPrefix(m, string(c)) || strings.Contains(m, "\n"+string(c))
		}) {
			return string(c)
		}
	}
	return "#"
}

func (g gitGoal) rebaseArgs() []string {
	args := []string{"rebase", "--interactive", "--no-autostash", "--no-autosquash", "--no-rebase-merges", "--empty=drop"}
	if g.ID != "" {
		args = append(args, "--onto", g.ID)
	}
	if g.Base == "" {
		return append(args, "--root")
	}
	return append(args, g.Base)
}

// Run Git with this executable as its editor, which fills in what the
// recovery record holds. The record outlives this window, so that a rebase
// resumed later still gets its messages. Without one, nothing changes.
func (g gitGoal) run(ctx context.Context, root, stdin string, args ...string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	config := []string{"-c", "rebase.updateRefs=false"}
	if g.Comment != "" {
		config = append(config, "-c", "core.commentChar="+g.Comment)
	}
	cmd := gitCommand(ctx, root, append(config, args...)...)
	editor := "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'" // for Git's shell
	cmd.Env = append(os.Environ(), "QUACK_GIT_EDIT="+root, "GIT_EDITOR="+editor, "GIT_SEQUENCE_EDITOR="+editor)
	return runGit(cmd, stdin)
}

// The short-lived copy of the editor that Git starts. It gets either the
// list of steps or the message of a new commit.
func gitEditorMain(root string) int {
	r, err := loadSyncRecord(root)
	if err == nil {
		err = r.fillIn(os.Args[len(os.Args)-1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// The words of the last line Git worked on in an interactive rebase.
func lastStep(dir string) []string {
	done, err := os.ReadFile(filepath.Join(dir, "done"))
	if err != nil {
		return nil
	}
	lines := bytes.Split(bytes.TrimSpace(done), []byte("\n"))
	return strings.Fields(string(lines[len(lines)-1]))
}

func (r *syncRecord) fillIn(path string) error {
	if r == nil || len(r.Goal.Steps) == 0 {
		return nil
	}
	if filepath.Base(path) == "git-rebase-todo" {
		var out strings.Builder
		for _, v := range r.Goal.Steps {
			fmt.Fprintln(&out, v.Action, v.ID)
		}
		return os.WriteFile(path, []byte(out.String()), 0600)
	}
	// The last finished step is the commit being written. For a group of
	// squashed commits Git asks once, after the last one.
	f := lastStep(filepath.Join(filepath.Dir(path), "rebase-merge"))
	if len(f) < 2 || len(f[1]) < 7 {
		return nil // not a commit of the rebase
	}
	for _, v := range r.Goal.Steps {
		if v.Action != f[0] && v.Action[:1] != f[0] {
			continue // of another rebase, started after this one was aborted elsewhere
		}
		if strings.HasPrefix(v.ID, f[1]) && v.Message != "" {
			return os.WriteFile(path, []byte(v.Message+"\n"), 0600)
		}
	}
	return nil
}
