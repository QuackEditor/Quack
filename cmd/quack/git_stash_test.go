package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSyncRestoreThreeVersions(t *testing.T) {
	for _, save := range []bool{false, true} {
		t.Run(map[bool]string{true: "save", false: "draft"}[save], func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			ctx := context.Background()
			root, run := syncFixture(t)
			put := func(path, val string) { must(t, os.WriteFile(filepath.Join(root, path), []byte(val+"\n"), 0644)) }
			put("a", "100")
			run("commit", "-am", "base")
			s := snapshotFor(t, root)
			run("switch", "-c", "incoming")
			put("a", "110")
			put("new", "server")
			run("add", ".")
			run("commit", "-m", "remote")
			run("update-ref", s.Pull.ref(), "HEAD")
			run("switch", s.Branch)
			put("a", "120")
			run("add", "a")
			put("a", "130")
			if save {
				put("a", "140")
			}
			put("new", "mine")
			put("notes", "ignore")
			s = snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			if !p.selected["new"] || p.selected["notes"] {
				t.Fatal(p.selected)
			}
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Target: s.Pull.ID, Strategy: "ff", Selected: p.selected}
			if !save {
				r.Items = []restoreItem{{Path: "a", HasDraft: true, Disk: syncFile{Data: []byte("130\n")}, Draft: syncFile{Data: []byte("140\n")}}}
			}
			must(t, stashBeforePull(ctx, s, r, p))
			if r.Stash == "" {
				t.Fatal("missing recovery stash")
			}
			must(t, integrate(ctx, s, r))
			for i := 0; i < 10; i++ {
				r, e = loadSyncRecord(root)
				must(t, e)
				if r.Conflict != nil {
					d := r.Conflict
					d.Result = d.Right
					if d.Stage == "untracked" {
						r.nextItem().Destination = "new.local"
						d.Name = "new.local"
						d.Before = syncFile{}
					}
					must(t, r.restoreFiles(ctx, true))
				} else {
					must(t, r.restoreFiles(ctx, false))
				}
				if r.Conflict == nil && (r.nextItem() == nil || r.nextItem().Step == 3) {
					break
				}
			}
			verify := func(path, want string) {
				v, e := os.ReadFile(filepath.Join(root, path))
				must(t, e)
				if strings.TrimSpace(string(v)) != want {
					t.Fatalf("%s got %q want %q", path, v, want)
				}
			}
			verify("a", map[bool]string{false: "130", true: "140"}[save])
			verify("new", "server")
			verify("new.local", "mine")
			verify("notes", "ignore")
			out, e := gitRun(ctx, root, "", "show", ":a")
			must(t, e)
			if out != "120" {
				t.Fatal("wrong staged version", out)
			}
			if !save {
				a := &app{session: &session{root: root, state: filepath.Join(t.TempDir(), "session.json")}}
				must(t, a.restoreDraft(r, r.nextItem()))
				if d := a.Tabs[0].doc; !d.dirty() || string(d.root.read(0, d.root.len())) != "140\n" {
					t.Fatal("draft lost")
				}
				a.Tabs[0].doc.close()
			}
			put("other", "unrelated")
			run("stash", "push", "-u", "-m", "newer")
			must(t, dropOwnStash(ctx, r))
			log, e := gitRun(ctx, root, "", "stash", "list")
			must(t, e)
			if !strings.Contains(log, "newer") {
				t.Fatal("removed unrelated stash")
			}
		})
	}
}
func TestSyncRestoreLineEndings(t *testing.T) {
	const base = "1\n2\n3\n4\n5\n6\n7\n8\n9\n"
	edit := func(text string, pairs ...string) string { return strings.NewReplacer(pairs...).Replace(text) }
	crlf := func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }
	for _, tc := range []struct {
		name, config, attributes string
		staged, local, want      string
		conflict                 string
		lf                       bool   // the file has LF where a checkout writes CRLF
		draft                    string // without one, an LF file gets a new mode
	}{
		{"autocrlf", "true", "", base, edit(base, "1", "mine"), edit(base, "1", "mine", "9", "server"), "", false, ""},
		{"eol", "false", "a text eol=crlf\n", base, edit(base, "1", "mine"), edit(base, "1", "mine", "9", "server"), "", false, ""},
		{"staged", "true", "", edit(base, "5", "staged"), edit(base, "1", "mine", "5", "staged"), edit(base, "1", "mine", "5", "staged", "9", "server"), "", false, ""},
		{"conflict", "true", "", base, edit(base, "1", "mine", "9", "local"), edit(base, "1", "mine", "9", "local"), "saved", false, ""},
		{"LF mode", "true", "", base, base, edit(base, "9", "server"), "", true, ""},
		{"LF staged", "true", "", edit(base, "5", "staged"), edit(base, "5", "staged"), edit(base, "5", "staged", "9", "server"), "", true, ""},
		{"LF draft", "true", "", base, base, edit(base, "9", "server"), "draft", true, edit(base, "1", "mine")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			root, run := syncFixture(t)
			path := filepath.Join(root, "a")
			put := func(text string) { must(t, os.WriteFile(path, []byte(crlf(text)), 0644)) }
			run("config", "core.autocrlf", tc.config)
			if tc.attributes != "" {
				must(t, os.WriteFile(filepath.Join(root, ".gitattributes"), []byte(tc.attributes), 0644))
			}
			put(base)
			run("add", ".")
			run("commit", "-qm", "base")
			s := snapshotFor(t, root)
			run("switch", "-c", "incoming")
			put(edit(base, "9", "server"))
			run("commit", "-qam", "remote")
			run("update-ref", s.Pull.ref(), "HEAD")
			run("switch", s.Branch)
			if tc.staged != base {
				put(tc.staged)
				run("add", "a")
			}
			put(tc.local)
			mode := "100644"
			if tc.lf {
				must(t, os.WriteFile(path, []byte(tc.local), 0644))
				run("add", "a")
				if tc.draft == "" {
					must(t, os.Chmod(path, 0755))
					mode = "100755"
				}
			}
			s = snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Target: s.Pull.ID, Strategy: "ff", Selected: p.selected}
			if tc.draft != "" {
				r.Items = []restoreItem{{Path: "a", HasDraft: true, Disk: syncFile{Data: []byte(tc.local)}, Draft: syncFile{Data: []byte(tc.draft)}}}
			}
			must(t, stashBeforePull(ctx, s, r, p))
			must(t, integrate(ctx, s, r))
			r, e = loadSyncRecord(root)
			must(t, e)
			must(t, r.restoreFiles(ctx, false))
			if d := r.Conflict; (d != nil) != (tc.conflict != "") || d != nil && d.Stage != tc.conflict {
				t.Fatalf("conflict %+v", d)
			} else if d != nil {
				// Only the line both sides changed is left to resolve.
				if got := string(d.Result.Data); d.Stage == "saved" && !strings.HasPrefix(got, crlf(edit(base[:16], "1", "mine"))+"<<<<<<<") {
					t.Fatalf("draft %q", got)
				}
				d.Result = d.Right
				must(t, r.restoreFiles(ctx, true))
			}
			if item := r.nextItem(); (item != nil) != (tc.draft != "") || item != nil && (item.Step != 3 || string(item.NewDraft.Data) != tc.draft) {
				t.Fatalf("not restored %+v", item)
			}
			got, e := diskVersion(root, "a")
			must(t, e)
			if string(got.Data) != crlf(tc.want) || got.Mode != mode {
				t.Fatalf("got %s %q, want %s %q", got.Mode, got.Data, mode, crlf(tc.want))
			}
			gitText(t, root, ":a", edit(tc.staged, "9", "server"))
		})
	}
}

