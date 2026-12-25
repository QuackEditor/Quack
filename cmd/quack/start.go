//go:build !quackdiag

package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	if socket := os.Getenv("QUACK_GIT_ASKPASS"); socket != "" {
		os.Exit(askpassMain(socket))
	}
	if root := os.Getenv("QUACK_GIT_EDIT"); root != "" {
		os.Exit(gitEditorMain(root))
	}
	runtime.LockOSThread()
	ready := startupPipe()
	if e := run(ready); e != nil {
		if ready != nil {
			fmt.Fprint(ready, e)
		} else {
			fmt.Fprintln(os.Stderr, "quack:", e)
		}
		os.Exit(1)
	}
}
