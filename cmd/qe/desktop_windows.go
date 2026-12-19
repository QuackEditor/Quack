package main

/*
#cgo LDFLAGS: -lshell32 -lole32 -luuid
#include <stdint.h>
int recycleFile(uint16_t *path);
*/
import "C"

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows GUI executables already return control to the invoking shell.
const startupOK = "ready"

func startupPipe() *os.File              { return nil }
func launchDetached(args []string) error { return os.ErrInvalid }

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
