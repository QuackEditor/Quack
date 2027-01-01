//go:build !windows

package remotehost

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

// Bind the review to the same item even when a Timeline capture updates
// access time. Never use a project-supplied executable for system Trash.
func reviewTrash(path string, info os.FileInfo) (string, func() error, error) {
	programs := []string{"/usr/bin/gio", "/usr/local/bin/gio"}
	if runtime.GOOS == "darwin" {
		programs = []string{"/usr/bin/trash"}
	}
	for _, program := range programs {
		if f, e := os.Stat(program); e != nil || !f.Mode().IsRegular() {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return "", nil, os.ErrInvalid
		}
		return fmt.Sprintf("%s:%d:%d", program, stat.Dev, stat.Ino), func() error {
			args := []string{path}
			if filepath.Base(program) == "gio" {
				args = []string{"trash", "--", path}
			}
			if err := exec.Command(program, args...).Run(); err != nil {
				return errors.New("Could not move the item to the remote Trash")
			}
			return nil
		}, nil
	}
	return "", nil, errors.New("No supported system Trash on this host")
}
