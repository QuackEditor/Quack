package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRecentDrafts(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	root := filepath.Dir(fixture(t, "file.txt", "original"))
	s, err := openSession(root)
	must(t, err)
	defer s.close()
	s.Tabs = []*tab{{Name: "other"}, {Name: "file.txt"}}
	must(t, s.loadTab(s.Tabs[1]))
	d := s.Tabs[1].doc
	d.typeText("unsaved ", true)
	must(t, s.persist())
	// A draft should be discoverable even after falling out of Recent.
	w := newWelcome()
	if len(w.projects) != 1 || w.projects[0].root != root || !w.projects[0].edited {
		t.Fatal("missing inactive draft", w.projects)
	}
	must(t, rememberProject(root))
	must(t, d.save())
	must(t, s.persist())
	w = newWelcome()
	if len(w.projects) != 1 || w.projects[0].edited {
		t.Fatal("saved draft still marked", w.projects)
	}
	s.Tabs[0].Conflicts = []delta{{At: 1}}
	must(t, s.persist())
	if list := newWelcome().projects; len(list) != 1 || !list[0].edited {
		t.Fatal("missing conflict or duplicate entry", list)
	}
}

func TestLegacyRecentDrafts(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	for root, data := range map[string]string{
		"ssh://host/work/edited":   `{"Window":{},"Tabs":[{},{"Edits":[{"At":12}]}]}`,
		"ssh://host/work/conflict": `{"Tabs":[{"Conflicts":[{}]}]}`,
		"ssh://host/work/clean":    `{"Tabs":[{"Edits":[]}]}`,
		"ssh://host/work/broken":   `{"Tabs":[`,
	} {
		must(t, rememberProject(root))
		dir := filepath.Join(base, "qc", sessionID(root))
		must(t, os.MkdirAll(dir, 0700))
		must(t, os.WriteFile(filepath.Join(dir, "session.json"), []byte(data), 0600))
	}
	w := newWelcome()
	if len(w.projects) != 4 {
		t.Fatal(w.projects)
	}
	for _, p := range w.projects {
		if !p.remote || p.edited != (p.name == "edited" || p.name == "conflict") {
			t.Error(p)
		}
		if _, err := os.Stat(filepath.Join(base, "qc", sessionID(p.root), "lock")); !os.IsNotExist(err) {
			t.Fatal("welcome should not open a session")
		}
	}
}

func TestRecentCheckpointScope(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	save := func(appName, project, reported string) {
		t.Helper()
		dir := filepath.Join(base, appName, sessionID(project))
		must(t, os.MkdirAll(dir, 0700))
		data, err := json.Marshal(struct{ DraftRoot string }{reported})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, "session.json"), data, 0600))
	}
	const current = "ssh://dev@test.invalid/project"
	const other = "ssh://other@test.invalid/project"
	const legacy = "ssh://dev@test.invalid/legacy"
	must(t, rememberProject(current))
	// A current checkpoint takes precedence over an older draft. A checkpoint
	// copied into a different project's state directory belongs to neither.
	save("qc", current, current)
	save("quack", current, "")
	save("quack", other, current)
	save("qe", legacy, legacy)
	for _, invalid := range []string{"relative", "ssh://user:private@test.invalid/project", "ssh://test.invalid/work/../project"} {
		save("quack", invalid, invalid)
	}
	list, err := loadRecent()
	must(t, err)
	if len(list) != 2 || list[0].root != current || list[0].edited || list[1].root != legacy || !list[1].edited {
		t.Fatal("draft discovery mixed project identities or revived a superseded checkpoint")
	}
	save("quack", other, other)
	list, err = loadRecent()
	must(t, err)
	if len(list) != 3 || list[0].edited || !slices.ContainsFunc(list, func(p recentProject) bool { return p.root == other && p.edited }) {
		t.Fatal("a matching checkpoint did not recover its own project")
	}
}

