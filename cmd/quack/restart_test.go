package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestartWindows(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	exe, err := os.Executable()
	must(t, err)
	must(t, restartWindows(exe))
	dir, err := restartDir()
	must(t, err)
	must(t, os.MkdirAll(dir, 0700))
	stale := filepath.Join(dir, "1")
	must(t, os.WriteFile(stale, []byte(filepath.Join(dir, "missing")), 0600))

	requests := make(chan os.Signal, 1)
	stop, err := listenForRestart(requests)
	must(t, err)
	if restartWindows(filepath.Join(dir, "other")) == nil || len(requests) != 0 {
		t.Fatal("accepted foreign restart path")
	}
	must(t, restartWindows(exe))
	a := &app{}
	a.quitFor(<-requests)
	if !a.quit || a.restart != (restartRequest{exe: exe}) {
		t.Fatal("did not request this executable", a.restart)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("kept the entry of a crashed window")
	}
	// A signal during a pending restart closes the window for good.
	a.quitFor(os.Interrupt)
	if a.restart != (restartRequest{}) {
		t.Fatal("restarted after an interrupt")
	}
	requests <- os.Interrupt
	if restartWindows(exe) == nil {
		t.Fatal("ignored a window that did not accept the request")
	}
	stop()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("closed window is still listed", entries, err)
	}
	must(t, restartWindows(exe))
}

func TestRestartedView(t *testing.T) {
	if restartedView() != nil {
		t.Fatal("ordinary launch restored a view")
	}
	t.Setenv(restartEnv, "code,minimized")
	v := restartedView()
	if v == nil || v.focus != "code" || !v.minimized {
		t.Fatal("lost the view", v)
	}
	if _, ok := os.LookupEnv(restartEnv); ok {
		t.Fatal("new windows would inherit the restart")
	}
	a := previewApp(t)
	a.open("a.go")
	a.focus = "search"
	a.restoreView(v)
	if a.focus != "code" {
		t.Fatal("lost editor focus")
	}
}
