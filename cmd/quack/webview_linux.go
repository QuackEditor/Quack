package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Pinned to nimbra-mail/desktop's linux/wpe.lock. Only unpack an exact match.
const wpeVersion = "2.54.5-2"
const webLibrary = "lib/libWPEWebKit-2.0.so.1"

type webArchive struct {
	arch   string
	size   int64
	digest string
}

var webBuild = map[string]webArchive{
	"amd64": {"x86_64", 45424808, "75d8cfca01870a7cb15a654be16e66ab62735527fdf4c8ad04f29a978d75f4d9"},
	"arm64": {"aarch64", 41979808, "7dcd9fa39459e5c1e1fc75f467767fb49543537c2499f084a1334e13eb462606"},
}[runtime.GOARCH]

// Standalone editor builds without the Linux helper omit the commands.
// Resolve the sibling once, on command discovery rather than app startup.
var webHelper = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "quack-webview")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return ""
	}
	return path
})

func webDownloadSize() int64 {
	if webHelper() == "" {
		return 0
	}
	return webBuild.size
}

func (b webArchive) verify(dst io.Writer, src io.Reader) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(src, b.size+1))
	if err != nil {
		return err
	}
	if n != b.size || fmt.Sprintf("%x", hash.Sum(nil)) != b.digest {
		return errors.New("WPE download failed verification")
	}
	return nil
}

func webInstalled(root string) bool {
	s, err := os.Stat(filepath.Join(root, webLibrary))
	return err == nil && s.Mode().IsRegular()
}

type webProgress struct {
	client *webClient
	bytes  int64
}

func (p *webProgress) Write(data []byte) (int, error) {
	old := p.bytes
	p.bytes += int64(len(data))
	if old>>20 != p.bytes>>20 {
		p.client.post(webEvent{line: fmt.Sprintf("progress %d", p.bytes)})
	}
	return len(data), nil
}

func (c *webClient) install(root string) error {
	parent := filepath.Dir(root)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".wpe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Minute)
	defer cancel()
	url := fmt.Sprintf("https://github.com/nimbra-mail/desktop/releases/download/wpe-%s/wpewebkit-%s-linux-%s.tar.xz", wpeVersion, wpeVersion, webBuild.arch)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("WPE download returned %s", res.Status)
	}
	archive := filepath.Join(tmp, "wpe.tar.xz")
	f, err := os.Create(archive)
	if err != nil {
		return err
	}
	err = webBuild.verify(io.MultiWriter(f, &webProgress{client: c}), res.Body)
	closed := f.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	c.post(webEvent{line: "unpack"})
	stage := filepath.Join(tmp, "runtime")
	if err = os.Mkdir(stage, 0700); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/tar", "-xJf", archive, "-C", stage, "--no-same-owner", "--no-same-permissions")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Extract WPE (tar and xz required): %w %s", err, out)
	}
	if !webInstalled(stage) {
		return errors.New("WPE library missing from runtime")
	}
	// Two windows may finish simultaneously. Both can use the winning install.
	if err = os.Rename(stage, root); err != nil && !webInstalled(root) {
		return err
	}
	return nil
}

func (c *webClient) run(download bool) error {
	helper := webHelper()
	if helper == "" || webBuild.size == 0 {
		return errors.New("WebView runtime unavailable")
	}
	data, err := desktopData()
	if err != nil {
		return err
	}
	root := filepath.Join(data, "quack", "runtimes", "wpe-"+wpeVersion, "linux-"+runtime.GOARCH)
	if !webInstalled(root) {
		if !download {
			c.post(webEvent{line: "offer"})
			return nil
		}
		if err = c.install(root); err != nil {
			return err
		}
	}
	c.post(webEvent{line: "starting"})
	fd, err := unix.MemfdCreate("quack-webview", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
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
	if err = c.host(helper, root, file, pixels); err != nil {
		c.post(webEvent{err: err})
	}
	return nil
}

func (c *webClient) host(helper, root string, file *os.File, pixels []byte) error {
	cmd := exec.CommandContext(c.ctx, helper, filepath.Join(root, webLibrary))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "WPE_PLATFORM=headless")
	cmd.ExtraFiles = []*os.File{file}
	programGroup(cmd)
	cmd.Cancel = func() error { stopProgram(cmd, true); return nil }
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	// Keep the terminal diagnostics and a bounded prefix for desktop launches.
	// A WebKit subprocess can inherit the pipe and outlive the helper.
	var stderr programOutput
	cmd.Stderr = io.MultiWriter(&stderr, os.Stderr)
	cmd.WaitDelay = time.Second
	if err = cmd.Start(); err != nil {
		return err
	}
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
			break
		}
	}
	if scan.Err() != nil {
		stopProgram(cmd, true)
	}
	err = cmd.Wait()
	stopLeftovers(cmd)
	if err != nil {
		// WebKit's subsequent credentials error alone has other causes.
		log := string(stderr.text)
		if strings.Contains(log, "bwrap: loopback: Failed RTM_NEWADDR:") ||
			strings.Contains(log, "bwrap: Creating new namespace failed:") {
			return errWebSandbox
		}
		return fmt.Errorf("WebView stopped (%v). Check terminal output", err)
	}
	return errors.New("WebView helper disconnected")
}