func TestCheckedOutFilterError(t *testing.T) {
	root, run := syncFixture(t)
	fixtureHooks(t, run)
	run("config", "--global", "filter.broken.smudge", "false")
	run("config", "--global", "filter.broken.required", "true")
	must(t, os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("a filter=broken\n"), 0644))
	_, e := syncFile{"100644", []byte("base\n")}.checkedOut(context.Background(), root, "a")
	if e == nil || !strings.Contains(e.Error(), "smudge filter broken failed") {
		t.Fatal(e)
	}
}

func TestSyncResumeWrite(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, run := syncFixture(t)
	before, e := diskVersion(root, "a")
	must(t, e)
	after := syncFile{"100644", []byte("resumed\n")}
	r := &syncRecord{Root: root, Items: []restoreItem{{Path: "a", Step: 1}}, Pending: &syncIntent{"saved", "a", before, after}}
	must(t, r.save())
	must(t, putVersion(root, "a", before, after))
	r, e = loadSyncRecord(root)
	must(t, e)
	must(t, r.pendingWrite(context.Background(), r.nextItem()))
	if r.Pending != nil || r.Items[0].Step != 2 {
		t.Fatal("pending write replayed")
	}
	run("status", "--short")
}

func TestSyncResumeChecksCompletedLayers(t *testing.T) {
	root, run := syncFixture(t)
	ctx := context.Background()
	base, e := indexVersion(ctx, root, "a")
	must(t, e)
	r := &syncRecord{Root: root, Items: []restoreItem{{Path: "a", Step: 2, Staged: base, Saved: base}}}
	must(t, r.save())
	must(t, r.checkLayers(ctx))
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("external\n"), 0644))
	if err := r.restoreFiles(ctx, false); err == nil || !strings.Contains(err.Error(), "Saved") {
		t.Fatal(err)
	}
	run("add", "a")
	if err := r.restoreFiles(ctx, false); err == nil || !strings.Contains(err.Error(), "Staged") {
		t.Fatal(err)
	}
	rec, e := loadSyncRecord(root)
	must(t, e)
	if rec == nil || rec.Items[0].Step != 2 {
		t.Fatal("lost backup")
	}
}
func waitSync(t *testing.T, a *app) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); a.syncUI.busy != nil; time.Sleep(time.Millisecond) {
		if a.pollSync(time.Now()); time.Now().After(deadline) {
			t.Fatal("Git sync timed out")
		}
	}
}

