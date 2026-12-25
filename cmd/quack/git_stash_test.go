package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	run("config", "filter.broken.smudge", "false")
	run("config", "filter.broken.required", "true")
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
func TestSyncStashDeletion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("rm", "a")
	for _, name := range []string{"new", "notes"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("mine"), 0644))
	}
	p := pullPlan{s: s, tracked: []string{"a"}, untracked: []string{"new", "notes"}, selected: map[string]bool{"new": true}}
	id, e := gitRun(ctx, root, "", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "incoming")
	must(t, e)
	s.Pull.ID = id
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
