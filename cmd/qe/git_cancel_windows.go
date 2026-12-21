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
