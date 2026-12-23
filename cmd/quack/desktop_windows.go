package main

/*
#cgo LDFLAGS: -lshell32 -lole32 -luuid
#include <stdint.h>
int pickFolder(void *window, uint16_t **result);
void freeFolder(uint16_t *path);
int recycleFile(uint16_t *path);
*/
import "C"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows does not support Cmd.ExtraFiles. Only editor-launched windows
// use stdout to report their first frame or a startup failure.
func attachStartupPipe(cmd *exec.Cmd, w *os.File) {
	cmd.Env = append(os.Environ(), startupEnv+"=1")
	cmd.Stdout = w
}

// Windows cannot replace a running process.
func replaceProcess(exe string, args []string) error {
	return launchProgram(context.Background(), exe, args)
}

func startupPipe() *os.File {
	if os.Getenv(startupEnv) != "1" {
		return nil
	}
	os.Unsetenv(startupEnv)
	return os.Stdout
}

func rgPath() string {
	if exe, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(exe), "rg.exe")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return "rg"
}
func openWithSystem(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
}
func systemTrash(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if C.recycleFile((*C.uint16_t)(unsafe.Pointer(p))) == 0 {
		return os.ErrPermission
	}
	return nil
}

func (w *window) pickFolder(context.Context) (string, error) {
	var p *C.uint16_t
	if C.pickFolder(unsafe.Pointer(w.handle), &p) == 0 {
		return "", errors.New("Could not open the Windows folder picker")
	}
	if p == nil {
		return "", nil
	}
	defer C.freeFolder(p)
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(p))), nil
}
