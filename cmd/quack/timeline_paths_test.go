package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitTimelineWrite(t *testing.T, a *app) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for !a.timeline.changed.Swap(false) {
		if time.Now().After(until) {
			t.Fatal("Timeline write did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	if a.timeline.failed.Load() {
		t.Fatal("Timeline write failed")
	}
}

func TestTimelineAcrossProjects(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "pkg")
	sibling := filepath.Join(root, "pkg-other")
	const name = "file.txt"
	for _, dir := range []string{child, sibling} {
		must(t, os.Mkdir(dir, 0700))
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("original\n"), 0600))
	}
	state := t.TempDir()
	window := func(root string) *app {
		a := historyApp(t, root)
		a.state = filepath.Join(state, "quack", sessionID(root), "session.json")
		must(t, os.MkdirAll(filepath.Dir(a.state), 0700))
		a.Tabs = nil
		return a
	}
	project := window(root)
	nested := window(child)
	workspace := window(filepath.Join(root, "sample"+workspaceExt))
	must(t, workspace.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Name: "Library", Path: child}, {Path: sibling}}}))
	key := workspace.workspace.folders[0].key
	inWorkspace := filepath.Join(key, name)
	inProject := filepath.Join("pkg", name)
	save := func(a *app, name, edit string) {
		t.Helper()
		a.open(name)
		a.doc().set(point(0))
		a.typed(edit)
		if !a.saveFiles(false) || !a.finishSave(true) {
			t.Fatal(a.notice)
		}
		waitTimelineWrite(t, a)
	}
	check := func(a *app, name, want string) {
		t.Helper()
		a.loadHistory(name)
		waitHistory(t, a)
		h := a.history
		if len(h.rows) < 2 || h.rows[0].file.path != name || !h.rows[0].file.local {
			t.Fatalf("missing Timeline for %s: %+v", name, h.rows)
		}
		data, err := readSnapshot(h.rows[0].file.blob)
		must(t, err)
		if string(data) != want {
			t.Fatalf("%s: got %q, want %q", name, data, want)
		}
	}
	save(project, inProject, "project ")
	check(workspace, inWorkspace, "project original\n")
	check(nested, name, "project original\n")
	save(workspace, inWorkspace, "workspace ")
	nested.focused = false
	nested.gainFocus()
	nested.pollHistory()
	waitHistory(t, nested)
	if len(nested.history.rows) != 3 || !nested.history.rows[0].file.current {
		t.Fatal("an already open Timeline did not refresh on focus", nested.history.rows)
	}
	check(project, inProject, "workspace project original\n")
	if len(project.history.rows) != 3 {
		t.Fatal("split Timeline", project.history.rows)
	}
	workspace.closeHistory()
	must(t, workspace.session.rename(inWorkspace, "renamed.txt", workspace.prefs))
	waitTimelineWrite(t, workspace)
	check(nested, "renamed.txt", "workspace project original\n")
	if len(nested.history.rows) != 4 || !strings.Contains(nested.history.rows[1].subject, "file.txt → renamed.txt") {
		t.Fatal(nested.history.rows)
	}
	// The narrower project and the wider project see the same missing
	// file, relative to their own roots, without the former name.
	renamed := filepath.Join(child, "renamed.txt")
	must(t, os.Remove(renamed))
	for _, window := range []*app{nested, project} {
		missing, _, err := deletedFiles(t.Context(), window.root, window.timelineFiles(), "", window.prefs)
		must(t, err)
		if len(missing) != 1 || filepath.Join(window.root, missing[0].name) != renamed || len(missing[0].versions) != 3 {
			t.Fatal("incorrect deleted files", missing)
		}
	}
	must(t, restoreDeleted(child, "renamed.txt", nested.history.rows[0].file.blob))
	project.closeHistory()
	must(t, project.session.rename("pkg", "lib", project.prefs))
	waitTimelineWrite(t, project)
	moved := filepath.Join("lib", "renamed.txt")
	check(project, moved, "workspace project original\n")
	if len(project.history.rows) != 5 || !strings.Contains(project.history.rows[1].subject, "pkg → lib") {
		t.Fatal(project.history.rows)
	}
	project.closeHistory()
	captureDeleted(project.session, project.prefs, project.timelineWriter(), "pkg-other")
	must(t, os.RemoveAll(sibling))
	must(t, os.RemoveAll(filepath.Join(root, "lib")))
	files, _, err := deletedFiles(t.Context(), root, project.timelineFiles(), "lib", project.prefs)
	must(t, err)
	if len(files) != 1 || files[0].name != moved || len(files[0].versions) != 3 {
		t.Fatalf("folder recovery: %+v", files)
	}
	must(t, restoreDeleted(root, moved, files[0].versions[1].path))
	got, err := os.ReadFile(filepath.Join(root, moved))
	must(t, err)
	if string(got) != "project original\n" {
		t.Fatal(string(got))
	}
	files, _, err = deletedFiles(t.Context(), root, project.timelineFiles(), "", project.prefs)
	must(t, err)
	if len(files) != 1 || files[0].name != filepath.Join("pkg-other", name) {
		t.Fatalf("old names or restored files offered: %+v", files)
	}
}

