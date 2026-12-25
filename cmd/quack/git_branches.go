package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

func (a *app) syncMenu(title string, items ...revisionAction) {
	names := make([]string, len(items))
	for i, v := range items {
		names[i] = v.label
	}
	a.choices(title, names, func(i int) {
		if items[i].run != nil {
			items[i].run()
		}
	})
}
func (a *app) syncInput(hint, initial string, done func(string)) {
	p := &commandPalette{focus: a.focus, hint: hint, submit: done}
	p.field.set(initial)
	p.field.selectAll()
	a.showPicker(p)
}
func (a *app) syncConfirm(title string, ok func()) {
	a.syncMenu("Confirm", revisionAction{"Cancel", nil}, revisionAction{title, ok})
}
func (a *app) confirmName(action, name string, ok func()) {
	a.syncInput(action+" · Type "+name, "", func(text string) {
		if text != name {
			a.message("Name does not match · canceled")
			return
		}
		ok()
	})
}
func checkBranchName(ctx context.Context, root, name string) error {
	if strings.HasPrefix(name, "-") || name == "HEAD" {
		return errors.New("Invalid branch name")
	}
	if _, err := gitRun(ctx, root, "", "check-ref-format", "refs/heads/"+name); err != nil {
		return errors.New("Invalid branch name")
	}
	return nil
}
func branchCheck(ctx context.Context, s syncSnapshot, name, id string) error {
	if name != s.Branch {
		info, err := gitRun(ctx, s.Root, "", "worktree", "list", "--porcelain", "-z")
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(info, "\x00"), "branch refs/heads/"+name) {
			return errors.New("Branch checked out in another working tree")
		}
	}
	now, err := gitRun(ctx, s.Root, "", "rev-parse", "--verify", "refs/heads/"+name)
	if err != nil || now != id {
		return errCheckoutMoved
	}
	return nil
}
func (a *app) localActions(s syncSnapshot, id, name string) []menuAction {
	if id == "" || s.Root == "" {
		return nil
	}
	edit := func(action string, rename bool) {
		a.syncInput(action, "", func(newName string) {
			a.syncChange(s, action, false, func(ctx context.Context) error {
				if err := checkBranchName(ctx, s.Root, newName); err != nil {
					return err
				}
				args := []string{"branch", "--no-track", "--", newName, id}
				if rename {
					if e := branchCheck(ctx, s, name, id); e != nil {
						return e
					}
					args = []string{"branch", "-m", "--", name, newName}
				}
				_, err := gitRun(ctx, s.Root, "", args...)
				return err
			}, nil)
		})
	}
	actions := []menuAction{{icon: iconBranch, label: "Create Branch Here", run: func() { edit("Create branch", false) }}}
	if name == "" {
		return actions
	}
	actions = append(actions, a.refAction(s, iconRename, "Rename %s", func() { edit("Rename "+name, true) }, "refs/heads/"+name))
	if name != s.Branch {
		actions = append(actions, a.refAction(s, iconTrash, "Delete local %s", func() {
			a.syncTask("Checking branch", func(ctx context.Context) (func(), error) {
				out, e := gitRun(ctx, s.Root, "", "log", "--no-show-signature", "--format=%H %s", s.Head+".."+id, "--")
				return func() {
					del := func() {
						a.syncChange(s, "Delete "+name, false, func(ctx context.Context) error {
							if e := branchCheck(ctx, s, name, id); e != nil {
								return e
							}
							_, e := gitRun(ctx, s.Root, "", "branch", "-D", "--", name)
							return e
						}, nil)
					}
					if out == "" {
						a.syncConfirm("Delete local branch "+name, del)
						return
					}
					list := strings.Split(out, "\n")
					ids := make([]string, len(list))
					for i, entry := range list {
						id, title, _ := strings.Cut(entry, " ")
						if len(id) >= 7 {
							ids[i] = id
							list[i] = id[:7] + "  " + title
						}
					}
					list = append(list, "Force Delete "+name)
					a.choices("Unmerged into "+s.Branch, list, func(i int) {
						if i == len(list)-1 {
							a.confirmName("Force delete", name, del)
							return
						}
						if ids[i] != "" {
							a.syncHistory(s)
							a.inspectCommit(ids[i], 0, "", 0)
						}
					})
				}, e
			})
		}, "refs/heads/"+name))
	}
	return actions
}

