package remotehost

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the native file stream without requiring an SSH client or server.
func TestFilesPinsRoot(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, root := range []string{first, second} {
		if err := enc.Encode(fileRequest{Root: filepath.ToSlash(root), Op: "newFile", Name: "note"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Files(&in, &out); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("expected stream to reject a root change, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(first, "note")); err != nil {
		t.Fatal("first request failed", err)
	}
	if _, err := os.Lstat(filepath.Join(second, "note")); !os.IsNotExist(err) {
		t.Fatal("second request reached a different root", err)
	}
}

func TestFilesInterruptedUpload(t *testing.T) {
	for _, op := range []string{"save", "newContent"} {
		t.Run(op, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "note")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			q := fileRequest{Root: filepath.ToSlash(root), Op: op, Name: "note", Rev: metadataFor(info).Rev, Size: 100}
			if op == "newContent" {
				q.Name, q.Rev = "copy", ""
			}
			var in, out bytes.Buffer
			if err := json.NewEncoder(&in).Encode(q); err != nil {
				t.Fatal(err)
			}
			in.WriteString("partial")
			if err := Files(&in, &out); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("expected interrupted upload, got %v", err)
			}
			var ready metadata
			if err := json.Unmarshal(out.Bytes(), &ready); err != nil || ready.Error != "" {
				t.Fatal("expected only the initial upload acknowledgement", err, ready.Error)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 {
				t.Fatal("partial upload left files behind", entries, err)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
				t.Fatal("partial upload replaced original", err)
			}
		})
	}
}
