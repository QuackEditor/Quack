package webframe

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const frameHandle = "QUACK_WEBVIEW_HANDLE"

// Create passes an unnamed, paging-file-backed section only to this child.
// The handle value identifies the inherited section in the child process.
func Create(cmd *exec.Cmd) ([]byte, func(), error) {
	sa := windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateFileMapping(windows.InvalidHandle, &sa, windows.PAGE_READWRITE, 0, size, nil)
	if err != nil {
		return nil, nil, err
	}
	pixels, unmap, err := mapFrames(h, windows.FILE_MAP_READ)
	if err != nil {
		windows.CloseHandle(h)
		return nil, nil, err
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	attr := cmd.SysProcAttr
	attr.AdditionalInheritedHandles = append(attr.AdditionalInheritedHandles, syscall.Handle(h))
	cmd.Env = append(cmd.Environ(), frameHandle+"="+strconv.FormatUint(uint64(h), 10))
	return pixels, func() { unmap(); windows.CloseHandle(h) }, nil
}

// Open maps the handle inherited from the editor.
func Open() ([]byte, func(), error) {
	raw, err := strconv.ParseUint(os.Getenv(frameHandle), 10, strconv.IntSize)
	if err != nil {
		return nil, nil, err
	}
	h := windows.Handle(raw)
	defer windows.CloseHandle(h)
	return mapFrames(h, windows.FILE_MAP_WRITE)
}

func mapFrames(h windows.Handle, access uint32) ([]byte, func(), error) {
	addr, err := windows.MapViewOfFile(h, access, 0, 0, size)
	if err != nil {
		return nil, nil, err
	}
	pixels := unsafe.Slice((*byte)(unsafe.Pointer(addr)), size)
	return pixels, func() { windows.UnmapViewOfFile(addr) }, nil
}
