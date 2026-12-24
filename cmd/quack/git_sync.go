package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Resolve full refs independently of the graph, which folds matching labels.
type syncTarget struct {
	Remote, Branch, ID string
	Count              int
}

func (t syncTarget) name() string {
	if t.Remote == "" {
		return "Unset"
	}
	return t.Remote + "/" + t.Branch
}
func (t syncTarget) ref() string { return "refs/remotes/" + t.name() }

type syncSnapshot struct {
	Root, Common, Dir, Branch, Head, Operation string
	RebaseStep                                 string
	Pull, Push                                 syncTarget
	Remotes                                    []string
	Refs                                       map[string]string
	Config                                     map[string]string
	URLs                                       string
}

func (s syncSnapshot) target(remote, name string) syncTarget {
	t := syncTarget{Remote: remote, Branch: name, Count: -1}
	t.ID = s.Refs[t.ref()]
	return t
}
func syncRead(ctx context.Context, root string, prev syncSnapshot) (syncSnapshot, error) {
	var s syncSnapshot
	out, err := gitRun(ctx, root, "", "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--git-dir")
	paths := strings.Split(out, "\n")
	if err != nil || len(paths) != 3 {
		return s, errors.New("Cannot locate Git working tree")
	}
	s.Root, s.Common, s.Dir = filepath.Clean(paths[0]), filepath.Clean(paths[1]), filepath.Clean(paths[2])
	for _, op := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if _, err := os.Stat(filepath.Join(s.Dir, op)); err == nil {
			s.Operation = "Rebase"
			if op == "MERGE_HEAD" {
				s.Operation = "Merge"
			} else {
				current, total := "msgnum", "end"
				if op == "rebase-apply" {
					current, total = "next", "last"
				}
				step := func(name string) int {
					b, _ := os.ReadFile(filepath.Join(s.Dir, op, name))
					n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
					return n
				}
				if i, n := step(current), step(total); i > 0 && i <= n {
					s.RebaseStep = strconv.Itoa(i) + " of " + strconv.Itoa(n)
				}
			}
			break
		}
	}
	s.Branch, _ = gitRun(ctx, root, "", "symbolic-ref", "-q", "HEAD")
	s.Branch = strings.TrimPrefix(s.Branch, "refs/heads/")
	out, err = gitRun(ctx, root, "", "for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/heads", "refs/remotes")
	if err != nil {
		return s, err
	}
	s.Refs = map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 {
			s.Refs[f[1]] = f[0]
		}
	}
	s.Head = s.Refs["refs/heads/"+s.Branch]
	if s.Branch == "" {
		s.Head, _ = gitRun(ctx, root, "", "rev-parse", "--verify", "HEAD")
	}
	out, err = gitRun(ctx, root, "", "remote")
	if err != nil {
		return s, err
	}
	s.Remotes = strings.Fields(out)
	s.Config = map[string]string{}
	cfg, _ := gitRun(ctx, root, "", "config", "-z", "--get-regexp", `^(branch\..*\.(merge|remote|pushremote|quackpushbranch)|remote\.pushdefault|push\.default|remote\..*\.url)$`)
	for _, rec := range strings.Split(cfg, "\x00") {
		k, v, ok := strings.Cut(rec, "\n")
		if strings.HasSuffix(k, ".url") {
			s.URLs += rec + "\x00"
		} else if ok {
			s.Config[k] = v
		}
	}
	prefix := "branch." + s.Branch + "."
	r := s.Config[prefix+"remote"]
	b := strings.TrimPrefix(s.Config[prefix+"merge"], "refs/heads/")
	s.Pull = s.target(r, b)
	pr := s.Config[prefix+"pushremote"]
	if pr == "" {
		pr = s.Config["remote.pushdefault"]
	}
	if pr == "" {
		pr = r
	}
	pb := s.Config[prefix+"quackpushbranch"]
	if pb == "" {
		pb = s.Branch
		if pr == r && b != "" && s.Config["push.default"] == "upstream" {
			pb = b
		}
	}
	s.Push = s.target(pr, pb)
	for i, t := range []*syncTarget{&s.Pull, &s.Push} {
		if t.ID == "" || s.Head == "" || s.Branch == "" {
			continue
		}
		old := []syncTarget{prev.Pull, prev.Push}[i]
		if s.Head == prev.Head && old.ID == t.ID && old.Count >= 0 {
			t.Count = old.Count
			continue
		}
		left, right := s.Head, t.ID
		if i == 1 {
			left, right = right, left
		}
		n, e := gitRun(ctx, root, "", "rev-list", "--count", left+".."+right, "--")
		if e == nil {
			t.Count, _ = strconv.Atoi(n)
		}
	}
	return s, ctx.Err()
}

