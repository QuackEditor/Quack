package extbridge

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// Abstract Unix sockets leave no stale path on exit. They have no filesystem
// permissions, so both sides must check the peer before exchanging any data.
func SameUser(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) {
		u, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		ok = e == nil && int(u.Uid) == os.Getuid()
	})
	return err == nil && ok
}
