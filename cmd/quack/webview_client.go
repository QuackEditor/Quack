package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/QuackEditor/Quack/internal/webframe"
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
	cmd := backgroundCommand(c.ctx, helper, "webview")
	cmd.Dir = filepath.VolumeName(helper) + string(os.PathSeparator)
	cmd.Stderr = os.Stderr
	pixels, release, err := webframe.Create(cmd)
	if err != nil {
		return err
	}
	// Only the UI cancels this client. Its last texture upload must precede unmap,
	// including on helper crashes with pending frame notifications.
	defer func() { <-c.ctx.Done(); release() }()
	if err = c.host(cmd, pixels); err != nil {
		c.post(webEvent{err: err})
	}
	return nil
}

func (c *webClient) host(cmd *exec.Cmd, pixels []byte) error {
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
