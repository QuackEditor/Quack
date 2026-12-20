package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *app) newEntry(folder bool) {
	target := entry{name: filepath.Dir(a.activeName()), dir: true}
	if a.focus == "tree" && a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
		target = a.entries[a.treeSelect]
	}
	mode := "newFile"
	if folder {
		mode = "newFolder"
	}
	a.beginNaming(mode, target)
}

func (a *app) checkName(parent, base string) error {
	if strings.TrimSpace(base) == "" || !filepath.IsLocal(base) || filepath.Base(base) != base || base == "." || base == ".git" {
		return errors.New("Enter a single file or folder name")
	}
	if a.remote != nil && filepath.IsLocal(parent) {
		return nil
	}
	if _, ok := a.resolveProjectPath(parent); !ok {
		return errors.New("Choose a folder inside the project")
	}
	return nil
}

func (a *app) finishCreate() error {
	parent, base := a.naming.parent, a.field.text
	if err := a.checkName(parent, base); err != nil {
		return err
	}
	name := filepath.Join(parent, base)
	path := filepath.Join(a.root, name)
	var err error
	folder := a.dialog == "newFolder"
	if a.remote != nil {
		_, err = a.remote.call(sshRequest{Op: a.dialog, Name: filepath.ToSlash(name)}, nil, nil)
	} else if folder {
		err = os.Mkdir(path, 0777)
	} else {
		var f *os.File
		f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
		if err == nil {
			err = f.Close()
		}
	}
	if err != nil {
		return err
	}
	a.git.requested = true
	a.endNaming(false)
	a.revealEntry(name)
	if !folder {
		a.openMode(name, false)
	}
	return nil
}

func (a *app) closeSavedTabs() {
	active := a.current()
	keep := a.Tabs[:0]
	for _, t := range a.Tabs {
		if t == active || t.Pinned || t.dirty() || a.busy(t) {
			if t == active {
				a.Active = len(keep)
			}
			keep = append(keep, t)
			continue
		}
		a.nav.closed.push(t.location())
		if t.doc != nil {
			t.doc.close()
		}
	}
	if len(keep) == len(a.Tabs) {
		return
	}
	clear(a.Tabs[len(keep):])
	a.Tabs = keep
	a.activate(a.Active)
	a.scheduleSearch()
	// Reuse the draft writer. If an older checkpoint is in flight,
	// tick will start this one as soon as the writer is available.
	if a.writing != nil {
		a.checkpoint = time.Now()
	} else {
		a.startCheckpoint()
		a.checkpoint = time.Time{}
	}
}
