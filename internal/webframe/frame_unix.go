//go:build unix

package webframe

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

// Create attaches the frame file as descriptor 3 on the renderer command.
func Create(cmd *exec.Cmd) ([]byte, func(), error) {
	f, err := frameFile()
	if err != nil {
		return nil, nil, err
	}
	pixels, err := unix.Mmap(int(f.Fd()), 0, size, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	cmd.ExtraFiles = []*os.File{f}
	return pixels, func() { unix.Munmap(pixels); f.Close() }, nil
}

// Open maps the descriptor inherited from the editor.
func Open() ([]byte, func(), error) {
	f := os.NewFile(3, "webview")
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != size {
		return nil, nil, os.ErrInvalid
	}
	pixels, err := unix.Mmap(3, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	return pixels, func() { unix.Munmap(pixels) }, nil
}
