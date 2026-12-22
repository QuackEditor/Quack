package main

import (
	"context"
	"os/exec"
	"strconv"
)

func cancelGitChildren(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return backgroundCommand(context.Background(), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}

// A console program without a window can't be asked to stop, so a cancelled
// job can leave index.lock behind.
func stopGitJob(cmd *exec.Cmd) { cancelGitChildren(cmd) }