func menuNames(a *app) (names []string) {
	if a.picker != nil {
		for _, c := range a.picker.matches {
			name := c.name
			if v := a.picker.action(c); v != nil && c.id == pickerChoice {
				switch v.icon {
				case iconChecked:
					name = "[x] " + name
				case iconUnchecked:
					name = "[ ] " + name
				}
			}
			names = append(names, name) // empty for a heading
		}
	}
	return names
}

func pickMenu(t *testing.T, a *app, label string) {
	t.Helper()
	i := slices.IndexFunc(menuNames(a), func(name string) bool { return strings.HasPrefix(name, label) })
	if i < 0 {
		t.Fatalf("no %q in %q", label, menuNames(a))
	}
	a.picker.selected = i
	press(a, "Return", 0)
	waitSync(t, a)
}

// A commit or a save while a restore is paused makes it refuse. The menu
// must still give back the remaining versions and let the user move on.
func TestSyncPausedRestoreWayOut(t *testing.T) {
	for _, later := range []string{"commit", "save"} {
		t.Run(later, func(t *testing.T) {
			ctx := context.Background()
			root, run := syncFixture(t)
			put := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
			check := func(name, want string) {
				t.Helper()
				if v, e := diskVersion(root, name); e != nil || string(v.Data) != want {
					t.Fatalf("%s: got %q want %q (%v)", name, v.Data, want, e)
				}
			}
			put("b", "base\n")
			run("add", "b")
			run("commit", "-qm", "b")
			branch := snapshotFor(t, root).Branch
			run("switch", "-qc", "incoming")
			put("b", "incoming\n")
			run("commit", "-qam", "incoming")
			run("push", "-q", "origin", "HEAD:"+branch)
			run("switch", "-q", branch)
			put("a", "staged\n")
			run("add", "a")
			put("b", "local\n")

			s := snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Target: s.Pull.ID, Strategy: "ff", Selected: p.selected,
				Items: []restoreItem{{Path: "a", HasDraft: true, Disk: syncFile{Data: []byte("staged\n")}, Draft: syncFile{Data: []byte("draft\n")}}}}
			must(t, stashBeforePull(ctx, s, r, p))
			must(t, integrate(ctx, s, r))
			must(t, r.restoreFiles(ctx, false))
			if r.Conflict == nil || r.Conflict.Name != "b" || r.Stash == "" {
				t.Fatal("restore did not pause at b")
			}
			if later == "commit" {
				run("commit", "-qm", "staged work")
			} else {
				put("a", "later\n")
			}

			a := historyApp(t, root)
			a.syncUI.snap, a.syncUI.recovery = snapshotFor(t, root), true
			menu := func(label string) {
				t.Helper()
				a.recoverMenu(a.syncUI.snap)
				pickMenu(t, a, label)
			}
			menu("Restore preserved work")
			if !strings.Contains(a.notice, "changed") {
				t.Fatal("restore continued over later work", a.notice)
			}
			for name, want := range map[string]string{"a · draft": "draft\n", "b · saved": "local\n"} {
				menu("Save a copy of " + name)
				press(a, "Return", 0)
				waitSync(t, a)
				check(strings.ReplaceAll(name, " · ", "."), want)
			}

			menu("Discard preserved work")
			if names := menuNames(a); len(names) != 2 || !strings.Contains(names[1], "unsaved drafts · stash "+r.Stash[:7]+" is kept") {
				t.Fatal("unclear confirmation", names)
			}
			pickMenu(t, a, "Cancel")
			if rec, e := loadSyncRecord(root); e != nil || rec == nil {
				t.Fatal("cancel lost the record", e)
			}
			menu("Discard preserved work")
			pickMenu(t, a, "Discard preserved work")
			if rec, e := loadSyncRecord(root); e != nil || rec != nil || a.syncUI.recovery {
				t.Fatal("record still pending", e)
			}
			if id, e := stashTip(ctx, root); e != nil || id != r.Stash {
				t.Fatal("stash not kept", id, e)
			}
			check("a", map[string]string{"commit": "staged\n", "save": "later\n"}[later])

			a.pullCurrent(a.syncUI.snap)
			waitSync(t, a)
			if a.picker != nil || a.notice != "Already up to date" {
				t.Fatal("Pull still blocked", menuNames(a), a.notice)
			}
			run("branch", "other")
			a.requestCheckout(checkoutRequest{head: a.git.head, branch: a.git.branch, id: a.git.head, ref: historyRef{name: "other"}})
			waitGitAction(t, a)
			if now := snapshotFor(t, root).Branch; now != "other" {
				t.Fatal("Checkout still blocked", now, a.notice)
			}
		})
	}
}

