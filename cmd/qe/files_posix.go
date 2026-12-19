//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

func lockSession(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
func openShared(path string) (*os.File, error) { return os.Open(path) }
func openCopySource(src string, dir bool) (*os.File, error) {
	flags := unix.O_NOFOLLOW
	if dir {
		flags |= unix.O_DIRECTORY
	} else {
		flags |= unix.O_NONBLOCK
	}
	return os.OpenFile(src, os.O_RDONLY|flags, 0)
}
func regularSize(path string) int64 {
	var s unix.Stat_t
	if unix.Stat(path, &s) != nil || s.Mode&unix.S_IFMT != unix.S_IFREG {
		return -1
	}
	return s.Size
}
func backgroundCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
func replaceFile(src, dst string) error { return os.Rename(src, dst) }
