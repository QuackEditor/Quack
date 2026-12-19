package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *app) newEntry(folder bool) {
	parent := filepath.Dir(a.activeName())
	if a.focus == "tree" && a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
		e := a.entries[a.treeSelect]
		parent = e.name
		if !e.dir {
			parent = filepath.Dir(e.name)
		}
	}
	a.oldPath = parent
	a.dialog = "newFile"
	if folder {
		a.dialog = "newFolder"
	}
	a.focus = "dialog"
	a.field.set("")
}

func (a *app) finishCreate() error {
	base := a.field.text
	if strings.TrimSpace(base) == "" || filepath.Base(base) != base || base == "." || base == ".." || base == ".git" {
		return errors.New("Enter a single file or folder name")
	}
	name := filepath.Join(a.oldPath, base)
	parent, ok := a.resolveProjectPath(a.oldPath)
	if !ok {
		return errors.New("Choose a folder inside the project")
	}
	path := filepath.Join(parent, base)
	var err error
	folder := a.dialog == "newFolder"
	if folder {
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
	a.dialog = ""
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
		if t == active || t.dirty() || a.busy(t) {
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