func TestSyncPreservedCopies(t *testing.T) {
	root, _ := syncFixture(t)
	a := historyApp(t, root)
	s := snapshotFor(t, root)
	file := func(text string) syncFile { return syncFile{"100644", []byte(text)} }
	full := restoreItem{Path: "f", Base: file("base"), Index: file("index"), Disk: file("disk"), HasDraft: true, Draft: file("draft"), NewDraft: file("merged")}
	untracked := restoreItem{Path: "f", Untracked: true, Disk: file("disk")}
	unstaged := restoreItem{Path: "f", Base: file("base"), Index: file("base"), Disk: file("disk")}
	deleted := restoreItem{Path: "f", Base: file("base")}
	for _, tc := range []struct {
		item  restoreItem
		step  int
		kinds []string
	}{
		{full, 0, []string{"staged", "saved", "draft"}},
		{full, 1, []string{"saved", "draft"}},
		{full, 2, []string{"draft"}},
		{full, 3, []string{"draft"}},
		{full, 4, nil},
		{untracked, 1, []string{"saved"}},
		{unstaged, 0, []string{"saved"}},
		{deleted, 0, nil},
	} {
		tc.item.Step = tc.step
		r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Updated: s.Head, Items: []restoreItem{tc.item}}
		must(t, r.save())
		a.recoverMenu(s)
		var kinds []string
		for _, name := range menuNames(a) {
			if kind, ok := strings.CutPrefix(name, "Save a copy of f · "); ok {
				kinds = append(kinds, strings.TrimSuffix(kind, "…"))
			}
		}
		if !slices.Equal(kinds, tc.kinds) {
			t.Fatalf("step %d offers %q, want %q", tc.step, kinds, tc.kinds)
		}
		if slices.Contains(kinds, "draft") {
			pickMenu(t, a, "Save a copy of f · draft")
			press(a, "Return", 0)
			waitSync(t, a)
			want := "draft"
			if tc.step == 3 {
				want = "merged"
			}
			v, e := diskVersion(root, "f.draft")
			must(t, e)
			if string(v.Data) != want {
				t.Fatalf("step %d copied %q, want %q", tc.step, v.Data, want)
			}
			must(t, os.Remove(filepath.Join(root, "f.draft")))
		}
	}
}

