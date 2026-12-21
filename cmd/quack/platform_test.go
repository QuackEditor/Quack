package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// PATH stubs for gio and xdg-open cannot intercept the native desktop APIs.
func requireXDG(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("requires XDG desktop helpers")
	}
}

func TestNativeFileOperations(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	session, err := openSession(dir)
	must(t, err)
	defer session.close()
	if other, err := openSession(dir); err == nil {
		other.close()
		t.Fatal("duplicate session lock")
	}

	path := filepath.Join(dir, "test file.txt")
	copyPath := filepath.Join(dir, "second.txt")
	must(t, os.WriteFile(path, []byte("before"), 0600))
	reader, err := openShared(path)
	must(t, err)
	defer reader.Close()
	must(t, copyEntry(path, copyPath))
	if renameExclusive(copyPath, path) == nil {
		t.Fatal("rename clobbered an existing file")
	}
	must(t, atomicWrite(path, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, "after")
		return err
	}, nil))
	old, err := io.ReadAll(reader)
	must(t, err)
	saved, err := os.ReadFile(path)
	must(t, err)
	duplicate, err := os.ReadFile(copyPath)
	must(t, err)
	if string(saved) != "after" || string(old) != "before" || string(duplicate) != "before" {
		t.Fatalf("disk %q, open snapshot %q, duplicate %q", saved, old, duplicate)
	}
}
