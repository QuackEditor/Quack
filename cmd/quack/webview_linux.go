package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/unix"
)

var webHelper = sync.OnceValue(func() string {
	path, _ := siblingHelper("quack-ext")
	return path
})

func (c *webClient) run() error {
	helper := webHelper()
	if helper == "" {
		return errors.New("WebViews require quack-ext")
	}
	fd, err := unix.MemfdCreate("quack-ext-webview", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), "webview")
	defer file.Close()
	if err = file.Truncate(2 * webCapacity); err != nil {
		return err
	}
	if _, err = unix.FcntlInt(file.Fd(), unix.F_ADD_SEALS, unix.F_SEAL_SHRINK|unix.F_SEAL_GROW); err != nil {
		return err
	}
	pixels, err := unix.Mmap(fd, 0, 2*webCapacity, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	// Only the UI cancels this client. Its last texture upload must precede unmap,
	// including on helper crashes with pending frame notifications.
	defer func() { <-c.ctx.Done(); unix.Munmap(pixels) }()
	if err = c.host(helper, file, pixels); err != nil {
		c.post(webEvent{err: err})
	}
	return nil
}

func (c *webClient) host(helper string, file *os.File, pixels []byte) error {
	cmd := exec.CommandContext(c.ctx, helper, "webview")
	cmd.Dir = "/"
	cmd.ExtraFiles = []*os.File{file}
	cmd.Stderr = os.Stderr
	err := runWebCommand(c.ctx, cmd, func(in io.Writer, out io.Reader) error {
		return c.exchange(in, out, pixels)
	})
	if err != nil {
		return fmt.Errorf("WebView stopped (%v). Check terminal output", err)
	}
	return errors.New("WebView helper disconnected")
}

func (c *webClient) exchange(in io.Writer, out io.Reader, pixels []byte) error {
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case line := <-c.out:
				if _, err := io.WriteString(in, line+"\n"); err != nil {
					return
				}
			}
		}
	}()
	scan := bufio.NewScanner(out)
	scan.Buffer(nil, 2<<20)
	for scan.Scan() {
		if !c.post(webEvent{line: scan.Text(), pixels: pixels}) {
			return c.ctx.Err()
		}
	}
	return scan.Err()
}
