package main

/*
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
int trashPath(const char *path);
*/
import "C"

import (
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
