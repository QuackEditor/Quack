//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

type unixPTY struct {
	*os.File
	cmd *exec.Cmd
}

func startPTY(dir string, args []string, cols, rows int) (terminalPTY, error) {
	if len(args) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		args = []string{shell}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=Quack")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	return &unixPTY{f, cmd}, nil
}
func (p *unixPTY) Resize(w, h int) error {
	return pty.Setsize(p.File, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
}
func (p *unixPTY) Close() error {
	// Closing the controlling terminal hangs up its foreground process group.
	err := p.File.Close()
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP)
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
	return err
}

func (p *unixPTY) exitCode() int { return p.cmd.ProcessState.ExitCode() }

func (p *unixPTY) shellPID() int { return p.cmd.Process.Pid }
