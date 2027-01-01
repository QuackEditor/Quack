//go:build !darwin

package toolpath

import "path/filepath"

func Canonical(path string) (string, error) { return filepath.EvalSymlinks(path) }
