//go:build netbsd || openbsd || (linux && bsdrename)

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// These systems have no no-replace rename. Only mkdirat and linkat ever
// publish names. renameat is reserved for a fresh slot in our private folder.
// Keep directory descriptors pinned and never follow a child symlink.
type moveEntry struct {
	src, dst unix.Stat_t
	children map[string]*moveEntry
}

func statEntry(fd int, name string) (s unix.Stat_t, err error) {
	err = unix.Fstatat(fd, name, &s, unix.AT_SYMLINK_NOFOLLOW)
	return
}

func matches(s, want unix.Stat_t) bool {
	return s.Dev == want.Dev && s.Ino == want.Ino && s.Mode == want.Mode &&
		s.Uid == want.Uid && s.Gid == want.Gid
}

func checkEntry(fd int, name string, want unix.Stat_t) error {
	s, err := statEntry(fd, name)
	if err == nil && !matches(s, want) {
		return fmt.Errorf("%s changed during rename", name)
	}
	return err
}

func openDirAt(fd int, name string, want unix.Stat_t) (*os.File, error) {
	n, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := checkEntry(n, ".", want); err != nil {
		unix.Close(n)
		return nil, err
	}
	return os.NewFile(uintptr(n), name), nil
}

func scanMove(fd int, name string, parent unix.Stat_t) (*moveEntry, error) {
	s, err := statEntry(fd, name)
	if err != nil {
		return nil, err
	}
	if s.Dev != parent.Dev {
		return nil, unix.EXDEV
	}
	if err := checkMoveFlags(s); err != nil {
		return nil, err
	}
	e := &moveEntry{src: s}
	switch s.Mode & unix.S_IFMT {
	case unix.S_IFREG, unix.S_IFLNK:
		return e, nil
	case unix.S_IFDIR:
		// Rebuilding and retiring a directory needs owner rwx access. Don't
		// silently change its owner, group, sticky or set-ID bits.
		if int(s.Uid) != os.Geteuid() || s.Mode&07700 != 0700 {
			return nil, errors.New("cannot preserve folder permissions")
		}
		if s.Gid != parent.Gid && os.Geteuid() != 0 && !inGroup(int(s.Gid)) {
			return nil, errors.New("cannot preserve folder group")
		}
	default:
		return nil, errors.New("cannot move special files")
	}
	dir, err := openDirAt(fd, name, s)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	e.children = make(map[string]*moveEntry, len(names))
	for _, child := range names {
		node, err := scanMove(int(dir.Fd()), child, s)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", child, err)
		}
		e.children[child] = node
	}
	return e, nil
}

func inGroup(gid int) bool {
	groups, _ := os.Getgroups()
	for _, group := range groups {
		if group == gid {
			return true
		}
	}
	return gid == os.Getegid()
}

// claim must succeed before the original name is taken out of public view.
// Linkat without AT_SYMLINK_FOLLOW links even dangling symlinks themselves.
func (e *moveEntry) claim(from int, old string, to int, name string) error {
	if err := checkEntry(from, old, e.src); err != nil {
		return err
	}
	if e.children == nil {
		e.dst = e.src
		if err := unix.Linkat(from, old, to, name, 0); err != nil {
			return err
		}
		return checkEntry(to, name, e.dst)
	}
	if err := unix.Mkdirat(to, name, 0700); err != nil {
		return err
	}
	s, err := statEntry(to, name)
	if err != nil {
		return err
	}
	if s.Mode != unix.S_IFDIR|0700 || int(s.Uid) != os.Geteuid() || s.Dev != e.src.Dev {
		return errors.New("unexpected destination folder")
	}
	e.dst = s
	return nil
}

// Build the complete destination before retiring any original links. At
// every level, a new child in the source or a collision stops the move.
func (e *moveEntry) populate(from int, old string, to int, name string) error {
	if e.children == nil {
		return checkEntry(from, old, e.src)
	}
	src, err := openDirAt(from, old, e.src)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := openDirAt(to, name, e.dst)
	if err != nil {
		return err
	}
	defer dst.Close()
	names, err := src.Readdirnames(-1)
	if err != nil {
		return err
	}
	if len(names) != len(e.children) {
		return errors.New("folder contents changed during rename")
	}
	for _, child := range names {
		node := e.children[child]
		if node == nil {
			return fmt.Errorf("unexpected entry %s", child)
		}
		a, b := int(src.Fd()), int(dst.Fd())
		if err := node.claim(a, child, b, child); err != nil {
			return fmt.Errorf("%s: %w", child, err)
		}
		if err := node.populate(a, child, b, child); err != nil {
			return fmt.Errorf("%s: %w", child, err)
		}
	}
	if e.dst.Gid != e.src.Gid {
		if err := dst.Chown(-1, int(e.src.Gid)); err != nil {
			return err
		}
		e.dst.Gid = e.src.Gid
	}
	if err := dst.Chmod(os.FileMode(e.src.Mode & 0777)); err != nil {
		return err
	}
	e.dst.Mode = e.src.Mode
	return unix.Futimes(int(dst.Fd()), []unix.Timeval{
		unix.NsecToTimeval(e.src.Atim.Nano()), unix.NsecToTimeval(e.src.Mtim.Nano()),
	})
}

