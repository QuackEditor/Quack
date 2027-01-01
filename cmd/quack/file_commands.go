package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (s *session) absolutePath(name string) string {
	root, rel, r, err := s.fileTarget(name)
	if err != nil {
		return ""
	}
	if r != nil {
		return r.fileURL(rel)
	}
	return filepath.Join(root, rel)
}

func (a *app) copyEntryPath(name string) {
	a.copyWithNotice(a.absolutePath(name), "Absolute path copied", "path")
}

// Copy text and say whether it worked.
func (a *app) copyWithNotice(text, done, what string) {
	if copyText(text) {
		a.notify(iconCheck, done)
	} else {
		a.copyFailed(what)
	}
}

func (a *app) copyFailed(what string) { a.notify(iconWarning, "Could not copy "+what+" to clipboard") }

func (a *app) newEntry(folder bool) {
	target := entry{name: filepath.Dir(a.activeName()), dir: true}
	if a.focus == "tree" && a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
		target = a.entries[a.treeSelect]
	}
	if a.workspace != nil && target.name == "." {
		target.name = a.workspace.folders[0].key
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
	if a.remoteFor(parent) != nil && filepath.IsLocal(parent) {
		return nil
	}
	if _, err := a.resolveProjectPath(parent); err != nil {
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
	root, rel, r, err := a.fileTarget(name)
	if err != nil {
		return err
	}
	path := filepath.Join(root, rel)
	folder := a.dialog == "newFolder"
	if transfer := a.naming.transfer; transfer != nil {
		err = a.createSelection(name, transfer)
	} else if r != nil {
		_, err = r.call(sshRequest{Op: a.dialog, Name: filepath.ToSlash(rel)}, nil, nil)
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
	a.closeSavedFrom(0, a.current())
}

func (a *app) canCloseInGroup(t *tab) bool {
	return !t.Pinned && !a.busy(t)
}

func (a *app) closeSavedFrom(first int, except *tab) {
	a.closeGroup(first, except, nil)
}

type tabGroup struct {
	except  *tab
	targets map[*tab]bool
	dirty   int
}

func (a *app) requestCloseGroup(first int, except *tab) {
	group := tabGroup{except: except, targets: make(map[*tab]bool)}
	tabs := a.Tabs
	if a.grouped() {
		tabs = a.groups.focus.tabs
		if first > 0 {
			first = slices.Index(tabs, except) + 1
		}
	}
	for _, t := range tabs[first:] {
		if t != except && a.canCloseInGroup(t) {
			group.targets[t] = t.dirty() && len(t.parked) == 0
			if group.targets[t] {
				group.dirty++
			}
		}
	}
	if group.dirty == 0 {
		a.closeGroup(0, except, group.targets)
		return
	}
	a.pendingClose = group
	a.dialog, a.focus, a.closeFocus = "closeGroup", "dialog", closeCancel
}

func (a *app) closeGroup(first int, except *tab, targets map[*tab]bool) {
	active := a.current()
	keep := a.Tabs[:first]
	detached := false
	grouped := a.grouped()
	for _, t := range a.Tabs[first:] {
		discard, selected := targets[t]
		if t == except || !a.canCloseInGroup(t) || targets != nil && !selected || grouped && !slices.Contains(a.groups.focus.tabs, t) {
			keep = append(keep, t)
			continue
		}
		if grouped && a.detachView(t) {
			detached = true
			keep = append(keep, t)
			if active == t {
				active = except
			}
			continue
		}
		if t.dirty() && !discard {
			keep = append(keep, t)
			continue
		}
		if t.page != nil {
			a.releasePage(t.page)
		} else if t.Untitled {
			a.forgetUntitled(t)
		} else {
			a.rememberClosedTab(t)
		}
		t.stopDownload()
		if t.doc != nil {
			t.doc.close()
		}
	}
	if len(keep) == len(a.Tabs) && !detached {
		return
	}
	clear(a.Tabs[len(keep):])
	a.Tabs = keep
	// A menu on a background tab can close the active tab too.
	a.Active = slices.Index(keep, active)
	if a.Active < 0 {
		a.Active = slices.Index(keep, except)
	}
	a.activate(a.Active)
	a.scheduleSearch()
	a.checkpointSoon()
}

func (a *app) checkpointSoon() {
	// Reuse the draft writer. If an older checkpoint is in flight,
	// tick will start this one as soon as the writer is available.
	if a.writing != nil {
		a.checkpoint = time.Now()
	} else {
		a.startCheckpoint()
		a.checkpoint = time.Time{}
	}
}

type selectionTransfer struct {
	doc     *document
	version uint64
	sel     cursor
	move    bool
}

func (a *app) selectionToFile(move bool) {
	d := a.doc()
	if len(d.carets) != 1 || d.main().empty() {
		a.message("Select one range to create a file")
		return
	}
	a.beginNaming("newFile", entry{name: filepath.Dir(a.activeName()), dir: true})
	if a.naming != nil {
		a.naming.transfer = &selectionTransfer{d, d.version, d.main(), move}
	}
}

// A late name collision must preserve both the existing destination and the
// selection.
func (a *app) createSelection(name string, tr *selectionTransfer) error {
	d, c := a.doc(), tr.sel
	if d != tr.doc || d.version != tr.version || d.main() != c {
		return errors.New("Selection changed")
	}
	_, rest := d.root.split(c.lo())
	data, _ := rest.split(c.hi() - c.lo())
	root, rel, r, err := a.fileTarget(name)
	if err != nil {
		return err
	}
	if r != nil {
		_, err = r.call(sshRequest{Op: "newContent", Name: filepath.ToSlash(rel), Size: data.len()}, nil, data)
	} else {
		_, err = createFile(filepath.Join(root, rel), data)
	}
	if err != nil {
		return err
	}
	a.keepPreview()
	if tr.move {
		d.apply([]change{{c.lo(), c.hi(), ""}}, false)
		a.editDone()
	}
	return nil
}
