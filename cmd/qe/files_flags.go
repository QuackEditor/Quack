//go:build netbsd || openbsd

package main

import "golang.org/x/sys/unix"

func checkMoveFlags(s unix.Stat_t) error {
	if s.Flags != 0 {
		return unix.EPERM
	}
	return nil
}
