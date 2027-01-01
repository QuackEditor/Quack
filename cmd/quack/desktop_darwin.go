package main

/*
#include <stdbool.h>
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
char *pickProjectPath(bool workspace);
int trashPath(const char *path);
*/
import "C"

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"
)

func openWithSystem(path string) error { return exec.Command("/usr/bin/open", path).Run() }
func systemTrash(path string) error {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	if C.trashPath(p) == 0 {
		return os.ErrPermission
	}
	return nil
}
func rgPath() string {
	exe, err := os.Executable()
	if err == nil {
		bundled := filepath.Join(filepath.Dir(exe), "rg")
		if info, err := os.Stat(bundled); err == nil && info.Mode().IsRegular() {
			return bundled
		}
	}
	return "rg"
}

// AppKit runs its modal event loop on Quack's locked main thread.
func (w *window) pickProjectPath(_ context.Context, workspace bool) (string, error) {
	p := C.pickProjectPath(C.bool(workspace))
	if p == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}
