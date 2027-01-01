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

// CheckoutRefsArgs lists the target commit and its date for each ref.
func CheckoutRefsArgs() []string {
	return []string{"for-each-ref", "--format=%(committerdate:unix)%(*committerdate:unix)%09%(refname)%09%(symref)%09%(objecttype)%09%(objectname)%09%(*objecttype)%09%(*objectname)", "refs/heads", "refs/remotes", "refs/tags"}
}

// Switch only a clean repository. Never force a branch, reset a draft,
// create a guessed tracking branch, or replace ignored files.
func switchBranch(git gitRunner, q GitRequest, changes string) error {
	branch := q.Name
	if changes != "" {
		return errors.New("Review local changes before switching branches")
	}
	if q.Operation == "Switch" {
		// A detached commit must remain reachable after the switch.
		if _, err := git("", "symbolic-ref", "-q", "HEAD"); err != nil {
			if !objectID(q.Tip) {
				return errors.New("Invalid checkout target")
			}
			orphan, err := git("", "rev-list", "--max-count=1", "HEAD", "--not", q.Tip, "--glob=refs/*")
			if err != nil || orphan != "" {
				return errors.New("Keep detached work on a branch before switching")
			}
		}
		if q.Ref != "" {
			return switchNamedRef(git, q)
		}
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

// Resolve tags and remote-tracking refs locally. Never fetch or advance an
// existing branch when the picker offers a detached or tracking checkout.
func switchNamedRef(git gitRunner, q GitRequest) error {
	remote := strings.HasPrefix(q.Ref, "refs/remotes/")
	if !objectID(q.Tip) || !remote && !strings.HasPrefix(q.Ref, "refs/tags/") {
		return errors.New("Invalid checkout target")
	}
	if _, err := git("", "check-ref-format", q.Ref); err != nil {
		return errors.New("Invalid checkout ref")
	}
	tip, err := git("", "rev-parse", "--verify", q.Ref+"^{commit}")
	if err != nil || strings.TrimSpace(tip) != q.Tip {
		return errors.New("Branch or tag changed · review again")
	}
	if q.Mode == "track" {
		_, name, ok := strings.Cut(strings.TrimPrefix(q.Ref, "refs/remotes/"), "/")
		if !remote || !ok || name == "" || strings.HasPrefix(name, "-") || name == "HEAD" {
			return errors.New("Invalid tracking branch")
		}
		_, err = git("", "switch", "--no-guess", "--no-overwrite-ignore", "--track", "-c", name, "--", q.Ref)
	} else {
		_, err = git("", "switch", "--no-guess", "--no-overwrite-ignore", "--detach", "--", q.Tip)
	}
	return err
}
