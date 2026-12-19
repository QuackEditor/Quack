package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type copyJob struct {
	source, target, stage string
	done                  chan error
}

func (a *app) startCopy() error {
	source, parent := a.naming.path, a.naming.parent
	if err := a.checkName(parent, a.field.text); err != nil {
		return err
	}
	target := filepath.Join(parent, a.field.text)
	if _, err := os.Lstat(filepath.Join(a.root, target)); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	// Stage beside the destination so even a directory can be published
	// atomically. Keep the staging path out of tree refreshes.
	dir, err := os.MkdirTemp(filepath.Join(a.root, parent), ".qe-copy-")
	if err != nil {
		return err
	}
	job := &copyJob{source, target, filepath.Join(parent, filepath.Base(dir)), make(chan error, 1)}
	a.copying = job
	a.endNaming(false)
	a.selectEntry(source)
	go job.run(a.root)
	return nil
}

func (j *copyJob) run(root string) {
	dir := filepath.Join(root, j.stage)
	tmp := filepath.Join(dir, "item")
	err := copyEntry(filepath.Join(root, j.source), tmp)
	if err == nil {
		// A file may have appeared since the name was confirmed.
		err = unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, filepath.Join(root, j.target), unix.RENAME_NOREPLACE)
	}
	if cleanup := os.RemoveAll(dir); cleanup != nil {
		err = errors.Join(err, cleanup)
	}
	j.done <- err
}

func (a *app) finishCopy() {
	j := a.copying
	var err error
	select {
	case err = <-j.done:
	default:
		return
	}
	a.copying = nil
	a.git.requested = true
	a.rebuild()
	if a.searchMode() {
		a.scheduleSearch()
	}
	if err != nil {
		a.notify(iconWarning, "Could not duplicate "+filepath.Base(j.source)+" · "+err.Error())
		return
	}
	// If the user has moved on, leave their selection and focus alone.
	if a.focus == "tree" && a.treeMenu == nil && a.treeSelect >= 0 && a.entries[a.treeSelect].name == j.source {
		a.selectEntry(j.target)
	}
}

func copyEntry(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	mode := info.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dst)
	case mode.IsDir():
		dir, err := os.OpenFile(src, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer dir.Close()
		if err := os.Mkdir(dst, mode.Perm()|0700); err != nil {
			return err
		}
		for {
			entries, err := dir.ReadDir(128)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			for _, e := range entries {
				if e.Name() == ".git" {
					continue
				}
				if err := copyEntry(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
					return err
				}
			}
		}
	case mode.IsRegular():
		in, err := os.OpenFile(src, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	default:
		return errors.New("Cannot copy special file " + filepath.Base(src))
	}
}
