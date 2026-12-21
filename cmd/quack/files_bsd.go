//go:build darwin || freebsd

package main

/*
#include <stdlib.h>
#include <stdio.h>
#include <fcntl.h>
static int move_new(const char *from, const char *to) {
#ifdef __APPLE__
 return renamex_np(from, to, RENAME_EXCL);
#else
 return renameat2(AT_FDCWD, from, AT_FDCWD, to, AT_RENAME_NOREPLACE);
#endif
}
*/
import "C"

import "unsafe"

func renameExclusive(src, dst string) error {
	a, b := C.CString(src), C.CString(dst)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	if result, err := C.move_new(a, b); result != 0 {
		return err
	}
	return nil
}
