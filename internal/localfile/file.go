// Package localfile shares filesystem operations between Quack and its helpers.
package localfile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrNotFile  = errors.New("not a regular file")
	ErrTooLarge = errors.New("file too large")
)

// ReadIn confines all lookups, including symlinks, to dir.
func ReadIn(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return Read(root, name, limit)
}

// Read a regular file under root. Pass nil only for trusted local paths.
func Read(root *os.Root, name string, limit int64) ([]byte, error) {
	stat, open := os.Stat, os.Open
	if root != nil {
		stat, open = root.Stat, root.Open
	}
	// Check before opening, since a named pipe can block on open.
	info, err := stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotFile
	}
	if info.Size() > limit {
		return nil, ErrTooLarge
	}
	f, err := open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Leave room for ReadFrom's final EOF probe, and bound growth after Stat.
	var b bytes.Buffer
	b.Grow(int(info.Size()) + bytes.MinRead)
	n, err := b.ReadFrom(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if n > limit {
		return nil, ErrTooLarge
	}
	return b.Bytes(), nil
}

func StateHome() (string, error) {
	if base := os.Getenv("XDG_STATE_HOME"); base != "" {
		return base, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state"), nil
}
