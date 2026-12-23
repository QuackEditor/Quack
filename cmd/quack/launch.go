package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

const (
	startupEnv = "_QUACK_STARTUP_FD"
	startupOK  = "ready"
)

func launchDetached(args []string) error {
	return launchWindow(context.Background(), args)
}

func launchWindow(ctx context.Context, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return launchProgram(ctx, exe, args)
}

func launchProgram(ctx context.Context, exe string, args []string) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()

	cmd := exec.Command(exe, args...)
	attachStartupPipe(cmd, w)
	err = cmd.Start()
	w.Close()
	if err != nil {
		return err
	}
	// A welcome window can outlive the windows it starts.
	go cmd.Wait()

	// Quitting the launcher stops the wait without killing other editors.
	stop := context.AfterFunc(ctx, func() { r.Close() })
	defer stop()
	msg, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	switch string(msg) {
	case startupOK:
		return nil
	case "":
		return errors.New("editor exited during startup")
	default:
		return errors.New(string(msg))
	}
}
