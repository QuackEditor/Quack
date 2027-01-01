package remotehost

import (
	"errors"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/gitguard"
)

type gitRunner func(string, ...string) (string, error)

// The workspace push action targets the checked out branch's upstream.
// Send only its public identity and the state of the local tracking ref.
func extensionStatus(git gitRunner) (*extbridge.GitStatus, error) {
	s := &extbridge.GitStatus{Remotes: []extbridge.GitRemote{}}
	line := func(args ...string) string {
		out, e := git("", args...)
		if e != nil {
			return ""
		}
		return strings.TrimSuffix(out, "\n")
	}
	s.Branch = line("symbolic-ref", "-q", "--short", "HEAD")
	s.Head = line("rev-parse", "--verify", "HEAD")
	if s.Head != "" {
		s.Subject = line("log", "-1", "--format=%s", "--no-show-signature", s.Head, "--")
		if s.Branch != "" {
			info := line("for-each-ref", "--format=%(HEAD)%00%(upstream:remotename)%00%(upstream:remoteref)", "refs/heads/"+s.Branch)
			fields := strings.Split(info, "\x00")
			if len(fields) == 3 && fields[0] == "*" && strings.HasPrefix(fields[2], "refs/heads/") {
				if id := line("rev-parse", "--verify", "@{upstream}"); id != "" {
					s.Pushed = &extbridge.GitPush{Remote: fields[1], Branch: strings.TrimPrefix(fields[2], "refs/heads/"), UpToDate: id == s.Head}
				}
			}
		}
	}
	names, err := git("", "remote")
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(names, "\n") {
		if name == "" || strings.HasPrefix(name, "-") {
			continue
		}
		server, path := gitguard.RemoteAddress(line("remote", "get-url", "--", name))
		if server != "" {
			s.Remotes = append(s.Remotes, extbridge.GitRemote{Name: name, Server: server, Path: path})
		}
	}
	return s, nil
}

func checkedRemote(git gitRunner, name string, push bool) (string, error) {
	if name == "" || name == "." || strings.HasPrefix(name, "-") {
		return "", errors.New("Configure a remote first")
	}
	args := []string{"remote", "get-url"}
	if push {
		args = append(args, "--push")
	}
	address, e := git("", append(args, "--all", "--", name)...)
	dest := strings.TrimSpace(address)
	if e != nil || dest == "" || strings.HasPrefix(dest, "-") || strings.ContainsAny(dest, "\n\r") || strings.Contains(dest, "::") {
		return "", errors.New("Review the remote URL")
	}
	if scheme, _, ok := strings.Cut(dest, "://"); ok && scheme != "ssh" && scheme != "https" && scheme != "git" && scheme != "file" {
		return "", errors.New("Unsupported remote URL")
	}
	return dest, nil
}

// Switch only a clean repository. Never force a branch, reset a draft,
// create a guessed tracking branch, or replace ignored files.
func switchBranch(git gitRunner, q GitRequest, changes string) error {
	branch := q.Name
	if changes != "" {
		return errors.New("Review local changes before switching branches")
	}
	if branch == "" || strings.HasPrefix(branch, "-") || branch == "HEAD" || strings.ContainsAny(branch, "\x00\r\n") {
		return errors.New("Invalid branch name")
	}
	target := "refs/heads/" + branch
	if _, e := git("", "check-ref-format", target); e != nil {
		return errors.New("Invalid branch name")
	}
	if current, e := git("", "symbolic-ref", "-q", "HEAD"); e == nil && strings.TrimSpace(current) == target {
		return errors.New("Already on this branch")
	}
	if q.Operation == "Checkout" {
		if _, err := checkedRemote(git, q.Remote, false); err != nil {
			return err
		}
		if !strings.HasPrefix(q.Ref, "refs/") {
			return errors.New("Expected a complete ref")
		}
		if _, e := git("", "check-ref-format", q.Ref); e != nil {
			return errors.New("Invalid remote ref")
		}
		// A non-forced heads refspec will refuse a non-fast-forward update,
		// including when the existing branch has local-only commits.
		if _, e := git("", "fetch", "--no-recurse-submodules", "--no-tags", "--no-write-fetch-head", "--", q.Remote, q.Ref+":"+target); e != nil {
			return errors.New("Could not fast-forward the requested branch")
		}
	} else {
		tip, e := git("", "rev-parse", "--verify", target)
		if e != nil || q.Tip == "" || strings.TrimSpace(tip) != q.Tip {
			return errors.New("Branch changed · review again")
		}
	}
	_, err := git("", "switch", "--no-guess", "--no-overwrite-ignore", "--", branch)
	return err
}
