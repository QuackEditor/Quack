package localfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadIn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "text"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadIn(dir, "text", 5); err != nil || string(b) != "hello" {
		t.Fatal(b, err)
	}
	if b, err := ReadIn(dir, "text", 4); err != ErrTooLarge || b != nil {
		t.Fatal(b, err)
	}
	if _, err := ReadIn(dir, ".", 5); err != ErrNotFile {
		t.Fatal(err)
	}
	if _, err := ReadIn(dir, "../text", 5); err == nil {
		t.Fatal("escaped root")
	}
}
