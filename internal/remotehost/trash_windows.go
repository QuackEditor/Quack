package remotehost

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The SSH helper is cross-built without cgo. Follow the same IFileOperation
// sequence as cmd/quack/trash_windows.c, on the user's own Windows host.
func reviewTrash(path string, info os.FileInfo) (string, func() error, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", nil, err
	}
	var volume [windows.MAX_PATH + 1]uint16
	if windows.GetVolumePathName(name, &volume[0], uint32(len(volume))) != nil || windows.GetDriveType(&volume[0]) != windows.DRIVE_FIXED {
		return "", nil, errors.New("Recycle Bin requires a local fixed drive")
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", nil, err
	}
	defer windows.CloseHandle(h)
	var data windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &data); err != nil {
		return "", nil, err
	}
	if data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.IsDir() != (data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) {
		return "", nil, os.ErrInvalid
	}
	id := fmt.Sprintf("%d:%d:%d", data.VolumeSerialNumber, data.FileIndexHigh, data.FileIndexLow)
	return id, func() error { return recycleItem(name) }, nil
}

type fileOperationTable struct {
	queryInterface, addRef, release                                            uintptr
	advise, unadvise, setOperationFlags                                        uintptr
	setProgressMessage, setProgressDialog, setProperties, setOwnerWindow       uintptr
	applyPropertiesToItem, applyPropertiesToItems, renameItem, renameItems     uintptr
	moveItem, moveItems, copyItem, copyItems, deleteItem, deleteItems, newItem uintptr
	performOperations, getAnyOperationsAborted                                 uintptr
}

func recycleItem(name *uint16) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return err
	}
	defer windows.CoUninitialize()
	cls, err := windows.GUIDFromString("{3ad05575-8857-4850-9277-11b85bdb8e09}")
	if err != nil {
		return err
	}
	iid, err := windows.GUIDFromString("{947aab5f-0a5c-4c13-b4d6-4bf7836fc9f8}")
	if err != nil {
		return err
	}
	shellItem, err := windows.GUIDFromString("{43826d1e-e718-42ee-bc55-a1e261c37bfe}")
	if err != nil {
		return err
	}
	failed := errors.New("Could not recycle the remote item")
	create := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	var op *struct{ vt *fileOperationTable }
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&op)))
	if int32(hr) < 0 || op == nil {
		return failed
	}
	defer syscall.SyscallN(op.vt.release, uintptr(unsafe.Pointer(op)))
	const recycleOnDelete = 0x80000
	const noUI = 0x614
	hr, _, _ = syscall.SyscallN(op.vt.setOperationFlags, uintptr(unsafe.Pointer(op)), recycleOnDelete|noUI)
	if int32(hr) < 0 {
		return failed
	}
	var item *struct{ vt *[3]uintptr }
	parse := windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")
	hr, _, _ = parse.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&shellItem)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return failed
	}
	defer syscall.SyscallN(item.vt[2], uintptr(unsafe.Pointer(item)))
	hr, _, _ = syscall.SyscallN(op.vt.deleteItem, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(item)), 0)
	if int32(hr) < 0 {
		return failed
	}
	hr, _, _ = syscall.SyscallN(op.vt.performOperations, uintptr(unsafe.Pointer(op)))
	if int32(hr) < 0 {
		return failed
	}
	aborted := int32(1)
	hr, _, _ = syscall.SyscallN(op.vt.getAnyOperationsAborted, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&aborted)))
	if int32(hr) < 0 || aborted != 0 {
		return failed
	}
	return nil
}
