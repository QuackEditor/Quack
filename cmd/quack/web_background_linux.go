package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func backgroundAddress(root string, x *installedExtension, id string) string {
	key := extbridge.Data([]string{root, x.ID, x.dir, x.grant(), id})
	return fmt.Sprintf("@quack-process-v1-%d-%x", os.Getuid(), sha256.Sum256(key))
}

func dialBackground(ctx context.Context, address string) (*net.UnixConn, error) {
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(ctx, "unix", address)
	if err != nil {
		return nil, err
	}
	c := conn.(*net.UnixConn)
	if !extbridge.SameUser(c) {
		c.Close()
		return nil, errors.New("Wrong user for background program")
	}
	return c, nil
}

func stopBackground(address string) {
	if address == "" {
		return
	}
	if c, err := dialBackground(context.Background(), address); err == nil {
		defer c.Close()
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err := c.Write([]byte("stop\n")); err == nil {
			// Wait for the worker to accept the stop before removing its state.
			var b [1]byte
			c.Read(b[:])
		}
	}
}

// Bind before launch. The listener is also the single-owner lock, including
// while quack-ext is compiling the adapter and the editor is restarting.
func (p *webProcess) background(root string, cfg extbridge.Background) error {
	if p.record != "" {
		if err := os.MkdirAll(filepath.Dir(p.record), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(p.record, nil, 0600); err != nil {
			return err
		}
	}
	c, err := dialBackground(p.ctx, p.address)
	if errors.Is(err, syscall.ECONNREFUSED) {
		l, e := net.ListenUnix("unix", &net.UnixAddr{Name: p.address, Net: "unix"})
		if e == nil {
			if err := p.ctx.Err(); err != nil {
				l.Close()
				return err
			}
			e = p.launchWorker(root, l, cfg)
			l.Close()
		}
		if e != nil && !errors.Is(e, syscall.EADDRINUSE) {
			return e
		}
		c, err = dialBackground(p.ctx, p.address)
	}
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(p.ctx, func() { c.Close() })
	defer stop()
	if _, err = c.Write([]byte("attach\n")); err != nil {
		return err
	}
	if p.attached != nil {
		close(p.attached)
	}
	if err := p.exchange(c, c, cfg.Command[0]); err != nil {
		return err
	}
	return fmt.Errorf("Background connection to %s closed", cfg.Command[0])
}

func (p *webProcess) launchWorker(root string, l *net.UnixListener, cfg extbridge.Background) error {
	helper, err := extensionHost(p.ctx)
	if err != nil {
		return err
	}
	fd, err := l.File()
	if err != nil {
		return err
	}
	defer fd.Close()
	cmd := exec.Command(helper.Path, "background")
	cmd.Env = toolpath.InheritedEnvironment()
	cmd.Dir = root
	cmd.ExtraFiles = []*os.File{fd}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	cmd.Stdin = bytes.NewReader(data)
	if err = cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// A separate read-only connection never takes over the WebView's client.
// On discovery only dial an existing worker. On launch wait for its listener.
func (a *app) watchStatus(ext *installedExtension, program string, p *webProcess) {
	items := map[string]extbridge.StatusItem{}
	for id, s := range ext.StatusBar {
		if s.Process == program {
			items[id] = s
		}
	}
	if len(items) == 0 {
		return
	}
	req := a.tool(ext, ext.Permissions.Processes[program][0], "process")
	if req.approved.Path == "" {
		return
	}
	address := a.workerAddress(ext, program)
	path := backgroundStatusPath(ext, address)
	x := &a.extensions
	if x.statusEvents == nil {
		x.statusEvents = make(chan statusChange, 32)
	}
	events := x.statusEvents
	f := a.newFeed(statusSource{ext, program})
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	var ready chan struct{}
	if p != nil {
		p.worker.StatusBar = items
		p.worker.StatusFile = path
		ready = make(chan struct{})
		p.attached = ready
	}
	x.webWorkers.Go(func() {
		if _, err := req.authorized(); err != nil {
			return
		}
		if ready != nil {
			select {
			case <-ctx.Done():
				return
			case <-ready:
			case <-p.ctx.Done():
			}
		}
		observeStatus(ctx, address, path, items, func(counts extbridge.StatusCounts) {
			select {
			case events <- statusChange{f, counts}:
				postWake()
			case <-ctx.Done():
			}
		})
	})
}

func backgroundStatusPath(ext *installedExtension, address string) string {
	base, err := localfile.StateHome()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "quack", "extensions", ext.ID, "status-"+sessionID(address)+".json")
}

const backgroundRecords = "worker-"

// Every project can have its own worker. An empty file named after the address
// lets a window of another project find it.
func backgroundRecord(ext *installedExtension, address string) string {
	base, err := localfile.StateHome()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "quack", "extensions", ext.ID, backgroundRecords+strings.TrimPrefix(address, "@"))
}

// The workers of an extension in all projects.
func recordedBackgrounds(ext *installedExtension) (list []string) {
	path := backgroundRecord(ext, "")
	if path == "" {
		return nil
	}
	files, _ := os.ReadDir(filepath.Dir(path))
	for _, f := range files {
		if name, ok := strings.CutPrefix(f.Name(), backgroundRecords); ok {
			list = append(list, "@"+name)
		}
	}
	return list
}

func observeStatus(ctx context.Context, address, path string, items map[string]extbridge.StatusItem, post func(extbridge.StatusCounts)) {
	if c, err := dialBackground(ctx, address); err == nil {
		defer c.Close()
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		if _, err := c.Write([]byte("watch\n")); err == nil {
			scan := bufio.NewScanner(c)
			for scan.Scan() {
				var counts extbridge.StatusCounts
				if json.Unmarshal(scan.Bytes(), &counts) != nil {
					break
				}
				post(counts)
			}
			if err := scan.Err(); err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "Background status watch:", err)
			}
		}
	}
	// A worker can finish its last task while the editor is closed.
	if ctx.Err() == nil {
		post(extbridge.ReadStatus(path, items).Counts())
	}
}
