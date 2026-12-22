package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func lockSession(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

func renameExclusive(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFile(from, to)
}

func regularSize(path string) int64 {
	s, err := os.Stat(path)
	if err != nil || !s.Mode().IsRegular() {
		return -1
	}
	return s.Size()
}

// Readers, including undo history, must not prevent atomic saves or renames.
func openWindows(path string, flags uint32) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
func openShared(path string) (*os.File, error) {
	return openWindows(path, windows.FILE_ATTRIBUTE_NORMAL)
}
func openCopySource(path string, dir bool) (*os.File, error) {
	f, err := openWindows(path, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info)
	if err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, os.ErrInvalid
	}
	return f, nil
}

func changeTime(_ string, info os.FileInfo) time.Time { return info.ModTime() }

func backgroundCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// On Windows an open destination can outlive a replace, just like the
// source handles retained in undo history. Use the modern rename flags for
// that case. The ordinary rename still works on older filesystems.
func replaceFile(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	from, e := windows.UTF16PtrFromString(src)
	if e != nil {
		return err
	}
	path, e := filepath.Abs(dst)
	if e != nil {
		return err
	}
	name, e := windows.UTF16FromString(path)
	if e != nil {
		return err
	}
	h, e := windows.CreateFile(from, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if e != nil {
		return err
	}
	defer windows.CloseHandle(h)
	type renameInfo struct {
		Flags uint32
		Root  windows.Handle
		Bytes uint32
		Name  [1]uint16
	}
	buf := make([]byte, int(unsafe.Sizeof(renameInfo{}))+2*len(name))
	r := (*renameInfo)(unsafe.Pointer(&buf[0]))
	r.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	r.Bytes = uint32(2 * (len(name) - 1))
	copy(unsafe.Slice(&r.Name[0], len(name)), name)
	if e = windows.SetFileInformationByHandle(h, windows.FileRenameInfoEx, &buf[0], uint32(len(buf))); e != nil {
		return err
	}
	return nil
}

func multipleLinks(f *os.File, _ os.FileInfo) (bool, error) {
	var st windows.ByHandleFileInformation
	err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &st)
	return st.NumberOfLinks > 1, err
}

func copyMetadata(_, stage *os.File, info os.FileInfo) error { return stage.Chmod(info.Mode()) }

// ReplaceFile preserves the destination ACL and named data streams.
func replaceDocument(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(from)), 0, 0, 0, 0)
	if ok == 0 {
		return err
	}
	return nil
}
