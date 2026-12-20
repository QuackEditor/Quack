package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestRaiseOpenFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	file := filepath.Join(root, "example.txt")
	must(t, os.WriteFile(file, []byte("example"), 0600))
	s, _, err := openProject(file)
	must(t, err)
	defer s.close()
	var raises atomic.Int32
	stop, err := s.listenForRaise(func() bool {
		raises.Add(1)
		return true
	})
	must(t, err)
	defer stop()

	ctx := context.Background()
	if result := launchProject(ctx, file); result.err == nil || raises.Load() != 0 {
		t.Fatal("silently dropped a file argument", result)
	}
	if result := launchProject(ctx, root); result != (projectResult{raised: true}) || raises.Load() != 1 {
		t.Fatal("command line did not raise the existing window", result)
	}
	must(t, rememberProject(root))
	a := &app{welcome: newWelcome()}
	a.chooseProject(ctx, firstRecent)
	result := <-a.welcome.pending
	if a.finishWelcomeOpen(result) != nil || !a.quit || a.welcome.message != "" || raises.Load() != 2 {
		t.Fatal("recent project did not dismiss the welcome screen", result)
	}
	if other, err := openSession(s.root); err == nil {
		other.close()
		t.Fatal("activation released the session lock")
	}
}

func TestRaiseOpenRemote(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := openSession("ssh://dev@host/work/app")
	must(t, err)
	defer s.close()
	stop, err := s.listenForRaise(func() bool { return true })
	must(t, err)
	defer stop()

	a := &app{welcome: newWelcome(), painter: &painter{}}
	ctx := context.Background()
	a.chooseProject(ctx, welcomeRemote)
	a.field.text = "ssh:dev@host:/work/app/"
	a.chooseProject(ctx, welcomeRemote)
	result := <-a.welcome.pending
	if a.finishWelcomeOpen(result) != nil || !a.quit || a.dialog != "" || a.welcome.message != "" {
		t.Fatal("expected to reuse the normalized SSH destination", result)
	}
}

func TestRaiseRejected(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	s, _, err := openProject(root)
	must(t, err)
	defer s.close()
	stop, err := s.listenForRaise(func() bool { return false })
	must(t, err)
	owner := windowOwner(s.lock)
	result := openWelcomeFolder(context.Background(), root)
	stop()
	a := &app{welcome: newWelcome()}
	if a.finishWelcomeOpen(result) != nil || a.quit || a.welcome.message == "" {
		t.Fatal("an unacknowledged request closed the welcome screen", result)
	}
	if owner == "" || windowOwner(s.lock) != "" || owner.raise(context.Background()) {
		t.Fatal("stale activation endpoint")
	}
}