// Retire only known entries, never recursively delete a path. Even if an
// old directory handle was used to swap a child, inspect it in isolation
// before unlinking it. rmdir refuses a directory with any extra entries.
func (e *moveEntry) retire(stage, from int, old string, to int, name string) error {
	if err := checkEntry(to, name, e.dst); err != nil {
		return err
	}
	flags := 0
	if e.children != nil {
		src, err := openDirAt(from, old, e.src)
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := openDirAt(to, name, e.dst)
		if err != nil {
			return err
		}
		defer dst.Close()
		for child, node := range e.children {
			if err := node.retire(stage, int(src.Fd()), child, int(dst.Fd()), child); err != nil {
				return fmt.Errorf("%s: %w", child, err)
			}
		}
		flags = unix.AT_REMOVEDIR
	}
	if from != stage {
		if err := unix.Renameat(from, old, stage, "retiring"); err != nil {
			return err
		}
		old = "retiring"
	}
	if err := checkEntry(stage, old, e.src); err != nil {
		return err
	}
	if err := checkEntry(to, name, e.dst); err != nil {
		return err
	}
	return unix.Unlinkat(stage, old, flags)
}

func renameExclusive(src, dst string) error {
	from, err := openCopySource(filepath.Dir(src), true)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := openCopySource(filepath.Dir(dst), true)
	if err != nil {
		return err
	}
	defer to.Close()
	a, b := int(from.Fd()), int(to.Fd())
	// Serialize cooperating moves of the same source, including moves
	// to different destinations. Exclusivity never depends on this lock.
	if err := unix.Flock(a, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	parent, err := statEntry(b, ".")
	if err != nil {
		return err
	}
	old, name := filepath.Base(src), filepath.Base(dst)
	if _, err := statEntry(b, name); err == nil {
		return unix.EEXIST
	} else if err != unix.ENOENT {
		return err
	}
	e, err := scanMove(a, old, parent)
	if err != nil {
		return fmt.Errorf("%s: %w", old, err)
	}

	return e.publish(a, b, src, dst)
}

func (e *moveEntry) publish(a, b int, src, dst string) error {
	old, name := filepath.Base(src), filepath.Base(dst)
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	private := fmt.Sprintf(".quack-move-%x", id)
	if err := unix.Mkdirat(b, private, 0700); err != nil {
		return err
	}
	s, err := statEntry(b, private)
	if err != nil || s.Mode != unix.S_IFDIR|0700 || int(s.Uid) != os.Geteuid() {
		return errors.New("cannot secure recovery folder")
	}
	dir, err := openDirAt(b, private, s)
	if err != nil {
		return err
	}
	defer dir.Close()
	stage := int(dir.Fd())
	// The note precedes any change to the user's files. Never clean up an
	// interrupted move on startup, even when the new tree looks complete.
	cleanup := func() error {
		if err := checkEntry(b, private, s); err != nil {
			return err
		}
		if err := unix.Unlinkat(stage, "RECOVER.txt", 0); err != nil {
			return err
		}
		return unix.Unlinkat(b, private, unix.AT_REMOVEDIR)
	}
	fd, err := unix.Openat(stage, "RECOVER.txt", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	note := os.NewFile(uintptr(fd), "RECOVER.txt")
	_, err = fmt.Fprintf(note, "Interrupted Quack rename from %q to %q.\n"+
		"Back up both paths and this folder first. Compare original and retiring here with both paths.\n"+
		"Files may be hard links. Copy missing entries to a fresh folder, keeping both versions of conflicts.\n"+
		"Check the result and your drafts before removing any leftovers.\n", src, dst)
	if err := errors.Join(err, note.Sync(), note.Close()); err != nil {
		return err
	}
	if err := e.claim(a, old, b, name); err != nil {
		if err == unix.EEXIST {
			if cleanErr := cleanup(); cleanErr != nil {
				return cleanErr
			}
			return err
		}
		return fmt.Errorf("see %s/RECOVER.txt: %w", private, err)
	}
	err = unix.Renameat(a, old, stage, "original")
	if err == nil {
		err = e.populate(stage, "original", b, name)
	}
	if err == nil {
		err = e.retire(stage, stage, "original", b, name)
	}
	if err != nil {
		return fmt.Errorf("see %s/RECOVER.txt: %w", private, err)
	}
	return cleanup()
}
