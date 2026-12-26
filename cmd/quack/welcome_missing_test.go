package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func recentApp() *app {
	a := scrollApp()
	a.heading.glyphs = make(map[rune]glyph)
	for _, r := range recentTitle {
		a.heading.glyphs[r] = glyph{advance: 17}
	}
	return a
}

func TestMissingRecent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	present, gone, file := filepath.Join(dir, "present"), filepath.Join(dir, "gone"), filepath.Join(dir, "file")
	must(t, os.Mkdir(present, 0700))
	must(t, os.WriteFile(file, nil, 0600))
	const remote = "ssh://example.invalid/path"
	for _, root := range []string{present, gone, file, filepath.Join(file, "child"), remote} {
		must(t, rememberProject(root))
	}
	a := recentApp()
	a.w, a.h = 860, 620
	a.welcome = newWelcome()
	w := a.welcome
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	woken := make(chan bool, 10)
	w.checkFolders(ctx, func() { woken <- true })
	if len(w.checking) != 4 || w.checking[remote] {
		t.Fatal("expected only local checks", w.checking)
	}
	for i := 0; i < 4; i++ {
		select {
		case check := <-w.checks:
			w.missing[check.root] = check.missing
			<-woken
		case <-time.After(10 * time.Second):
			t.Fatal("missing check result")
		}
	}
	if w.missing[present] || !w.missing[gone] || !w.missing[file] || !w.missing[filepath.Join(file, "child")] {
		t.Fatal(w.missing)
	}
	b := a.welcomeLayout().clear
	if b.w == 0 || a.welcomeLayout().hit(b.x+4, b.y+4, len(w.projects)) != welcomeMissing {
		t.Fatal("missing button", b)
	}
	// One folder came back after the check.
	must(t, os.Mkdir(gone, 0700))
	a.chooseProject(ctx, welcomeMissing)
	if len(w.projects) != 2 || a.welcomeLayout().clear.w != 0 {
		t.Fatal("rows should disappear at once", w.projects)
	}
	update := <-w.refresh
	must(t, update.err)
	if list := update.projects; len(list) != 3 || list[0].root != remote || list[1].root != gone || list[2].root != present {
		t.Fatal(list)
	}
}

func TestRemoveRecent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := filepath.Dir(fixture(t, "file.txt", "original"))
	s, err := openSession(root)
	must(t, err)
	defer s.close()
	s.Tabs = []*tab{{Name: "file.txt"}}
	must(t, s.loadTab(s.Tabs[0]))
	s.Tabs[0].doc.typeText("unsaved ", true)
	must(t, s.persist())
	for _, p := range []string{"ssh://host/a", "ssh://host/b", root} {
		must(t, rememberProject(p))
	}
	a := recentApp()
	a.w, a.h = 860, 620
	a.welcome = newWelcome()
	w := a.welcome
	l := a.welcomeLayout()
	e := event{kind: evDown, button: 1, x: l.list.x + l.list.w - 20, y: l.list.y + 24}
	a.win = &window{}
	a.welcomeEvent(e)
	e.kind = evUp
	id := a.welcomeEvent(e)
	if id != -1 {
		t.Fatal("expected first remove button", id)
	}
	a.chooseProject(context.Background(), id)
	// Remove the last one by keyboard before the first removal is reloaded.
	w.selected = firstRecent + 1
	a.chooseProject(context.Background(), a.welcomeEvent(event{kind: evKey, key: "Delete"}))
	if w.selected != firstRecent {
		t.Fatal("lost keyboard position", w.selected)
	}
	update := <-w.refresh
	must(t, update.err)
	if len(update.projects) != 1 || update.projects[0].root != "ssh://host/b" {
		t.Fatal("removed project returned", update.projects)
	}
	// Opening the folder again brings it back with its draft intact.
	must(t, rememberProject(root))
	list, err := loadRecent()
	must(t, err)
	if len(list) != 2 || list[0].root != root || !list[0].edited {
		t.Fatal("lost draft", list)
	}
}

func TestRecentButtonsFit(t *testing.T) {
	a := recentApp()
	a.welcome = &welcomeScreen{
		projects: []recentProject{{root: "/gone"}, {root: "/draft", edited: true}},
		missing:  map[string]bool{"/gone": true, "/draft": true},
	}
	for _, size := range [][2]int{{540, 300}, {700, 500}, {860, 620}, {1920, 1080}} {
		a.w, a.h = size[0], size[1]
		l := a.welcomeLayout()
		if l.reopen.w < 112 || l.clear.w != a.clearWidth(l.clearLabel) || l.reopen.x+l.reopen.w >= l.clear.x ||
			l.clear.x+l.clear.w > l.list.x+l.list.w || l.untitled != (size[0] < 860) {
			t.Fatal("buttons don't fit", size, l)
		}
	}
	a.welcome.projects = a.welcome.projects[1:]
	if a.welcomeLayout().clear.w != 0 {
		t.Fatal("projects with drafts should not be cleared")
	}
}
