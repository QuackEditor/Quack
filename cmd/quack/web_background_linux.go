package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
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
		c.SetWriteDeadline(time.Now().Add(time.Second))
		c.Write([]byte("stop\n"))
	}
}

// Bind before launch. The listener is also the single-owner lock, including
// while quack-ext is compiling the adapter and the editor is restarting.
func (p *webProcess) background(root string, cfg extbridge.Background) error {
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