type syncState struct {
	editor   *mergeEditor
	recovery bool
	prompts  chan authPrompt
	progress chan string
	auto     time.Time
	paused   bool
	fetched  map[string]time.Time
	urls     string // remotes at the last refresh
	peer     <-chan struct{}
	writing  bool
	snap     syncSnapshot
	next     time.Time
	busy     chan func()
	cancel   context.CancelFunc
	label    string
	labelAt  time.Time
}

func (u *syncState) visibleLabel() string {
	if !u.labelAt.IsZero() {
		return ""
	}
	return u.label
}

func (a *app) syncVisible() bool {
	return a.remote == nil && a.git.branch != "" && (a.gitView != nil || a.history != nil && a.history.file == "") && a.sidebarResults() == nil
}

// Group remote actions when neither direction has a
// configured target. Keep sync progress and recovery controls visible.
func (a *app) compactGitActions() bool {
	s := a.syncUI.snap
	return s.Push.Remote == "" && s.Pull.Remote == "" &&
		!a.syncUI.recovery && !a.git.conflicts && s.Operation == ""
}

func (a *app) syncHeight() int {
	if a.syncVisible() && a.syncUI.snap.Root != "" && a.inspection() == nil {
		if a.compactGitActions() {
			return 30
		}
		height := 52
		if a.syncUI.snap.Push.Remote != "" || a.syncUI.snap.Pull.Remote != "" {
			height += 23
		}
		if a.syncUI.recovery || a.git.conflicts || a.syncUI.snap.Operation != "" {
			height += 23
		}
		return height
	}
	return 0
}
func (a *app) syncTask(label string, work func(context.Context) (func(), error)) bool {
	u := &a.syncUI
	if u.busy != nil || a.gitJob != nil || a.saving != nil {
		a.message("Wait for the current operation to finish")
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan func(), 1)
	// A silent refresh only affects the display if it disables Commit.
	a.paint = a.paint || label != "" || a.canCommit()
	u.busy, u.cancel, u.label = ch, cancel, label
	if label != "" {
		u.labelAt = gitProgressDeadline()
	}
	go func() {
		defer cancel()
		done, err := work(ctx)
		ch <- func() {
			if err != nil {
				a.notify(iconWarning, err.Error())
			} else if done != nil {
				done()
			}
		}
	}()
	return true
}
func (a *app) pollSync(now time.Time) {
	a.pollPeer()
	a.pollCredentials()
	if a.syncUI.peer != nil {
		return
	}
	u := &a.syncUI
	if u.busy != nil {
		select {
		case progress := <-u.progress:
			u.label = progress
			a.paint = a.paint || u.labelAt.IsZero()
		default:
		}
		select {
		case done := <-u.busy:
			u.progress = nil
			u.prompts = nil
			u.busy = nil
			u.cancel = nil
			a.paint = a.paint || u.label != "" || a.canCommit()
			u.label = ""
			u.labelAt = time.Time{}
			done()
		default:
		}
		return
	}
	if u.editor != nil {
		return
	}
	due := a.autoFetch(now)

	// A refresh would make requestCheckout refuse a branch picked meanwhile.
	confirming := a.dialog == "switch" || a.dialog == "keepBranch"
	if !due && (!a.syncVisible() && !a.graphPanelOpen() || a.picker != nil || !u.next.IsZero() && (!a.focused || now.Before(u.next))) || confirming || a.gitJob != nil || a.saving != nil {
		return
	}
	root, old := a.root, u.snap
	u.next = now.Add(10 * time.Second)
	a.syncTask("", func(ctx context.Context) (func(), error) {
		next, err := syncRead(ctx, root, old)
		hasRecovery := false
		fetched := map[string]time.Time{}
		if home, e := stateHome(); e == nil {
			base := syncDir(home)
			_, e = os.Stat(filepath.Join(base, sessionID(next.Root), "recovery.json"))
			hasRecovery = e == nil
			for _, remote := range next.Remotes {
				if st, e := os.Stat(filepath.Join(base, sessionID(next.Common), "fetch-"+sessionID(remote))); e == nil {
					fetched[remote] = st.ModTime()
				}
			}
		}
		return func() {
			// Check the values shown in the sync bar before replacing them.
			if old.Root != next.Root || old.Branch != next.Branch || old.Head != next.Head ||
				old.Operation != next.Operation || old.RebaseStep != next.RebaseStep ||
				old.Pull != next.Pull || old.Push != next.Push || u.recovery != hasRecovery ||
				!maps.Equal(u.fetched, fetched) || !maps.Equal(old.Refs, next.Refs) {
				a.paint = true
			}
			// Avatar lookups remember the GitHub repository they started with.
			if err == nil && u.urls != next.URLs {
				u.urls = next.URLs
				if a.avatars.ctx != nil {
					a.avatars.stop()
					clear(a.avatarTiles)
					a.paint = true
				}
			}
			u.snap = next
			u.recovery = hasRecovery
			u.fetched = fetched
			if due {
				u.auto = now.Add(time.Duration(clamp(a.prefs.FetchMinutes, 1, 120)) * time.Minute)
				if len(next.Remotes) > 0 {
					a.fetchSync(next, next.Remotes, true, nil)
				}
			}
			if old.Root != "" && !maps.Equal(old.Refs, next.Refs) {
				if h := a.history; h != nil && a.commits() == h && h.graph == nil && h.file == "" {
					a.refreshHistory(h)
				}
				if a.graph != nil {
					a.graph.refresh = true
				}
			}
		}, err
	})
}
func (a *app) syncBar(x, y int, click bool) bool {
	h := a.syncHeight()
	if h == 0 {
		return false
	}
	row := a.searchRow()
	top := row.y + row.h
	if click && (y < top || y >= top+h) {
		return false
	}
	u := &a.syncUI
	s := u.snap
	button := func(b box, label string, menu bool, fn func()) {
		if click {
			if b.has(x, y) && u.busy == nil {
				fn()
			}
			return
		}
		// Clicks reach the gaps between buttons.
		face := box{b.x + 2, b.y + 1, b.w - 4, b.h - 2}
		a.toolButton(face, label, menu, a.sidebarHover() && b.has(a.mx, a.my))
	}
	if !click {
		a.fill(0, top, a.Width-1, h, a.top)
		a.fill(0, top+h-1, a.Width-1, 1, a.border)
	}
	if label := u.visibleLabel(); u.busy != nil && label != "" {
		cancel := box{a.Width - 66, top + 1, 62, 26}
		if click {
			if !u.writing && cancel.has(x, y) && u.cancel != nil {
				u.cancel()
			}
		} else {
			a.note(8, top+17, a.fitName(&a.small, label, a.Width-78), a.fg)
			if !u.writing {
				a.toolButton(cancel.inset(2), "Cancel", false, a.sidebarHover() && cancel.has(a.mx, a.my))
			}
		}
		return true
	}
	menu := a.compactGitActions()
	right := a.Width - 12
	if menu {
		right -= 84
	}
	branch := s.Branch
	if branch == "" {
		branch = "HEAD"
	}
	branchFont := &a.strong
	name := a.fitName(branchFont, branch, max(28, (right-45)/2))
	checkout := box{4, top + 1, 50 + a.width(branchFont, name), 26}
	if click {
		if checkout.has(x, y) && u.busy == nil {
			a.pickBranch()
		}
	} else {
		over := a.sidebarHover() && checkout.has(a.mx, a.my)
		a.toolFace(checkout.inset(1), over, false)
		glyph := a.toolInk(over, false)
		a.icon(iconBranch, 19, top+14, glyph)
		a.label(branchFont, 34, top+19, name, a.fg)
		a.icon(iconDown, checkout.x+checkout.w-10, top+14, glyph)
		space := right - checkout.x - checkout.w - 6
		if space > 24 {
			fit := func(labels ...string) string {
				for _, label := range labels {
					if a.width(&a.small, label) <= space {
						return label
					}
				}
				return a.fitName(&a.small, labels[len(labels)-1], space)
			}
			var label string
			switch stamp := u.fetched[s.Pull.Remote]; {
			case s.RebaseStep != "":
				label = fit("Rebase " + s.RebaseStep)
			case s.Branch == "":
				label = fit("Detached HEAD", "Detached")
			case s.Pull.Remote == "":
				label = "No upstream"
				if s.Push.Remote == "" {
					label = fit("Local only", "Local")
				}
			case u.paused:
				label = fit("Auto-fetch paused · Retry Fetch", "Auto-fetch paused", "Paused")
			case !stamp.IsZero():
				clock := stamp.Format("15:04")
				label = fit("Fetched "+stamp.Format("Jan 2 15:04"), "Fetched "+clock, clock)
			default:
				label = fit("Local refs · Fetch to refresh", "Local refs", "Local")
			}

			if a.width(&a.small, label) <= space {
				a.note(right-a.width(&a.small, label), top+18, label, a.dim)
			}
		}
	}
	if menu {
		button(box{a.Width - 80, top + 2, 76, 24}, "Actions", true, func() {
			actions := []revisionAction{{"Fetch…", func() { a.syncMenu("Fetch", a.fetchOptions(s)...) }}}
			a.moreGitActions(s, actions)
		})
		return true
	}
	if u.recovery || a.git.conflicts || s.Operation != "" {
		label := "Resume local work…"
		if a.git.conflicts {
			label = "Resolve conflicts…"
		}
		if s.Operation != "" {
			label = s.Operation + " · Resolve / Resume…"
		}
		button(box{3, top + h - 24, a.Width - 6, 23}, label, false, func() { a.recoverMenu(s) })
	}
	w := (a.Width - 4) / 2
	if s.Push.Remote != "" || s.Pull.Remote != "" {
		for i, t := range []syncTarget{s.Push, s.Pull} {
			i, t := i, t
			n := "–"
			if t.Count >= 0 {
				n = strconv.Itoa(t.Count)
			}
			target := t.name()
			if a.Width < 215 && t.Branch != "" && s.Pull.Remote == s.Push.Remote {
				target = t.Branch
			}
			label := n + "  " + target
			if t.Remote == "" {
				label = []string{"No push target", "No upstream"}[i]
			}
			b := box{2 + w*i, top + 51, w, 23}
			if click {
				button(b, label, false, func() { a.previewSync(s, t, i == 1) })
				continue
			}
			// These report how far the branches are apart, so stay flat.
			over := a.sidebarHover() && b.has(a.mx, a.my)
			a.toolFace(box{b.x + 2, b.y, b.w - 4, b.h - 2}, over, false)
			a.icon([]symbol{iconArrowUp, iconArrowDown}[i], b.x+13, b.y+11, a.toolInk(over, false))
			a.note(b.x+24, b.y+15, a.fitName(&a.small, label, b.w-29), a.toolInk(over || t.Count > 0, false))
		}
	}
	if a.Width < 215 {
		button(box{3, top + 28, w, 23}, "Fetch", true, func() { a.syncMenu("Fetch", a.fetchOptions(s)...) })
		button(box{3 + w, top + 28, w, 23}, "More", true, func() {
			a.moreGitActions(s, nil)
		})
		return true
	}
	w = (a.Width - 8) / 4
	button(box{3, top + 28, w, 23}, "Fetch", true, func() { a.syncMenu("Fetch", a.fetchOptions(s)...) })
	pull, push := "Pull", "Push"
	if s.Pull.Remote == "" {
		pull += "…"
	}
	if s.Push.Remote == "" {
		push += "…"
	}
	button(box{3 + w, top + 28, w, 23}, pull, false, func() { a.pullCurrent(s) })
	button(box{3 + 2*w, top + 28, w, 23}, push, false, func() { a.pushCurrent(s) })
	button(box{3 + 3*w, top + 28, w, 23}, "More", true, func() { a.syncMenu("Git · "+s.Branch, append(a.branchMenu(s), a.pushActions(s)...)...) })
	return true
}

