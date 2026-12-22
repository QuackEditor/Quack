//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

func cancelGitChildren(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// Git removes its lock files on SIGTERM. Give it time to finish before
// exec kills it.
func stopGitJob(cmd *exec.Cmd) {
	cancelGitChildren(cmd)
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
}
