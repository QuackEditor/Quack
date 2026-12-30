package main

import (
	"github.com/UserExistsError/conpty"
	"golang.org/x/sys/windows"
	"os"
)

func startPTY(dir string, args []string, w, h int) (terminalPTY, error) {
	if len(args) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = os.Getenv("COMSPEC")
		}
		if shell == "" {
			shell = "cmd.exe"
		}
		args = []string{shell}
	}
	return conpty.Start(windows.ComposeCommandLine(args), conpty.ConPtyWorkDir(dir), conpty.ConPtyDimensions(w, h), conpty.ConPtyEnv(append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=Quack")))
}
