//go:build !windows

package main

import (
	"flag"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDetachedLaunch(t *testing.T) {
	// Reuse the test executable as a headless stand-in for the editor.
	if pipe := startupPipe(); pipe != nil {
		defer pipe.Close()
		sid, err := unix.Getsid(0)
		if err != nil || sid != os.Getpid() || os.Getenv(startupEnv) != "" {
			pipe.WriteString("child did not start in its own session")
			return
		}
		null, err := os.Stat(os.DevNull)
		must(t, err)
		for _, stream := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
			info, err := stream.Stat()
			if err != nil || !os.SameFile(info, null) {
				pipe.WriteString("child inherited a terminal stream")
				return
			}
		}
		pipe.WriteString(flag.Arg(0))
		return
	}

	launch := func(reply string) error {
		return launchDetached([]string{"-test.run=^TestDetachedLaunch$", "--", reply})
	}
	must(t, launch(startupOK))
	const failure = "this folder is already open"
	if err := launch(failure); err == nil || err.Error() != failure {
		t.Fatalf("lost startup error: %v", err)
	}
	if err := launch(""); err == nil {
		t.Fatal("child exited without reporting a successful launch")
	}
}
