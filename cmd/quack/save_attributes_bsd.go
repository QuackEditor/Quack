//go:build freebsd || netbsd

package main

import "golang.org/x/sys/unix"

// BSD lists length-prefixed names separately for each namespace.
func copyAttributes(from, to int) error {
	const ns = unix.EXTATTR_NAMESPACE_USER
	n, err := unix.FlistxattrNS(from, ns, nil)
	// NetBSD distinguishes EOPNOTSUPP from ENOTSUP on filesystems
	// without extended attributes. Only ignore it on the initial probe.
	if err == unix.ENOTSUP || err == unix.EOPNOTSUPP {
		return nil
	}
	if err != nil || n == 0 {
		return err
	}
	names := make([]byte, n)
	n, err = unix.FlistxattrNS(from, ns, names)
	if err != nil {
		return err
	}
	for names = names[:n]; len(names) > 0; {
		count := int(names[0])
		if count >= len(names) {
			return unix.ERANGE
		}
		key := "user." + string(names[1:count+1])
		names = names[count+1:]
		size, err := unix.Fgetxattr(from, key, nil)
		if err != nil {
			return err
		}
		buf := make([]byte, size)
		size, err = unix.Fgetxattr(from, key, buf)
		if err != nil {
			return err
		}
		if err = unix.Fsetxattr(to, key, buf[:size], 0); err != nil {
			return err
		}
	}
	return nil
}
