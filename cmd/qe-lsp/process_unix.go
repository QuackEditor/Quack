//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminate(cmd *exec.Cmd) {
	// Some servers run a separate analysis process which inherits the pipe.
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
