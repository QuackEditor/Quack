//go:build !qediag

package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	runtime.LockOSThread()
	ready := startupPipe()
	if e := run(ready); e != nil {
		if ready != nil {
			fmt.Fprint(ready, e)
		} else {
			fmt.Fprintln(os.Stderr, "qe:", e)
		}
		os.Exit(1)
	}
}