func (a *app) moreGitActions(s syncSnapshot, actions []revisionAction) {
	pull := "Pull"
	if s.Pull.Remote == "" {
		pull += "…"
	}
	actions = append(actions, revisionAction{pull, func() { a.pullCurrent(s) }}, revisionAction{"Push…", func() { a.pushCurrent(s) }})
	actions = append(actions, a.branchMenu(s)...)
	a.syncMenu("Git · "+s.Branch, append(actions, a.pushActions(s)...)...)
}

func (a *app) syncHistory(s syncSnapshot) {
	if a.history == nil {
		changes := a.gitView != nil // otherwise from the graph panel's menu
		a.closeGitView()
		a.history = &gitHistory{head: s.Head, branch: s.Branch, fromBlame: true, fromPanel: !changes, returnChanges: changes}
	}
}

func (a *app) previewSync(s syncSnapshot, t syncTarget, incoming bool) {
	if t.ID == "" || s.Head == "" {
		a.message("Choose a branch and fetch the remote first")
		return
	}
	from, to := s.Head, t.ID
	left, right := s.Branch, t.name()
	if !incoming {
		from, to = to, from
		left, right = right, left
	}
	a.syncTask("Reading commits", func(ctx context.Context) (func(), error) {
		list, err := gitRun(ctx, s.Root, "", "log", "--no-show-signature", "--format=%H %s", from+".."+to, "--")
		return func() {
			names := []string{"All changed files · " + left + " → " + right}
			ids := []string{""}
			for _, line := range strings.Split(list, "\n") {
				id, msg, ok := strings.Cut(line, " ")
				if ok && len(id) >= 7 {
					names = append(names, id[:7]+"  "+msg)
					ids = append(ids, id)
				}
			}
			a.choices(left+" → "+right, names, func(i int) {
				a.syncHistory(s)
				if i == 0 {
					a.compareHistory(historyRange{base: historyTarget{id: from, branch: left}, target: historyTarget{id: to, branch: right}}, "")
				} else {
					a.inspectCommit(ids[i], 0, "", 0)
				}
			})
		}, err
	})
}
