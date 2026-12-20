package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
