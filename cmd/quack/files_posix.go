//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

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

// Unlike the modification time, tools that copy files cannot preserve this.
func changeTime(path string, info os.FileInfo) time.Time {
	var s unix.Stat_t
	if unix.Stat(path, &s) != nil {
		return info.ModTime()
	}
	return time.Unix(s.Ctim.Unix())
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

func multipleLinks(_ *os.File, info os.FileInfo) (bool, error) {
	return info.Sys().(*syscall.Stat_t).Nlink > 1, nil
}

func copyMetadata(old, stage *os.File, info os.FileInfo) error {
	tmp, err := stage.Stat()
	if err != nil {
		return err
	}
	from, to := info.Sys().(*syscall.Stat_t), tmp.Sys().(*syscall.Stat_t)
	if from.Uid != to.Uid || from.Gid != to.Gid {
		if err = stage.Chown(int(from.Uid), int(from.Gid)); err != nil {
			return err
		}
	}
	if err = stage.Chmod(info.Mode()); err != nil {
		return err
	}
	return copyAttributes(int(old.Fd()), int(stage.Fd()))
}
func replaceDocument(src, dst string) error { return replaceFile(src, dst) }