func TestRecentDraftPrivacy(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.doc().typeText("private draft ", false)
	must(t, a.persist())
	must(t, rememberProject(a.root))
	before, err := os.ReadFile(a.state)
	must(t, err)
	list, err := loadRecent()
	must(t, err)
	if len(list) != 1 || !list[0].edited {
		t.Fatal("missing draft")
	}
	must(t, forgetProject(list[0]))
	other := t.TempDir()
	must(t, rememberProject(other))
	list, err = loadRecent()
	must(t, err)
	if len(list) != 1 || list[0].root != other || list[0].edited {
		t.Fatal("opening another project exposed a hidden draft")
	}
	state := filepath.Dir(a.state)
	dir := filepath.Dir(state)
	for file, want := range map[string]string{"recent.json": other, hiddenFile: a.root} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		must(t, err)
		var roots []string
		must(t, json.Unmarshal(data, &roots))
		if !slices.Equal(roots, []string{want}) {
			t.Fatalf("%s should contain only the intended project path", file)
		}
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{dir, state, a.state, filepath.Join(state, "lock"), filepath.Join(dir, "recent.json"), filepath.Join(dir, hiddenFile)} {
			info, err := os.Stat(path)
			must(t, err)
			if info.Mode().Perm()&0077 != 0 {
				t.Fatalf("%s is accessible to other users", filepath.Base(path))
			}
		}
	}
	must(t, rememberProject(a.root))
	after, err := os.ReadFile(a.state)
	must(t, err)
	list, err = loadRecent()
	must(t, err)
	if !bytes.Equal(before, after) || len(list) != 2 || list[0].root != a.root || !list[0].edited {
		t.Fatal("hiding or reopening modified the saved draft")
	}
}

func TestReopenEdited(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	other := filepath.Join(t.TempDir(), "with spaces")
	must(t, os.Mkdir(other, 0700))
	const remote = "ssh://example.invalid/path"
	projects := []recentProject{
		{root: root, edited: true}, {root: t.TempDir()}, {root: other, edited: true},
		{root: remote, name: "path", remote: true, edited: true},
	}
	var launched []string
	launch := func(_ context.Context, args []string) error {
		if len(args) != 2 || args[0] != "--" {
			t.Fatal(args)
		}
		launched = append(launched, args[1])
		return nil
	}
	ctx := context.Background()
	result := reopenEdited(ctx, projects, launch)
	must(t, result.err)
	if result.session == nil || result.session.root != root || !slices.Equal(launched, []string{remote, other}) {
		t.Fatal("expected current window plus two more", result, launched)
	}
	result.session.close()

	launched = nil
	failure := errors.New("unavailable")
	result = reopenEdited(ctx, projects, func(ctx context.Context, args []string) error {
		if args[1] == remote {
			return failure
		}
		return launch(ctx, args)
	})
	if !errors.Is(result.err, failure) || !strings.Contains(result.err.Error(), "path") ||
		result.session != nil || !slices.Equal(launched, []string{other, root}) {
		t.Fatal("failed project blocked remaining drafts", result, launched)
	}
}

func TestReopenEditedControls(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 540, 300
	a.welcome = &welcomeScreen{projects: make([]recentProject, 10)}
	a.heading.glyphs = make(map[rune]glyph)
	for _, r := range recentTitle {
		a.heading.glyphs[r] = glyph{advance: 14}
	}
	a.welcome.selected = welcomeRemote
	a.welcomeEvent(event{kind: evKey, key: "Tab"})
	if a.welcome.selected != firstRecent {
		t.Fatal("tab focused hidden button")
	}
	a.welcome.projects[9].edited = true
	for _, width := range []int{540, 1190} {
		a.w = width
		l := a.welcomeLayout()
		b := l.reopen
		gap := b.x - (l.headingX + a.width(&a.heading, recentTitle))
		if b.w == 0 || b.y+b.h > l.list.y || gap != 12 {
			t.Fatal("expected button next to Recent", width, l)
		}
	}
	b := a.welcomeLayout().reopen
	click := func() int {
		e := event{kind: evDown, button: 1, x: b.x + 8, y: b.y + 8}
		a.welcomeEvent(e)
		e.kind = evUp
		return a.welcomeEvent(e)
	}
	a.welcomeEvent(event{kind: evKey, key: "Up"})
	if a.welcomeEvent(event{kind: evKey, key: "Return"}) != welcomeEdited || click() != welcomeEdited {
		t.Fatal("cannot reopen a draft outside the viewport")
	}
	a.welcome.projects[9].edited = false
	if a.welcomeLayout().reopen != (box{}) || click() != 0 {
		t.Fatal("expected button to disappear after the last draft was saved")
	}
}
