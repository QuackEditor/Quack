package localfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadIn(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "text"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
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
	for _, path := range []string{"../text", filepath.Join(base, "text")} {
		if b, err := ReadIn(dir, path, 5); err == nil || b != nil {
			t.Errorf("expected no data for %q", path)
		}
	}
	t.Run("symlinks", func(t *testing.T) {
		if err := os.Symlink("text", filepath.Join(dir, "inside")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if b, err := ReadIn(dir, "inside", 5); err != nil || string(b) != "hello" {
			t.Fatalf("local link: %q, %v", b, err)
		}
		if err := os.Symlink("..", filepath.Join(dir, "outside")); err != nil {
			t.Fatal(err)
		}
		if b, err := ReadIn(dir, filepath.Join("outside", "text"), 5); err == nil || b != nil {
			t.Fatal("returned data through an outside directory")
		}
	})
}
