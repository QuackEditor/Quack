package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type trashRequest struct {
	name string
	info os.FileInfo
	done chan error
}

func (a *app) trashing() bool { return a.trash != nil && a.trash.done != nil }

func withinEntry(name, parent string) bool {
	return name == parent || strings.HasPrefix(name, parent+string(filepath.Separator))
}

// Resolve only the parent. Deleting a symbolic link moves the link itself.
func trashTarget(root, name string) (string, os.FileInfo, error) {
	if !filepath.IsLocal(name) || name == "." || filepath.Clean(name) != name {
		return "", nil, os.ErrInvalid
	}
	path := filepath.Join(root, name)
	parent := filepath.Dir(path)
	if resolved, err := filepath.EvalSymlinks(parent); err != nil || resolved != parent {
		return "", nil, os.ErrInvalid
	}
	info, err := os.Lstat(path)
	return path, info, err
}

func (a *app) promptTrash(item entry) {
	root, rel, r, e := a.fileTarget(item.name)
	if e != nil || rel == "." {
		a.message("Choose an item inside a workspace folder")
		return
	}
	if r != nil {
		a.message("Trash is unavailable over SSH")
		return
	}
	if a.moving != nil {
		a.message(waitForRename)
		return
	}
	if a.saving != nil {
		a.message("Wait for the save to finish before deleting")
		return
	}
	if j := a.copying; j != nil && (withinEntry(j.source, item.name) || withinEntry(item.name, j.source)) {
		a.message("Wait for the copy to finish before deleting this item")
		return
	}
	_, info, err := trashTarget(root, rel)
	if err != nil || info.IsDir() != item.dir {
		a.rebuild()
		a.notify(iconWarning, "This item has changed or is no longer available")
		return
	}
	a.selectEntry(item.name)
	a.trash = &trashRequest{name: item.name, info: info}
	a.dialog, a.focus, a.closeFocus = "trash", "dialog", closeCancel
	a.dialogPressed = noPart
	a.paint = true
}

func (t *trashRequest) move(s *session, p preferences, writer *timelineWriter) error {
	root, rel, r, e := s.fileTarget(t.name)
	if e != nil || r != nil {
		return os.ErrInvalid
	}
	path, current, err := trashTarget(root, rel)
	if err != nil || !os.SameFile(t.info, current) {
		return errors.New("The item changed while the dialog was open")
	}
	if writer != nil {
		captureDeleted(&session{root: root, state: s.state}, p, writer, rel)
		_, current, err = trashTarget(root, rel)
		if err != nil || !os.SameFile(t.info, current) {
			return errors.New("The item changed before it could be moved to Trash")
		}
	}
	// The desktop handles mount-specific Trash locations and restore metadata.
	// Never fall back to unlinking a file when trashing is unavailable.
	err = systemTrash(path)
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("Install gio to use the system Trash")
	}
	if err != nil {
		return errors.New("Could not move to Trash. Check drive permissions.")
	}
	return nil
}

func (a *app) finishTrash() {
	t := a.trash
	select {
	case err := <-t.done:
		a.trash, a.dialog, a.focus = nil, "", "tree"
		a.rebuild()
		if err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
		// Keep open buffers and drafts available, including unloaded tabs.
		for _, tab := range a.Tabs {
			if withinEntry(tab.Name, t.name) {
				tab.setFileError(os.ErrNotExist)
			}
		}
		a.git.requested = true
		a.scheduleSearch()
		a.notify(iconCheck, "Moved to Trash")
	default:
	}
}
