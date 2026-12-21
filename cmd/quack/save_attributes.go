//go:build linux || darwin

package main

import (
	"bytes"
	"fmt"
	"slices"

	"golang.org/x/sys/unix"
)

func copyAttributes(from, to int) error {
	n, err := unix.Flistxattr(from, nil)
	if err == unix.ENOTSUP {
		return nil
	}
	if err != nil {
		return err
	}
	names := make([]byte, n+1)
	n, err = unix.Flistxattr(from, names)
	if err != nil {
		return err
	}
	keys := bytes.Split(names[:n], []byte{0})
	// A temporary file can inherit an ACL that the original never had.
	const acl = "system.posix_acl_access"
	if !slices.ContainsFunc(keys, func(key []byte) bool { return string(key) == acl }) {
		if _, e := unix.Fgetxattr(to, acl, nil); e == nil {
			if err = unix.Fremovexattr(to, acl); err != nil {
				return err
			}
		}
	}
	for _, key := range keys {
		if len(key) == 0 {
			continue
		}
		name := string(key)
		size, err := unix.Fgetxattr(from, name, nil)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		buf := make([]byte, size)
		size, err = unix.Fgetxattr(from, name, buf)
		if err != nil || size > len(buf) {
			return fmt.Errorf("attribute changed: %s", name)
		}
		// Inherited labels may already match and be read-only.
		other := make([]byte, size+1)
		if n, e := unix.Fgetxattr(to, name, other); e == nil && n == size && bytes.Equal(other[:n], buf[:size]) {
			continue
		}
		if err = unix.Fsetxattr(to, name, buf[:size], 0); err != nil {
			return fmt.Errorf("preserve %s: %w", name, err)
		}
	}
	return nil
}