func TestSyncStashDeletion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("rm", "a")
	for _, name := range []string{"new", "notes"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("mine"), 0644))
	}
	id, e := gitRun(ctx, root, "", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "incoming")
	must(t, e)
	s.Pull.ID = id
	p := pullPlan{s: s, goal: pullGoal(s), tracked: []string{"a"}, untracked: []string{"new", "notes"}, selected: map[string]bool{"new": true}}
	r := &syncRecord{Root: root, Project: root, Selected: p.selected}
	must(t, stashBeforePull(ctx, s, r, p))
	v, e := diskVersion(root, "a")
	must(t, e)
	if v.Mode == "" {
		t.Fatal("deleted path still missing")
	}
	v, e = diskVersion(root, "notes")
	must(t, e)
	if string(v.Data) != "mine" {
		t.Fatal("moved unselected file")
	}
}

// "git rm --cached" leaves a file that Git also lists as untracked.
func TestSyncStashRemovalKeepingFile(t *testing.T) {
	for _, stashNew := range []bool{false, true} {
		t.Run(map[bool]string{false: "alone", true: "with untracked file"}[stashNew], func(t *testing.T) {
			ctx := context.Background()
			root, run := syncFixture(t)
			put := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
			branch := snapshotFor(t, root).Branch
			run("switch", "-qc", "incoming")
			put("server", "incoming\n")
			run("add", "server")
			run("commit", "-qm", "incoming")
			run("push", "-q", "origin", "HEAD:"+branch)
			run("switch", "-q", branch)
			put("b", "local\n")
			run("add", "b")
			run("commit", "-qm", "local")
			run("rm", "-q", "--cached", "a")
			put("a", "mine\n")
			put("notes", "new\n")

			s := snapshotFor(t, root)
			p, e := planPull(ctx, s, nil)
			must(t, e)
			p.selected["notes"] = stashNew
			r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Head: s.Head, Target: s.Pull.ID, Strategy: "rebase", Selected: p.selected}
			must(t, stashBeforePull(ctx, s, r, p))
			must(t, integrate(ctx, s, r))
			must(t, r.restoreFiles(ctx, false))
			if r.Conflict != nil || r.nextItem() != nil {
				t.Fatal("restore did not finish", r.Conflict)
			}
			must(t, dropOwnStash(ctx, r))
			if out, e := gitRun(ctx, root, "", "diff", "--cached", "--name-status"); e != nil || out != "D\ta" {
				t.Fatalf("staged removal lost: %q %v", out, e)
			}
			for name, want := range map[string]string{"a": "mine\n", "notes": "new\n", "server": "incoming\n"} {
				if v, e := diskVersion(root, name); e != nil || string(v.Data) != want {
					t.Fatalf("%s: got %q want %q (%v)", name, v.Data, want, e)
				}
			}
		})
	}
}

func TestSyncRestoreDraftWithoutMatchingFile(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ name, incoming, draft string }{
		{"deleted", "", "edited"},
		{"binary length", "\x00BC", "\x00D"},
	} {
		for _, keep := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				a := previewApp(t)
				path := filepath.Join(a.root, "file.bin")
				var saved syncFile
				if tc.incoming != "" {
					must(t, os.WriteFile(path, []byte(tc.incoming), 0644))
					saved = syncFile{"100644", []byte(tc.incoming)}
				}
				old, draft := syncFile{"100644", []byte("\x00A")}, syncFile{"100644", []byte(tc.draft)}
				r := &syncRecord{Root: a.root, Project: a.root, Items: []restoreItem{{Path: "file.bin", HasDraft: true, Disk: old, Draft: draft, Saved: saved, Step: 2}}}
				item := &r.Items[0]
				must(t, r.restoreLayer(ctx, item, nil))
				if r.Conflict == nil {
					t.Fatal("no conflict")
				}
				want := r.Conflict.Left
				if keep {
					want = r.Conflict.Right
				}
				r.Conflict.Result = want
				for item.Step < 3 {
					must(t, r.restoreLayer(ctx, item, r.Conflict))
				}
				if item.Step == 3 {
					must(t, a.restoreDraft(r, item))
				}
				got, err := diskVersion(a.root, "file.bin")
				must(t, err)
				if item.Step != 4 || !got.same(want) || !got.same(item.Saved) {
					t.Fatalf("keep=%v step=%d disk=%q want=%q", keep, item.Step, got.Data, want.Data)
				}
			})
		}
	}
}

