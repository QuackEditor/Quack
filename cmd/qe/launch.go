//go:build !windows

package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
)

const (
	startupEnv = "_QE_STARTUP_FD"
	startupOK  = "ready"
)

// ExtraFiles starts at descriptor 3. Keep the pipe private to this launch.
func startupPipe() *os.File {
	if os.Getenv(startupEnv) != "3" {
		return nil
	}
	os.Unsetenv(startupEnv)
	syscall.CloseOnExec(3)
	return os.NewFile(3, "qe-startup")
}

func launchDetached(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()

	// A new session and exec's default /dev/null streams let the terminal
	// close without sending the editor a hangup or holding shell pipes open.
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), startupEnv+"=3")
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return err
	}
	defer cmd.Process.Release()

	// Wait only for the first frame or a startup error.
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
