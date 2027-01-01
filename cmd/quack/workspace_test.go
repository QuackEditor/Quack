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

func workspaceFixture(t *testing.T) *app {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var c workspaceFile
	for _, project := range []string{"left", "right"} {
		folder := filepath.Join(dir, project, "api")
		must(t, os.MkdirAll(filepath.Join(folder, "src"), 0700))
		must(t, os.WriteFile(filepath.Join(folder, "src", "config.go"), []byte("package common\nfunc "+project+"Symbol() {}\n"), 0600))
		c.Folders = append(c.Folders, workspaceLocation{Path: folder, Name: project})
	}
	c.Folders = append(c.Folders, workspaceLocation{Path: "ssh://user@example.com/srv/api", Name: "Remote"})
	file := filepath.Join(dir, "project"+workspaceExt)
	must(t, c.export(file))
	a := historyApp(t, dir)
	a.root = file
	must(t, a.initWorkspace(c))
	a.rebuild()
	return a
}
func TestWorkspaceRoutesFiles(t *testing.T) {
	a := workspaceFixture(t)
	left, right := a.workspace.folders[0], a.workspace.folders[1]
	if left.key == right.key || a.entries[0].name != left.key || a.entries[2].name != right.key {
		t.Fatalf("bad tree %#v", a.entries)
	}
	rel := filepath.Join("src", "config.go")
	l, r := filepath.Join(left.key, rel), filepath.Join(right.key, rel)
	must(t, os.WriteFile(filepath.Join(left.Path, ".editorconfig"), []byte("root = true\n[*.go]\nindent_style = space\nindent_size = 7\n"), 0600))
	a.open(l)
	if a.doc() == nil || a.doc().indent.Size != 7 {
		t.Fatalf("folder config missing %s", a.notice)
	}
	a.typed("// draft\n")
	a.open(r)
	if a.doc() == nil || a.doc().dirty() || a.doc().indent.Size == 7 || !strings.Contains(contents(a.doc().root), "rightSymbol") {
		t.Fatal("crossed roots")
	}
	a.saveFiles(true)
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	for _, name := range []string{l, r} {
		data, err := os.ReadFile(a.absolutePath(name))
		must(t, err)
		if strings.HasPrefix(string(data), "// draft") != (name == l) {
			t.Fatalf("incorrect save: %s %s", name, data)
		}
	}
	if a.timelineDir(l) == a.timelineDir(r) || a.timelineDir(l) != (&session{root: left.Path, state: a.state}).timelineDir(rel) {
		t.Fatal("timeline identity")
	}
	must(t, a.session.rename(l, "renamed.go", a.prefs))
	if a.Tabs[0].doc.path != filepath.Join(left.Path, "src", "renamed.go") || a.Tabs[1].doc.path != filepath.Join(right.Path, rel) {
		t.Fatal("renamed wrong file")
	}
	for _, bad := range []string{"", ".", left.key + string(filepath.Separator) + "../oops", "unknown", "/absolute"} {
		if _, _, _, err := a.fileTarget(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
func TestWorkspacePersistence(t *testing.T) {
	a := workspaceFixture(t)
	result := openWelcomeFolder(context.Background(), a.root)
	must(t, result.err)
	s := result.session
	if s == nil || s.workspace == nil || s.title() != "project" || folderMissing(s.root) {
		t.Fatal("workspace not opened")
	}
	f := s.workspace.folders[0]
	key := f.key
	name := filepath.Join(key, "src", "config.go")
	buf := &tab{Name: name}
	must(t, s.loadTab(buf))
	buf.doc.typeText("edit", false)
	s.Tabs = []*tab{buf}
	s.Expanded[key] = false
	c := s.workspaceConfig()
	c.Folders[0].Name = "other"
	slices.Reverse(c.Folders)
	s.WorkspaceLayout = &c
	must(t, s.persist())
	s.close()
	result = openWelcomeFolder(context.Background(), a.root)
	must(t, result.err)
	s = result.session
	defer s.close()
	if s.Expanded[key] || s.workspace.folders[2].key != key || s.workspace.folders[2].Name != "other" {
		t.Fatal("layout or identity changed")
	}
	must(t, s.loadTab(s.Tabs[0]))
	if !strings.HasPrefix(contents(s.doc().root), "edit") {
		t.Fatal("lost draft")
	}
	file := filepath.Join(t.TempDir(), "copy"+workspaceExt)
	must(t, s.workspaceConfig().export(file))
	data, err := os.ReadFile(file)
	must(t, err)
	if strings.Contains(string(data), "edit") || strings.Contains(string(data), "SSH") || strings.Contains(string(data), "WorkspaceLayout") {
		t.Fatal("export leaked state")
	}
	if s.workspaceConfig().export(file) == nil {
		t.Fatal("overwrote workspace")
	}
	if _, _, _, err := s.fileTarget(s.workspace.folders[0].key); err == nil {
		t.Fatal("import granted SSH")
	}
}
func TestWorkspaceSearch(t *testing.T) {
	a := workspaceFixture(t)
	left, right := a.workspace.folders[0], a.workspace.folders[1]
	rel := filepath.Join("src", "config.go")
	l, r := filepath.Join(left.key, rel), filepath.Join(right.key, rel)
	draft := (*tree)(nil).replace(0, 0, "package draft\nfunc changedSymbol() {}\n")
	run := func(query string, quick, symbols bool) []string {
		a.quick = quick
		jobs := a.workspaceQueries(map[string]*tree{l: draft}, []string{r})
		out := make(chan result, 8)
		go searchWorkspace(t.Context(), jobs, query, quick, symbols, out)
		var paths []string
		for v := range out {
			if v.problem != "" {
				t.Fatal(v.problem)
			}
			paths = append(paths, v.path)
		}
		slices.Sort(paths)
		return paths
	}
	both := []string{l, r}
	slices.Sort(both)
	for _, tc := range []struct {
		q              string
		quick, symbols bool
		want           []string
	}{
		{"common", false, false, []string{r}}, {"changed", false, false, []string{l}}, {"config", true, false, both}, {"Symbol", true, true, both},
	} {
		if got := run(tc.q, tc.quick, tc.symbols); !slices.Equal(got, tc.want) {
			t.Errorf("%q results %q want %q", tc.q, got, tc.want)
		}
	}
	a.options.Folder = left.key
	if got := run("Symbol", false, false); !slices.Equal(got, []string{l}) {
		t.Errorf("scope: %q", got)
	}
}

func TestWorkspaceOffline(t *testing.T) {
	root, url := sshFixture(t)
	path := filepath.Join(root, "work.txt")
	must(t, os.WriteFile(filepath.Join(root, ".editorconfig"), []byte("root = true\n[*.txt]\nindent_size = 6\n"), 0600))
	must(t, os.WriteFile(path, []byte("original\n"), 0600))
	local := t.TempDir()
	manifest := filepath.Join(local, "project"+workspaceExt)
	must(t, (workspaceFile{Folders: []workspaceLocation{{Path: local}, {Path: url}}}).export(manifest))
	open := func() *session {
		result := openWelcomeFolder(t.Context(), manifest)
		must(t, result.err)
		return result.session
	}
	s := open()
	f := s.workspace.folders[1]
	s.WorkspaceSSH = map[string]bool{f.Path: true}
	name := filepath.Join(f.key, "work.txt")
	buf := &tab{Name: name}
	must(t, s.loadTab(buf))
	if buf.doc.indent.Size != 6 {
		t.Fatalf("SSH .editorconfig not applied, indent %d", buf.doc.indent.Size)
	}
	buf.doc.typeText("my ", false)
	s.Tabs = []*tab{buf}
	must(t, s.persist())
	cache := s.offlinePath(name, buf.SSHRevision)
	s.close()
	before := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	s = open()
	must(t, s.loadTab(s.current()))
	if got := contents(s.doc().root); got != "my original\n" {
		t.Fatalf("restored %q", got)
	}
	s.workspace.folders[1].failure = "Offline"
	a := &app{session: s}
	for _, quick := range []bool{false, true} {
		a.quick = quick
		query := "my original"
		if quick {
			query = "work"
		}
		out := make(chan result, 8)
		jobs := a.workspaceQueries(nil, nil)
		go searchWorkspace(t.Context(), jobs[1:], query, quick, false, out)
		found, partial := false, false
		for row := range out {
			if row.path == name {
				found = true
			}
			if strings.Contains(row.problem, "Offline") {
				partial = true
			}
		}
		if !found || !partial {
			t.Fatal("missing offline results or indicator", quick, found, partial)
		}
	}
	s.doc().typeText("new ", false)
	must(t, s.persist())
	s.close()
	t.Setenv("PATH", before)
	must(t, os.WriteFile(path, []byte("another edit\n"), 0600))
	s = open()
	defer s.close()
	must(t, s.loadTab(s.current()))
	if got := contents(s.doc().root); got != "my new original\n" {
		t.Fatalf("reopened %q", got)
	}
	if s.doc().save() == nil {
		t.Fatal("stale base overwrote server")
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "another edit\n" {
		t.Fatal("changed remote content")
	}
	s.doc().close()
	s.Tabs = nil
	must(t, s.persist())
	if _, err = os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("kept closed file")
	}
}

func TestWorkspaceRemoteChanges(t *testing.T) {
	dir, raw := sshFixture(t)
	path := filepath.Join(dir, "work.txt")
	must(t, os.WriteFile(path, []byte("first\n"), 0600))
	a := historyApp(t, t.TempDir())
	must(t, a.initWorkspace(workspaceFile{Folders: []workspaceLocation{{Path: a.root}, {Path: raw}}}))
	f := a.workspace.folders[1]
	a.WorkspaceSSH = map[string]bool{f.Path: true}
	a.open(filepath.Join(f.key, "work.txt"))
	if a.doc() == nil {
		t.Fatal(a.notice)
	}
	refresh := func(text string) {
		t.Helper()
		must(t, os.WriteFile(path, []byte(text), 0600))
		if f.pending != nil {
			f.refresh = true
		} else {
			a.startWorkspaceList(f)
		}
		deadline := time.Now().Add(5 * time.Second)
		for f.pending != nil && time.Now().Before(deadline) {
			a.pollWorkspace()
			time.Sleep(time.Millisecond)
		}
		if f.pending != nil || f.failure != "" {
			t.Fatal("refresh failed", f.failure)
		}
	}
	refresh("second version\n")
	if contents(a.doc().root) != "second version\n" {
		t.Fatal("stale downloaded file", a.notice)
	}
	a.typed("draft ")
	refresh("third version\n")
	if !a.doc().dirty() || contents(a.doc().root) != "draft second version\n" {
		t.Fatal("overwrote a draft", a.notice)
	}
	if a.doc().save() == nil {
		t.Fatal("wrote over a remote edit")
	}
}

func TestWorkspaceRemoteSymbols(t *testing.T) {
	dir, raw := sshFixture(t)
	r, err := parseSSH(raw)
	must(t, err)
	defer r.close()
	must(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package server\nfunc Serve() {}\n"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "lib.py"), []byte("def greet(): pass\n"), 0600))
	jobs := []folderQuery{{key: "API", root: raw, remote: r}}
	for _, query := range []string{"", "Serve"} {
		out := make(chan result, 8)
		go collectWorkspaceSymbols(t.Context(), jobs, query, nil, out)
		var names []string
		for row := range out {
			if row.problem != "" || !withinEntry(row.path, "API") {
				t.Fatalf("bad row %#v", row)
			}
			names = append(names, row.preview)
		}
		slices.Sort(names)
		if !slices.Contains(names, "Serve") || (query == "") != slices.Contains(names, "greet") {
			t.Fatal(query, names)
		}
	}
}

func TestWorkspaceTabTitle(t *testing.T) {
	a := workspaceFixture(t)
	a.scale = 1
	a.files.glyphs = make(map[rune]glyph)
	for _, r := range "main.go · FrontendBackend…" {
		a.files.glyphs[r] = glyph{advance: 9}
	}
	f := a.workspace.folders[0]
	f.Name = "Frontend"
	tab := &tab{Name: filepath.Join(f.key, "main.go")}
	var title tabTitle
	for _, label := range []string{"Frontend", "Frontend", "Backend"} {
		f.Name = label
		a.measureTab(&title, tab, 600)
		if title.label != "main.go · "+label {
			t.Fatalf("workspace label %q", title.label)
		}
	}
}

func TestWorkspaceFolderPicker(t *testing.T) {
	a := workspaceFixture(t)
	saved := pickDesktopFolder
	defer func() { pickDesktopFolder = saved }()
	start := len(a.workspace.folders)
	choose := func(path string, err error) {
		t.Helper()
		calls := 0
		pickDesktopFolder = func(*app, context.Context) (string, error) { calls++; return path, err }
		a.askAddFolder()
		a.askAddFolder()
		waitExtensions(t, a, "workspace folder picker", func() bool { return a.extensions.chosen == nil })
		if calls != 1 {
			t.Fatal("picker count", calls)
		}
	}
	choose("", nil)
	if a.picker != nil || len(a.workspace.folders) != start || a.closeProject {
		t.Fatal("cancel changed workspace")
	}
	dir := filepath.Join(t.TempDir(), "Test Folder")
	must(t, os.Mkdir(dir, 0700))
	choose(dir, nil)
	if a.picker != nil || len(a.workspace.folders) != start+1 || filepath.Base(a.workspace.folders[start].Path) != "Test Folder" {
		t.Fatal("selection not applied", a.notice)
	}
	choose(dir, nil)
	if len(a.workspace.folders) != start+1 {
		t.Fatal("duplicate folder added")
	}
	choose("", os.ErrNotExist)
	if a.picker == nil {
		t.Fatal("no fallback when system picker unavailable")
	}
	press(a, "Escape", 0)
	a.askAddSSHFolder()
	if a.picker == nil || a.picker.field.text != "" {
		t.Fatal("expected a separate SSH prompt")
	}
}

func TestWorkspaceConvertOffline(t *testing.T) {
	dir, url := sshFixture(t)
	for _, file := range []string{"work.txt", "background.txt"} {
		must(t, os.WriteFile(filepath.Join(dir, file), []byte("original\n"), 0600))
	}
	s := sshOpen(t, url)
	s.Tabs = []*tab{{Name: "work.txt"}, {Name: "background.txt"}}
	for _, v := range s.Tabs {
		must(t, s.loadTab(v))
		v.doc.typeText("my ", false)
	}
	must(t, s.persist())
	s.close()
	s = sshOpen(t, url)
	must(t, s.loadTab(s.current()))
	// Force the foreground file through the in-memory path. The inactive
	// tab only has the old window's offline file and checkpoint.
	must(t, os.Remove(s.offlinePath(s.current().Name, s.current().SSHRevision)))
	c := s.workspaceConfig()
	c.Folders = append(c.Folders, workspaceLocation{Path: t.TempDir()})
	t.Setenv("PATH", t.TempDir())
	filename, err := s.newWorkspace(c)
	must(t, err)
	must(t, os.Remove(s.offlinePath(s.Tabs[1].Name, s.Tabs[1].SSHRevision)))
	project := openWorkspace(t.Context(), filename)
	must(t, project.err)
	next := project.session
	defer next.close()
	if len(next.Tabs) != 2 {
		t.Fatal("lost open files")
	}
	for _, tab := range next.Tabs {
		if !tab.cached() {
			t.Fatal("no saved base", tab.Name)
		}
		must(t, next.loadTab(tab))
		if contents(tab.doc.root) != "my original\n" || contents(tab.doc.saved) != "original\n" {
			t.Fatal("lost draft", tab.Name)
		}
	}
}
