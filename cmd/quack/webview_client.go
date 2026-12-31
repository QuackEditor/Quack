package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
	"github.com/QuackEditor/Quack/internal/webframe"
)

var webHelper = sync.OnceValue(func() string {
	path, _ := siblingHelper("quack-ext")
	return path
})

func webFontPath(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	abs, _ := filepath.Abs(path)
	return abs
}

func (c *webClient) run() error {
	helper := webHelper()
	if helper == "" {
		return errors.New("WebViews require quack-ext")
	}
	cmd := backgroundCommand(c.ctx, helper, "webview")
	cmd.Env = toolpath.InheritedEnvironment()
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
	missing := make(chan rune, webframe.MaxFallbacks)
	go func() {
		// Native platforms have a fixed fallback list. Fontconfig chooses
		// one file on a miss, just as it does for the editor.
		f := webframe.Fallback{Emoji: emojiPath(), Paths: nativeFallbackPaths()}
		f.Resolve = f.Paths == nil
		if _, err := fmt.Fprintf(in, "0 fallback %s\n", extbridge.Data(f)); err != nil {
			return
		}
		if f.Resolve {
			go c.resolveWebFonts(missing, done)
		}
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
		line := scan.Text()
		if raw, ok := strings.CutPrefix(line, "missing "); ok {
			if n, err := strconv.ParseInt(raw, 10, 32); err == nil && utf8.ValidRune(rune(n)) {
				select {
				case missing <- rune(n):
				default:
				}
			}
			continue
		}
		if !c.post(webEvent{line: line, pixels: pixels}) {
			return c.ctx.Err()
		}
	}
	return scan.Err()
}

// Keep Fontconfig off both the UI thread and the renderer pipe. Treat the
// renderer as untrusted. Only a Unicode scalar can reach the editor's
// resolver, once per block with the same limit as native text fallback.
func (c *webClient) resolveWebFonts(missing <-chan rune, done <-chan struct{}) {
	tried := make(map[rune]bool)
	for len(tried) < webframe.MaxFallbacks {
		select {
		case <-done:
			return
		case ch := <-missing:
			if tried[ch>>8] {
				continue
			}
			tried[ch>>8] = true
			if path := fallbackPath(ch); path != "" {
				select {
				case <-done:
					return
				case c.out <- "0 glyph " + string(extbridge.Data(path)):
				}
			}
		}
	}
}
