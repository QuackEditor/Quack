//go:build unix && !linux

package webframe

import "os"

// Unlink before writing any pixels. The backing store disappears with
// the last mapping, including when either process exits unexpectedly.
func frameFile() (*os.File, error) {
	f, err := os.CreateTemp("", "quack-webview-*")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(f.Name()); err == nil {
		err = f.Truncate(size)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
