//go:build unix

package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestExtensionPipes(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.ts", extbridge.ManifestName} {
		must(t, syscall.Mkfifo(filepath.Join(dir, name), 0600))
	}
	done := make(chan error, 1)
	go func() {
		_, err := sourceKey(dir)
		if err == nil {
			if _, err := extbridge.ReadManifest(dir); err == nil {
				t.Error("accepted a pipe as the manifest")
			}
			if _, err := compile(dir, "main.ts"); err == nil {
				t.Error("accepted a pipe as source")
			}
		}
		done <- err
	}()
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("reading an extension waited for a pipe writer")
	}
}