func TestTimelineLegacyRoots(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	must(t, os.Mkdir(child, 0700))
	a := historyApp(t, child)
	a.state = filepath.Join(t.TempDir(), "quack", sessionID(child), "session.json")
	legacy := func(app, root, rel, content string, when int64) {
		t.Helper()
		dir := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(a.state))), app, "timeline", sessionID(root), sessionID(rel))
		must(t, (timelineWrite{dir: dir, versions: 100, after: []byte(content), when: when}).store())
		must(t, os.WriteFile(filepath.Join(dir, "path"), []byte(rel), 0600))
	}
	legacy("qe", root, filepath.Join("child", "note"), "one", 100)
	legacy("quack", child, "note", "two", 200)
	legacy("quack", child, "collision", "a", 500)
	legacy("quack", root, filepath.Join("child", "collision"), "b", 500)
	must(t, os.WriteFile(filepath.Join(child, "collision"), []byte("b"), 0600))
	legacy("quack", root, filepath.Join("child", "deleted"), "missing", 300)
	legacy("quack", child, "forgotten", "older", 400)
	must(t, os.Remove(filepath.Join(filepath.Dir(a.timelineFiles()), sessionID(child), sessionID("forgotten"), "path")))
	must(t, os.WriteFile(filepath.Join(child, "note"), []byte("two"), 0600))
	for range 2 {
		a.loadHistory("note")
		waitHistory(t, a)
		if len(a.history.rows) != 2 || !a.history.rows[0].file.current {
			t.Fatal(a.history.rows)
		}
	}
	files, older, err := deletedFiles(t.Context(), child, a.timelineFiles(), "", a.prefs)
	must(t, err)
	if len(files) != 1 || files[0].name != "deleted" || !older {
		t.Fatal(files)
	}
	merged, err := snapshots(a.timelineDir("collision"))
	must(t, err)
	if len(merged) != 2 || merged[0].when == merged[1].when {
		t.Fatal("a version was lost when timestamps matched", merged)
	}
	found, err := olderHistory(child, a.timelineFiles(), "forgotten", "", a.prefs)
	must(t, err)
	if len(found.versions) != 1 {
		t.Fatal("older history unreachable", found)
	}
}

func TestTimelineSSHIdentity(t *testing.T) {
	r, err := parseSSH("ssh://me@example.com:2200/srv/my%20project")
	must(t, err)
	full := r.fileURL("lib/one #2.go")
	if got := timelineRelative(r.url+"/lib", full); got != "one #2.go" {
		t.Fatal(got)
	}
	for _, root := range []string{"ssh://me@example.com/srv", "ssh://other@example.com:2200/srv", "ssh://me@example.com:2200/srv/my", "/srv"} {
		if timelineRelative(root, full) != "" {
			t.Fatal(root)
		}
	}
}

func TestTimelineFirstRename(t *testing.T) {
	root := t.TempDir()
	a := historyApp(t, root)
	a.prefs.TimelineVersions = 1
	for _, name := range []string{"note", ".env"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("on disk"), 0600))
	}
	a.open("note")
	a.typed("draft ")
	rename := func(old, next string) {
		t.Helper()
		must(t, a.session.rename(old, next, a.prefs))
		waitTimelineWrite(t, a)
	}
	rename("note", "middle")
	rename("middle", "final")
	rows, err := localTimeline(a.timelineDir("final"), "final")
	must(t, err)
	if len(rows) != 2 || rows[0].file.event != timelineRename || !strings.Contains(rows[0].subject, "middle → final") {
		t.Fatal(rows)
	}
	data, err := readSnapshot(rows[0].file.blob)
	must(t, err)
	if string(data) != "on disk" || !a.doc().dirty() {
		t.Fatal("rename changed or captured a draft", string(data))
	}
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	waitTimelineWrite(t, a)
	list, err := timelineEntries(a.timelineDir("final"), true)
	must(t, err)
	if len(list) != 1 || list[0].event != "" {
		t.Fatal("stale rename after snapshot expired", list)
	}
	rename(".env", "plain")
	rename("plain", "private.key")
	for _, name := range []string{".env", "plain", "private.key"} {
		if _, err := os.Stat(a.timelineDir(name)); !os.IsNotExist(err) {
			t.Fatal("captured an excluded file", name, err)
		}
	}
}
