package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/UserExistsError/conpty"
	"golang.org/x/sys/windows"
)

type windowsPTY struct{ *conpty.ConPty }

func (p *windowsPTY) shellPID() int { return p.Pid() }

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
	exe, err := exec.LookPath(args[0])
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(exe) {
		return nil, exec.ErrDot
	}
	args = slices.Clone(args)
	args[0] = exe
	// ConPtyEnv passes the environment block directly to CreateProcess.
	// Replace inherited terminal settings even when their casing differs.
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(key, "TERM") || strings.EqualFold(key, "COLORTERM") || strings.EqualFold(key, "TERM_PROGRAM")
	})
	p, err := conpty.Start(windows.ComposeCommandLine(args),
		conpty.ConPtyWorkDir(dir),
		conpty.ConPtyDimensions(w, h),
		conpty.ConPtyEnv(append(env, "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=Quack")),
	)
	if err != nil {
		return nil, err
	}
	return &windowsPTY{p}, nil
}
