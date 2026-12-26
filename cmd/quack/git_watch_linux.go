package main

import (
	"context"
	"errors"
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
	fd, err := watchCheckout(ctx, root, prefix)
	w.mu.Lock()
	defer w.mu.Unlock()
	// Periodically check inputs outside the worktree, e.g. global excludes.
	// Back off on unsupported or oversized trees as well.
	w.until = time.Now().Add(time.Minute)
	if err != nil {
		return
	}
	if w.closed {
		unix.Close(fd)
		return
	}
	w.fd = fd
}

func watchCheckout(ctx context.Context, root, prefix string) (int, error) {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" || os.Getenv("GIT_INDEX_FILE") != "" {
		return -1, errors.New("custom git environment")
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(root, &fs); err != nil {
		return -1, err
	}
	switch uint32(fs.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.TMPFS_MAGIC:
	default:
		return -1, errors.New("unsupported filesystem") // Network filesystems may not report remote writes.
	}
	repo := strings.TrimSuffix(root, strings.TrimSuffix(prefix, "/"))
	repo = filepath.Clean(repo)
	git := filepath.Join(repo, ".git")
	if info, err := os.Lstat(git); err != nil {
		return -1, err
	} else if !info.IsDir() {
		return -1, errors.New("git metadata is not a directory") // Linked worktrees and submodules can have external metadata.
	}
	if _, err := os.Stat(filepath.Join(repo, ".gitmodules")); err == nil {
		return -1, errors.New("submodules present")
	} else if !os.IsNotExist(err) {
		return -1, err
	}
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return -1, err
	}
	dirs, entries := 256, 16384
	add := func(dir string) error {
		dirs--
		if dirs < 0 {
			return errors.New("watch directory limit exceeded")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		const mask = unix.IN_MODIFY | unix.IN_ATTRIB | unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW
		_, err := unix.InotifyAddWatch(fd, dir, mask)
		return err
	}
	var walk func(string) error
	walk = func(dir string) error {
		if err := add(dir); err != nil {
			return err
		}
		f, err := os.Open(dir)
		if err != nil {
			return err
		}
		list, err := f.ReadDir(entries + 1)
		f.Close()
		entries -= len(list)
		if err != nil && err != io.EOF {
			return err
		}
		if entries < 0 {
			return errors.New("watch entry limit exceeded")
		}
		for _, e := range list {
			if e.IsDir() && e.Name() != ".git" {
				if err := walk(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	// Ancestors contain ignore rules. The index and refs also cover
	// changes staged outside the open project.
	for dir := root; dir != repo; {
		parent := filepath.Dir(dir)
		if parent == dir {
			unix.Close(fd)
			return -1, errors.New("project root outside repository")
		}
		if err := add(parent); err != nil {
			unix.Close(fd)
			return -1, err
		}
		dir = parent
	}
	if err := add(git); err != nil {
		unix.Close(fd)
		return -1, err
	}
	for _, dir := range []string{filepath.Join(git, "refs"), filepath.Join(git, "info"), root} {
		if err := walk(dir); err != nil {
			unix.Close(fd)
			return -1, err
		}
	}
	return fd, nil
}
