package main

import (
	"context"
	"errors"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
	"io"
	"os"
	"path/filepath"
)

type copyJob struct {
	source, target, stage string
	done                  chan error
	recovery              bool
}

func (a *app) startCopy() error {
	source, parent := a.naming.path, a.naming.parent
	if err := a.checkName(parent, a.field.text); err != nil {
		return err
	}
	target := filepath.Join(parent, a.field.text)
	root, rel, r, err := a.fileTarget(target)
	if err != nil {
		return err
	}
	if r != nil {
		_, from, owner, e := a.fileTarget(source)
		if e != nil || owner != r || r.server == nil || a.restricted() {
			return errors.New("Set up remote tools for this folder first")
		}
		job := &copyJob{source: source, target: target, done: make(chan error, 1)}
		a.copying = job
		server := r.server
		req := remotehost.Request{Op: "duplicate", Target: filepath.ToSlash(from), To: filepath.ToSlash(rel), Directory: a.naming.dir}
		a.endNaming(false)
		a.selectEntry(source)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			_, err := server.request(ctx, req)
			job.done <- err
			postWake()
		}()
		return nil
	}
	if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	// Stage on the destination filesystem. Exclusive publication may
	// need its own recovery directory beside this one on BSD.
	dir, err := os.MkdirTemp(filepath.Join(root, filepath.Dir(rel)), ".quack-copy-")
	if err != nil {
		return err
	}
	job := &copyJob{source: source, target: target, stage: filepath.Join(parent, filepath.Base(dir)), done: make(chan error, 1)}
	a.copying = job
	a.endNaming(false)
	a.selectEntry(source)
	local := *job
	local.target = rel
	local.stage = filepath.Join(filepath.Dir(rel), filepath.Base(dir))
	local.source = filepath.Join(filepath.Dir(rel), filepath.Base(source))
	go local.run(root)
	return nil
}

func (j *copyJob) run(root string) {
	dir := filepath.Join(root, j.stage)
	tmp := filepath.Join(dir, "item")
	err := copyEntry(filepath.Join(root, j.source), tmp)
	if err == nil {
		// A file may have appeared since the name was confirmed.
		err = renameExclusive(tmp, filepath.Join(root, j.target))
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
	if j.recovery {
		if err != nil {
			a.notify(iconWarning, "Could not recover "+j.target+" · "+err.Error())
			return
		}
		a.checkTabs(a.stat, func(t *tab) bool { return t.Name == j.target }, true)
		a.openRequestedFile(j.target)
		a.notify(iconCheck, "Recovered "+j.target)
		return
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
		dir, err := openCopySource(src, true)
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
		in, err := openCopySource(src, false)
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
