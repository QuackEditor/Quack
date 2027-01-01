package main

import (
	"encoding/gob"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

// Only an explicit editor restart gets a handoff window. If the editor
// crashes or a restart fails, the normal cleanup path reaps all PTYs.
func reconnect(out *gob.Encoder) (*net.UnixConn, *gob.Decoder, *gob.Encoder, error) {
	base := "/tmp"
	if runtime.GOOS == "windows" {
		home, err := os.UserCacheDir()
		if err != nil {
			return nil, nil, nil, err
		}
		base = home
	}
	dir, err := os.MkdirTemp(base, "quack-term-")
	if err != nil {
		return nil, nil, nil, err
	}
	defer os.Remove(dir)
	name := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: name, Net: "unix"})
	if err != nil {
		return nil, nil, nil, err
	}
	defer l.Close()
	if err = out.Encode(tb.Frame{Reconnect: name}); err != nil {
		return nil, nil, nil, err
	}
	l.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := l.AcceptUnix()
	if err != nil {
		return nil, nil, nil, err
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	in, next := gob.NewDecoder(c), gob.NewEncoder(c)
	var version int
	if in.Decode(&version) != nil || version != tb.Version || next.Encode(tb.Version) != nil {
		c.Close()
		return nil, nil, nil, net.ErrClosed
	}
	c.SetDeadline(time.Time{})
	return c, in, next, nil
}
