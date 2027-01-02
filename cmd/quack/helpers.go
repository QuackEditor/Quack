package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func siblingHelper(name string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return exec.LookPath(filepath.Join(filepath.Dir(exe), name))
}

func helperPath(name string) (string, error) {
	if path, err := siblingHelper(name); err == nil {
		return path, nil
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", errors.New("Install " + name + " beside quack or on PATH")
	}
	return path, nil
}

// The caller reads stdout and waits for the command.
func startOutput(cmd *exec.Cmd) (io.ReadCloser, error) {
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	return out, err
}

// Each helper has one reader. Finish reading before Wait closes both pipes.
// Even after killing a child, a grandchild may still hold stdout open.
func startHelper(ctx context.Context, cmd *exec.Cmd, grace time.Duration) (io.WriteCloser, io.ReadCloser, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, nil, err
	}
	cmd.WaitDelay = time.Second
	if grace > 0 {
		// EOF lets the LSP helper shut down its server, even during startup.
		cmd.Cancel, cmd.WaitDelay = in.Close, grace
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	if grace == 0 {
		context.AfterFunc(ctx, func() { out.Close() })
	}
	return in, out, nil
}