func (a *app) chooseRemote(s syncSnapshot, title string, pick func(string)) {
	a.choices(title, s.Remotes, func(i int) { pick(s.Remotes[i]) })
}
func (a *app) setSyncTarget(s syncSnapshot, push bool) {
	if s.Branch == "" {
		a.message("Checkout a local branch first")
		return
	}
	hint := "Pull from"
	if push {
		hint = "Push to"
	}
	a.chooseRemote(s, hint, func(remote string) {
		prefix := "refs/remotes/" + remote + "/"
		var branches []string
		for ref := range s.Refs {
			if strings.HasPrefix(ref, prefix) {
				branches = append(branches, strings.TrimPrefix(ref, prefix))
			}
		}
		slices.Sort(branches)
		if len(branches) == 0 {
			a.message("Fetch " + remote + " first")
			return
		}
		a.choices(hint+" "+remote, branches, func(i int) {
			branch := branches[i]
			a.syncChange(s, hint+" "+remote+"/"+branch, false, func(ctx context.Context) error {
				if !push {
					_, e := gitRun(ctx, s.Root, "", "branch", "--set-upstream-to="+prefix+branch, "--", s.Branch)
					return e
				}
				key := "branch." + s.Branch + "."
				if _, e := gitRun(ctx, s.Root, "", "config", "--local", "--", key+"pushRemote", remote); e != nil {
					return e
				}
				_, e := gitRun(ctx, s.Root, "", "config", "--local", "--", key+"quackPushBranch", branch)
				return e
			}, nil)
		})
	})
}
func checkRemoteURL(addr string) error {
	if addr == "" || strings.HasPrefix(addr, "-") || strings.ContainsAny(addr, "\r\n") || strings.Contains(addr, "::") && !strings.Contains(addr, "[") {
		return errors.New("Invalid remote address")
	}
	if strings.Contains(addr, "://") {
		u, e := url.Parse(addr)
		if e != nil {
			return errors.New("Invalid remote URL")
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git", "file":
		default:
			return errors.New("Use an HTTPS, SSH, Git or file URL")
		}
		if u.RawQuery != "" || u.Fragment != "" || u.User != nil && u.Scheme != "ssh" {
			return errors.New("Keep credentials out of remote URLs")
		}
		if _, ok := u.User.Password(); ok {
			return errors.New("Keep credentials out of remote URLs")
		}
	}
	return nil
}
func (a *app) manageRemotes(s syncSnapshot) {
	change := func(args ...string) {
		a.syncChange(s, "Remote "+args[0], false, func(ctx context.Context) error {
			if strings.HasPrefix(args[1], "-") || strings.TrimSpace(args[1]) == "" || args[0] == "rename" && strings.HasPrefix(args[2], "-") {
				return errors.New("Invalid remote name")
			}
			if args[0] == "add" || args[0] == "set-url" {
				if e := checkRemoteURL(args[2]); e != nil {
					return e
				}
			}
			_, err := gitRun(ctx, s.Root, "", append([]string{"remote"}, args...)...)
			if err != nil {
				return fmt.Errorf("Could not %s remote · check the name and URL", args[0])
			}
			return nil
		}, nil)
	}
	names := append([]string{"Add Remote"}, s.Remotes...)
	a.choices("Manage remotes", names, func(i int) {
		if i == 0 {
			a.syncInput("Remote name", "", func(name string) { a.syncInput("Remote URL", "", func(addr string) { change("add", name, addr) }) })
			return
		}
		remote := names[i]
		var deps []string
		for k, v := range s.Config {
			if v == remote && (strings.HasSuffix(k, ".remote") || strings.HasSuffix(k, ".pushremote")) {
				key := strings.TrimPrefix(k, "branch.")
				deps = append(deps, key[:strings.LastIndexByte(key, '.')])
			}
		}
		a.syncMenu(remote, revisionAction{"Edit URL", func() { a.syncInput("New URL for "+remote, "", func(addr string) { change("set-url", remote, addr) }) }},
			revisionAction{"Rename Remote", func() { a.syncInput("Rename "+remote, remote, func(name string) { change("rename", remote, name) }) }},
			revisionAction{"Remove Remote", func() {
				a.syncConfirm("Remove "+remote+" locally · "+strings.Join(deps, ", "), func() { change("remove", remote) })
			}})
	})
}
func (a *app) branchMenu(s syncSnapshot) []revisionAction {
	items := []revisionAction{{"Merge Branch", func() { a.pickMerge(s) }}, {"Rebase onto Branch", func() { a.pickRebase(s) }}, {"Interactive Rebase", func() { a.rebaseRecent(s) }}, {"Amend Last Commit", a.startAmend}, {"Undo Last Commit", func() { a.undoCommit(s) }}, {"Stash Changes", func() { a.stashChanges(s) }}, {"Stashes", func() { a.pickStash(s) }}, {"Manage Remotes", func() { a.manageRemotes(s) }}, {"Set Pull Upstream", func() { a.setSyncTarget(s, false) }}, {"Set Push Destination", func() { a.setSyncTarget(s, true) }}}
	return append(items, withoutIcons(a.localActions(s, s.Head, s.Branch))...)
}
