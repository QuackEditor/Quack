//go:build bsdrename

package main

import "golang.org/x/sys/unix"

// Linux can exercise the fallback under -tags bsdrename, except BSD file flags.
func checkMoveFlags(unix.Stat_t) error { return nil }
