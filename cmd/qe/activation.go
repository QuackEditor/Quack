package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

type projectInUse string

func (projectInUse) Error() string { return "this folder is already open in QuEdit" }

// Windows locks byte zero. The rest of the lock file is readable by
// another launcher while the editor retains exclusive session ownership.
func windowOwner(lock *os.File) projectInUse {
	var path [108]byte
	n, _ := lock.ReadAt(path[:], 1)
	return projectInUse(path[:n])
}

func (owner projectInUse) raise(ctx context.Context) bool {
	if owner == "" {
		return false
	}
	path := string(owner)
	pid, err := strconv.Atoi(filepath.Base(path))
	if err != nil || pid <= 0 {
		return false
	}
	allowForeground(pid)
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	var ack [1]byte
	_, err = conn.Read(ack[:])
	return err == nil && ack[0] == 1
}

func (s *session) listenForRaise(post func() bool) (func(), error) {
	// Keep the socket private and short even with a long state directory.
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "qe-window-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	if err = s.lock.Truncate(1); err == nil {
		_, err = s.lock.WriteAt([]byte(path), 1)
	}
	if err != nil {
		listener.Close()
		os.Remove(dir)
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if post() {
				conn.Write([]byte{1})
			}
			conn.Close()
		}
	}()
	return func() {
		s.lock.Truncate(1)
		listener.Close()
		<-done // No SDL events may be posted after window teardown.
		os.Remove(dir)
	}, nil
}
