package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// A quiet interval can skip the periodic Git processes. Use inotify only
// as a dirty bit: any event (including overflow) requires a fresh scan.
// Saves, refocus and explicit requests always go straight to Git.
type gitWatch struct {
	mu     sync.Mutex
	closed bool
	fd     int
	until  time.Time
}

func newGitWatch() *gitWatch { return &gitWatch{fd: -1} }

func (w *gitWatch) quiet(now time.Time) bool {
	if w == nil || w.fd < 0 || !now.Before(w.until) {
		return false
	}
	var event [512]byte
	_, err := unix.Read(w.fd, event[:])
	return err == unix.EAGAIN
}

func (w *gitWatch) close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.fd >= 0 {
		unix.Close(w.fd)
		w.fd = -1
	}
}

// Arm before reading status so changes during that read are never lost.
// Only the worker walks directories. The UI can close the project while
// the worker is setting up, and reads the watch only after the result.
func (w *gitWatch) arm(ctx context.Context, root, prefix string) {
	w.mu.Lock()
	old := w.fd
	w.fd = -1
	w.mu.Unlock()
	if old >= 0 {
		unix.Close(old)
	} else if time.Now().Before(w.until) {
		return
	}
	fd := watchCheckout(ctx, root, prefix)
	w.mu.Lock()
	defer w.mu.Unlock()
	// Periodically check inputs outside the worktree, e.g. global excludes.
	// Back off on unsupported or oversized trees as well.
	w.until = time.Now().Add(time.Minute)
	if fd < 0 {
		return
	}
	if w.closed {
		unix.Close(fd)
		return
	}
	w.fd = fd
}

func watchCheckout(ctx context.Context, root, prefix string) int {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" || os.Getenv("GIT_INDEX_FILE") != "" {
		return -1
	}
	var fs unix.Statfs_t
	if unix.Statfs(root, &fs) != nil {
		return -1
	}
	switch uint32(fs.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.TMPFS_MAGIC:
	default:
		return -1 // Network filesystems may not report remote writes.
	}
	repo := strings.TrimSuffix(root, strings.TrimSuffix(prefix, "/"))
	repo = filepath.Clean(repo)
	git := filepath.Join(repo, ".git")
	if info, err := os.Lstat(git); err != nil || !info.IsDir() {
		return -1 // Linked worktrees and submodules can have external metadata.
	}
	if _, err := os.Stat(filepath.Join(repo, ".gitmodules")); !os.IsNotExist(err) {
		return -1
	}
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return -1
	}
	dirs, entries := 256, 16384
	add := func(dir string) bool {
		dirs--
		if dirs < 0 || ctx.Err() != nil {
			return false
		}
		const mask = unix.IN_MODIFY | unix.IN_ATTRIB | unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW
		_, err := unix.InotifyAddWatch(fd, dir, mask)
		return err == nil
	}
	var walk func(string) bool
	walk = func(dir string) bool {
		if !add(dir) {
			return false
		}
		f, err := os.Open(dir)
		if err != nil {
			return false
		}
		list, err := f.ReadDir(entries + 1)
		f.Close()
		entries -= len(list)
		if entries < 0 || err != nil && err != io.EOF {
			return false
		}
		for _, e := range list {
			if e.IsDir() && e.Name() != ".git" && !walk(filepath.Join(dir, e.Name())) {
				return false
			}
		}
		return true
	}
	// Ancestors contain ignore rules. The index and refs also cover
	// changes staged outside the open project.
	for dir := root; dir != repo; {
		parent := filepath.Dir(dir)
		if parent == dir || !add(parent) {
			unix.Close(fd)
			return -1
		}
		dir = parent
	}
	if !add(git) || !walk(filepath.Join(git, "refs")) || !walk(filepath.Join(git, "info")) || !walk(root) {
		unix.Close(fd)
		return -1
	}
	return fd
}