func TestSyncResumeDraftWrite(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, written := range []bool{false, true} {
		root, _ := syncFixture(t)
		ctx := context.Background()
		index, e := indexVersion(ctx, root, "a")
		must(t, e)
		before, e := diskVersion(root, "a")
		must(t, e)
		after := syncFile{"100644", []byte("\x00draft")}
		r := &syncRecord{Root: root, Items: []restoreItem{{Path: "a", Step: 2, Staged: index, Saved: before, HasDraft: true, Draft: after}}, Pending: &syncIntent{"draft", "a", before, after}}
		if written {
			must(t, putVersion(root, "a", before, after))
		}
		must(t, r.restoreFiles(ctx, false))
		must(t, r.checkLayers(ctx))
		if r.Pending != nil || r.Items[0].Step != 4 {
			t.Fatal("interrupted draft write did not finish", r.Items[0].Step)
		}
	}
}

func TestSyncRestoreDraftKeepsText(t *testing.T) {
	for _, tc := range []struct {
		saved, draft, want string
		binary             bool
	}{
		{utf8BOM + "incoming", "my draft", "my draft", false},
		{"ab", "abc", "abc", true},
	} {
		a := previewApp(t)
		must(t, os.WriteFile(filepath.Join(a.root, "f"), []byte(tc.saved), 0644))
		a.Tabs = []*tab{{Name: "f", Binary: tc.binary}}
		r := &syncRecord{Root: a.root, Items: []restoreItem{{Path: "f", Step: 3, Saved: syncFile{"100644", []byte(tc.saved)}, NewDraft: syncFile{"100644", []byte(tc.draft)}}}}
		must(t, a.restoreDraft(r, &r.Items[0]))
		if d := a.Tabs[0].doc; r.Items[0].Step != 4 || !d.dirty() || contents(d.root) != tc.want {
			t.Fatalf("step=%d text=%q", r.Items[0].Step, contents(d.root))
		}
	}
}

func TestSyncFailedStashAllowsRetry(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	id, err := gitRun(ctx, root, "", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "incoming")
	must(t, err)
	s.Pull.ID = id
	path := filepath.Join(root, "a")
	must(t, os.WriteFile(path, []byte("staged\n"), 0644))
	run("add", "a")
	must(t, os.WriteFile(path, []byte("working\n"), 0644))
	p, err := planPull(ctx, s, nil)
	must(t, err)
	lock := filepath.Join(s.Dir, "index.lock")
	must(t, os.WriteFile(lock, nil, 0600))
	r := &syncRecord{Root: root, Project: root}
	if err := stashBeforePull(ctx, s, r, p); err == nil || r.Note == "" {
		t.Fatal("expected Git to fail while writing the stash", err)
	}
	saved, err := loadSyncRecord(root)
	must(t, err)
	if saved != nil {
		t.Fatal("failed stash left a recovery record despite unchanged files")
	}
	must(t, os.Remove(lock))
	r = &syncRecord{Root: root, Project: root}
	must(t, stashBeforePull(ctx, s, r, p))
	saved, err = loadSyncRecord(root)
	must(t, err)
	if saved == nil || saved.Stash == "" || len(saved.Items) != 1 || string(saved.Items[0].Index.Data) != "staged\n" || string(saved.Items[0].Disk.Data) != "working\n" {
		t.Fatal("retry lost the staged or working version")
	}
}
